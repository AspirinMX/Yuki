use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, Instant};

use anyhow::{Context, Result, bail};
use crossbeam_channel::{Receiver, Sender, TrySendError};
use subtle::ConstantTimeEq;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::{Child, Command};
use tokio::sync::{mpsc, oneshot};
use tokio_stream::wrappers::ReceiverStream;
use tonic::{Request, Response, Status, Streaming};

use crate::program::{self, ChildOutput, ChildProgram, ToolReply};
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
    program: Option<ProgramSession>,
}

struct ProgramSession {
    tool_names: Vec<String>,
    input: Streaming<pb::ProgramInput>,
    output: mpsc::Sender<Result<pb::ProgramOutput, Status>>,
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
        self.submit(code, timeout, None).await
    }

    async fn submit(
        &self,
        code: String,
        timeout: Duration,
        program: Option<ProgramSession>,
    ) -> Result<ExecOutcome, Status> {
        let (tx, rx) = oneshot::channel();
        let job = Job {
            code,
            timeout,
            max_heap_bytes: self.config.max_heap_bytes,
            response: tx,
            program,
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
        program,
    }) = rx.recv()
    {
        if response.is_closed() {
            continue;
        }
        let outcome = runtime.block_on(execute(
            code,
            timeout,
            max_heap_bytes,
            &mut response,
            program,
        ));
        if let Some(outcome) = outcome {
            let _ = response.send(outcome);
        }
    }
}

async fn execute(
    code: String,
    timeout: Duration,
    max_heap_bytes: usize,
    response: &mut oneshot::Sender<ExecOutcome>,
    program: Option<ProgramSession>,
) -> Option<ExecOutcome> {
    let started = Instant::now();
    let mut outcome = match spawn_child(max_heap_bytes, program.is_some()) {
        Ok(mut child) => {
            let remaining = timeout.saturating_sub(started.elapsed());
            let result = tokio::select! {
                _ = response.closed() => None,
                result = tokio::time::timeout(remaining, async {
                    match program {
                        Some(session) => exchange_program(&mut child, code, session).await,
                        None => exchange(&mut child, &code).await,
                    }
                }) => Some(result),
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

fn spawn_child(max_heap_bytes: usize, with_tools: bool) -> Result<Child> {
    // Killing the child also stops native synchronous work that V8 cannot
    // interrupt on its own. Server secrets stay in the parent environment.
    let mut command = Command::new(std::env::current_exe()?);
    command
        .arg(EXECUTE_SCRIPT)
        .arg((max_heap_bytes / (1024 * 1024)).to_string());
    if with_tools {
        command.arg("--with-tools");
    }
    command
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

async fn exchange_program(
    child: &mut Child,
    code: String,
    mut session: ProgramSession,
) -> Result<ExecOutcome> {
    let mut stdin = child.stdin.take().context("Connect program input")?;
    let mut stdout = child.stdout.take().context("Connect program output")?;
    program::write_frame(
        &mut stdin,
        &ChildProgram {
            code,
            tool_names: session.tool_names,
        },
    )
    .await?;

    let forward_calls = async {
        loop {
            match program::read_frame(&mut stdout).await? {
                ChildOutput::Finish(outcome) => return Ok(outcome),
                ChildOutput::Call {
                    call_id,
                    name,
                    arguments_json,
                } => {
                    session
                        .output
                        .send(Ok(pb::ProgramOutput {
                            message: Some(pb::program_output::Message::ToolCall(
                                pb::ProgramToolCall {
                                    call_id,
                                    name,
                                    arguments_json,
                                },
                            )),
                        }))
                        .await
                        .context("Program client disconnected")?;
                }
            }
        }
    };
    let forward_replies = async {
        while let Some(input) = session.input.message().await? {
            let Some(pb::program_input::Message::ToolResult(reply)) = input.message else {
                bail!("Expected a program tool result");
            };
            program::write_frame(
                &mut stdin,
                &ToolReply {
                    call_id: reply.call_id,
                    value_json: reply.value_json,
                    error: reply.error,
                },
            )
            .await?;
        }
        bail!("Program client disconnected");
    };
    let outcome = tokio::select! {
        result = forward_calls => result,
        result = forward_replies => result,
    }?;
    let status = child.wait().await?;
    if !status.success() {
        bail!("JavaScript runner exited with {status}");
    }
    Ok(outcome)
}

pub struct JsWorkerService {
    pool: WorkerPool,
    token: String,
}

impl JsWorkerService {
    pub fn new(pool: WorkerPool, token: String) -> Self {
        Self { pool, token }
    }

    fn validate_input(&self, input: &pb::ExecuteRequest) -> Result<Duration, Status> {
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
        Ok(requested)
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
    type ExecuteProgramStream = ReceiverStream<Result<pb::ProgramOutput, Status>>;

    async fn execute(
        &self,
        request: Request<pb::ExecuteRequest>,
    ) -> Result<Response<pb::ExecuteResponse>, Status> {
        check_auth(&request, &self.token)?;
        let input = request.into_inner();
        let requested = self.validate_input(&input)?;
        let outcome = self.pool.execute(input.code, requested).await?;
        Ok(Response::new(outcome.into()))
    }

    async fn execute_program(
        &self,
        request: Request<Streaming<pb::ProgramInput>>,
    ) -> Result<Response<Self::ExecuteProgramStream>, Status> {
        check_auth(&request, &self.token)?;
        let mut input = request.into_inner();
        let first = tokio::time::timeout(self.pool.config().max_timeout, input.message())
            .await
            .map_err(|_| Status::deadline_exceeded("Program did not start"))??;
        let Some(pb::program_input::Message::Start(start)) = first.and_then(|input| input.message)
        else {
            return Err(Status::invalid_argument("Expected a program start frame"));
        };
        let execution = start
            .execution
            .ok_or_else(|| Status::invalid_argument("Missing program source"))?;
        let timeout = self.validate_input(&execution)?;
        if start.tool_names.len() > 256
            || start.tool_names.iter().any(|name| {
                name.is_empty()
                    || name.len() > 128
                    || !name.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'_')
            })
        {
            return Err(Status::invalid_argument("Invalid program tool names"));
        }
        let (output, receiver) = mpsc::channel(8);
        let pool = self.pool.clone();
        tokio::spawn(async move {
            let session = ProgramSession {
                tool_names: start.tool_names,
                input,
                output: output.clone(),
            };
            let result = tokio::select! {
                _ = output.closed() => return,
                result = pool.submit(execution.code, timeout, Some(session)) => result,
            };
            let _ = output
                .send(result.map(|outcome| pb::ProgramOutput {
                    message: Some(pb::program_output::Message::Result(outcome.into())),
                }))
                .await;
        });
        Ok(Response::new(ReceiverStream::new(receiver)))
    }
}

impl From<ExecOutcome> for pb::ExecuteResponse {
    fn from(outcome: ExecOutcome) -> Self {
        Self {
            ok: outcome.ok,
            result_json: outcome.result_json,
            logs: outcome.logs,
            error: outcome.error,
            timed_out: outcome.timed_out,
            memory_exceeded: outcome.memory_exceeded,
            duration_ms: outcome.duration_ms,
        }
    }
}
