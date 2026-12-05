use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, Instant};

use anyhow::{Context, Result, bail};
use crossbeam_channel::{Receiver, Sender, TrySendError};
use subtle::ConstantTimeEq;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::{Child, Command};
use tokio::sync::oneshot;
use tonic::{Request, Response, Status};

use crate::runtime::ExecOutcome;
use crate::{EXECUTE_SCRIPT, pb};

const MAX_WORKER_RESPONSE_BYTES: u64 = 8 * 1024 * 1024;

#[derive(Debug, Clone)]
pub struct WorkerConfig {
    pub threads: usize,
    pub queue: usize,
    pub max_heap_bytes: usize,
    pub default_timeout: Duration,
    pub max_timeout: Duration,
    pub max_code_bytes: usize,
}

struct Job {
    code: String,
    timeout: Duration,
    max_heap_bytes: usize,
    response: oneshot::Sender<ExecOutcome>,
}

#[derive(Clone)]
pub struct WorkerPool {
    tx: Sender<Job>,
    config: Arc<WorkerConfig>,
}

impl WorkerPool {
    pub fn new(config: WorkerConfig) -> Self {
        let (tx, rx) = crossbeam_channel::bounded(config.queue.max(1));
        for index in 0..config.threads.max(1) {
            let rx = rx.clone();
            let spawn = std::thread::Builder::new()
                .name(format!("yuki-js-v8-{index}"))
                .stack_size(16 * 1024 * 1024)
                .spawn(move || worker_loop(rx));
            if let Err(err) = spawn {
                tracing::error!(error = %err, "failed to start JS worker thread");
            }
        }
        Self {
            tx,
            config: Arc::new(config),
        }
    }

    pub async fn execute(&self, code: String, timeout: Duration) -> Result<ExecOutcome, Status> {
        let (tx, rx) = oneshot::channel();
        let job = Job {
            code,
            timeout,
            max_heap_bytes: self.config.max_heap_bytes,
            response: tx,
        };
        match self.tx.try_send(job) {
            Ok(()) => {}
            Err(TrySendError::Full(_)) => {
                return Err(Status::resource_exhausted("JS worker queue is full"));
            }
            Err(TrySendError::Disconnected(_)) => {
                return Err(Status::unavailable("JS worker is shutting down"));
            }
        }

        // The worker thread enforces the subprocess deadline. This outer deadline
        // only prevents a lost response from hanging the gRPC handler forever.
        let response_timeout = timeout.saturating_add(Duration::from_secs(2));
        match tokio::time::timeout(response_timeout, rx).await {
            Ok(Ok(outcome)) => Ok(outcome),
            Ok(Err(_)) => Err(Status::internal("JS worker dropped the job response")),
            Err(_) => Err(Status::deadline_exceeded(
                "JS worker did not return a response before the deadline",
            )),
        }
    }

    pub fn config(&self) -> Arc<WorkerConfig> {
        self.config.clone()
    }
}

fn worker_loop(rx: Receiver<Job>) {
    let runtime = match tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
    {
        Ok(runtime) => runtime,
        Err(err) => {
            tracing::error!(error = %err, "failed to create JS thread runtime");
            return;
        }
    };
    while let Ok(Job {
        code,
        timeout,
        max_heap_bytes,
        mut response,
    }) = rx.recv()
    {
        if response.is_closed() {
            continue;
        }
        let outcome = runtime.block_on(execute(&code, timeout, max_heap_bytes, &mut response));
        if let Some(outcome) = outcome {
            let _ = response.send(outcome);
        }
    }
}

async fn execute(
    code: &str,
    timeout: Duration,
    max_heap_bytes: usize,
    response: &mut oneshot::Sender<ExecOutcome>,
) -> Option<ExecOutcome> {
    let started = Instant::now();
    let mut outcome = match spawn_child(max_heap_bytes) {
        Ok(mut child) => {
            let remaining = timeout.saturating_sub(started.elapsed());
            let result = tokio::select! {
                _ = response.closed() => None,
                result = tokio::time::timeout(remaining, exchange(&mut child, code)) => Some(result),
            };
            if !matches!(&result, Some(Ok(Ok(_)))) {
                // Await the kill so a timed-out process is reaped even when
                // the worker thread has no further jobs to poll.
                let _ = child.kill().await;
            }
            match result? {
                Ok(Ok(outcome)) => outcome,
                Ok(Err(err)) => ExecOutcome {
                    error: format!("{err:#}"),
                    ..Default::default()
                },
                Err(_) => ExecOutcome {
                    error: format!("Execution timed out after {} ms", timeout.as_millis()),
                    timed_out: true,
                    ..Default::default()
                },
            }
        }
        Err(err) => ExecOutcome {
            error: format!("{err:#}"),
            ..Default::default()
        },
    };
    outcome.duration_ms = started.elapsed().as_millis() as u64;
    Some(outcome)
}

fn spawn_child(max_heap_bytes: usize) -> Result<Child> {
    // Killing the child also stops native synchronous work that V8 cannot
    // interrupt on its own. Server secrets stay in the parent environment.
    Command::new(std::env::current_exe()?)
        .arg(EXECUTE_SCRIPT)
        .arg((max_heap_bytes / (1024 * 1024)).to_string())
        .env_clear()
        .current_dir("/")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .kill_on_drop(true)
        .spawn()
        .context("Start JavaScript runner")
}

async fn exchange(child: &mut Child, code: &str) -> Result<ExecOutcome> {
    let mut stdin = child.stdin.take().context("Connect JavaScript input")?;
    let stdout = child.stdout.take().context("Connect JavaScript output")?;
    stdin
        .write_all(code.as_bytes())
        .await
        .context("Send JavaScript to runner")?;
    drop(stdin);
    let mut bytes = Vec::new();
    stdout
        .take(MAX_WORKER_RESPONSE_BYTES + 1)
        .read_to_end(&mut bytes)
        .await?;
    if bytes.len() as u64 > MAX_WORKER_RESPONSE_BYTES {
        bail!("JavaScript runner response exceeds the size limit");
    }
    let status = child.wait().await?;
    if !status.success() {
        bail!("JavaScript runner exited with {status}");
    }
    serde_json::from_slice(&bytes).context("Decode JavaScript runner response")
}

pub struct JsWorkerService {
    pool: WorkerPool,
    token: String,
}

impl JsWorkerService {
    pub fn new(pool: WorkerPool, token: String) -> Self {
        Self { pool, token }
    }
}

fn check_auth<T>(request: &Request<T>, token: &str) -> Result<(), Status> {
    let got = request
        .metadata()
        .get("authorization")
        .and_then(|value| value.to_str().ok())
        .unwrap_or("");
    let expected = format!("Bearer {token}");
    if got.as_bytes().ct_eq(expected.as_bytes()).unwrap_u8() != 1 {
        return Err(Status::unauthenticated("invalid JS worker token"));
    }
    Ok(())
}

#[tonic::async_trait]
impl pb::js_worker_server::JsWorker for JsWorkerService {
    async fn execute(
        &self,
        request: Request<pb::ExecuteRequest>,
    ) -> Result<Response<pb::ExecuteResponse>, Status> {
        check_auth(&request, &self.token)?;
        let input = request.into_inner();
        let config = self.pool.config();

        if input.code.len() > config.max_code_bytes {
            return Err(Status::invalid_argument(format!(
                "code exceeds {} bytes",
                config.max_code_bytes
            )));
        }
        let requested = if input.timeout_ms == 0 {
            config.default_timeout
        } else {
            Duration::from_millis(input.timeout_ms as u64)
        };
        if requested > config.max_timeout {
            return Err(Status::invalid_argument(format!(
                "timeout_ms exceeds {}",
                config.max_timeout.as_millis()
            )));
        }

        let outcome = self.pool.execute(input.code, requested).await?;
        Ok(Response::new(pb::ExecuteResponse {
            ok: outcome.ok,
            result_json: outcome.result_json,
            logs: outcome.logs,
            error: outcome.error,
            timed_out: outcome.timed_out,
            memory_exceeded: outcome.memory_exceeded,
            duration_ms: outcome.duration_ms,
        }))
    }
}
