mod pb {
    tonic::include_proto!("yuki.jsworker.v1");
}

mod program;
mod runtime;
mod worker;

use std::env;
use std::net::SocketAddr;
use std::time::Duration;

use anyhow::{Context, Result, bail};
use tonic::transport::Server;

use crate::worker::{JsWorkerService, WorkerConfig, WorkerPool};

const EXECUTE_SCRIPT: &str = "--execute-script";

fn env_usize(name: &str, default: usize) -> Result<usize> {
    match env::var(name) {
        Ok(value) if !value.trim().is_empty() => value
            .trim()
            .parse::<usize>()
            .with_context(|| format!("invalid {name}")),
        _ => Ok(default),
    }
}

fn env_u64(name: &str, default: u64) -> Result<u64> {
    match env::var(name) {
        Ok(value) if !value.trim().is_empty() => value
            .trim()
            .parse::<u64>()
            .with_context(|| format!("invalid {name}")),
        _ => Ok(default),
    }
}

fn main() -> Result<()> {
    let mut args = env::args().skip(1);
    if args.next().as_deref() == Some(EXECUTE_SCRIPT) {
        let heap_mb = args.next().context("missing child heap limit")?.parse()?;
        return runtime::run_child(heap_mb, args.next().as_deref() == Some("--with-tools"));
    }

    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| tracing_subscriber::EnvFilter::new("info")),
        )
        .init();

    let addr: SocketAddr = env::var("JS_WORKER_ADDR")
        .unwrap_or_else(|_| "127.0.0.1:8090".to_string())
        .parse()
        .context("invalid JS_WORKER_ADDR")?;
    let token = env::var("JS_WORKER_TOKEN").unwrap_or_default();
    if token.trim().is_empty() {
        bail!("JS_WORKER_TOKEN is required");
    }
    let threads = env_usize("JS_WORKER_THREADS", 4)?.clamp(1, 32);
    let queue = env_usize("JS_WORKER_QUEUE", 64)?.max(1);
    let max_heap_mb = env_usize("JS_WORKER_MAX_HEAP_MB", 256)?.clamp(32, 512);
    let default_timeout_ms = env_u64("JS_WORKER_DEFAULT_TIMEOUT_MS", 30_000)?;
    let max_timeout_ms = env_u64("JS_WORKER_MAX_TIMEOUT_MS", 30_000)?.min(30_000);
    if default_timeout_ms > max_timeout_ms {
        bail!("JS_WORKER_DEFAULT_TIMEOUT_MS exceeds JS_WORKER_MAX_TIMEOUT_MS");
    }
    let max_code_bytes = env_usize("JS_WORKER_MAX_CODE_BYTES", 128 * 1024)?;

    let config = WorkerConfig {
        threads,
        queue,
        max_heap_bytes: max_heap_mb * 1024 * 1024,
        default_timeout: Duration::from_millis(default_timeout_ms),
        max_timeout: Duration::from_millis(max_timeout_ms),
        max_code_bytes,
    };
    let pool = WorkerPool::new(config);
    let service = JsWorkerService::new(pool, token.trim().to_string());

    tracing::info!(
        %addr,
        threads,
        queue,
        max_heap_mb,
        default_timeout_ms,
        max_timeout_ms,
        max_code_bytes,
        "yuki-js-worker starting"
    );

    let runtime = tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
        .context("build tokio runtime")?;
    runtime.block_on(async move {
        Server::builder()
            .add_service(pb::js_worker_server::JsWorkerServer::new(service))
            .serve(addr)
            .await
            .context("serve JS worker gRPC")
    })?;
    Ok(())
}
