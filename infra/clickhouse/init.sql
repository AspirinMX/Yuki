CREATE DATABASE IF NOT EXISTS yuki_audit;

-- Unified high-volume audit & security telemetry table (control_plane mirror, tool_call_avc,
-- sandbox_call, xray_egress, selinux_avc, llm_raw_request metadata).
CREATE TABLE IF NOT EXISTS yuki_audit.audit_logs (
    event_id        UUID,
    ts              DateTime64(3, 'UTC'),
    category        LowCardinality(String), -- control_plane | llm_raw_request | tool_call_avc | sandbox_call | xray_egress | selinux_avc
    action          LowCardinality(String),
    severity        LowCardinality(String), -- info | warn | high | critical
    outcome         LowCardinality(String), -- success | denied | failure
    actor_type      LowCardinality(String), -- user | admin | agent | sandbox | system
    actor_id        String,
    target_user_id  String,
    assistant_id    String,
    run_id          String,
    sandbox_id      String,
    resource_type   LowCardinality(String),
    resource_id     String,
    request_id      String,
    trace_id        String,
    ip              String,
    user_agent      String CODEC(ZSTD(3)),
    payload_ref     String,                 -- Optional RustFS Claim-Check object key
    payload_sha256  String,
    payload_bytes   Int64,
    metadata_json   String CODEC(ZSTD(3))
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (category, actor_id, ts, event_id)
TTL toDateTime(ts) + INTERVAL 90 DAY DELETE
SETTINGS index_granularity = 8192;

-- Dedicated OLAP table for raw LLM upstream Responses API audit records (Claim-Check:
-- stripped-of-Base64 full request/response gzip JSON lives in RustFS; metadata & previews live here).
CREATE TABLE IF NOT EXISTS yuki_audit.llm_request_logs (
    event_id          UUID,
    ts                DateTime64(3, 'UTC'),
    user_id           String,
    assistant_id      String,
    run_id            String,
    step_no           Int32,
    model             LowCardinality(String),
    reasoning_effort  LowCardinality(String),
    prompt_cache_key  String,
    status_code       Int32,
    latency_ms        Int64,
    input_tokens      Int32,
    cached_tokens     Int32,
    output_tokens     Int32,
    reasoning_tokens  Int32,
    redacted_base64_n Int32,
    payload_rustfs_key String,
    payload_sha256    String,
    payload_bytes     Int64,
    error_message     String CODEC(ZSTD(3))
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (user_id, model, ts, event_id)
TTL toDateTime(ts) + INTERVAL 90 DAY DELETE
SETTINGS index_granularity = 8192;
