# Phase 2 阶段 Todo：混合检索记忆（ES + Debezium + Kafka）与云端沙箱（CubeSandbox + `yuki-sandboxd`）

> **架构设计文档**：[docs/phase2/design.md](design.md) · **V1 基线总纲**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **状态**：**Round 1 + Round 2 后端与基础设施代码全部完成并通过 `-race` 验证**（28 个测试包 + 6 个可执行程序全绿；按约定本地暂不启动外部中间件联调）。

---

## 一、任务总清单

### A. 基础设施、迁移与安全配置
- [x] 更新 `docker-compose.yaml` 与 `.env.example`（PG17 `wal_level=logical` + `max_slot_wal_keep_size=10240`；新增 Elasticsearch 8 + `analysis-ik`、Kafka KRaft、Debezium Connect、宿主机 `xray-egress`）
- [x] 交付 ES 索引 Mapping 与自定义 IK 镜像配置：`infra/elasticsearch/{Dockerfile,mappings/episodic.json,mappings/archive.json}`
- [x] 交付 Debezium Outbox Connector 注册配置：`infra/debezium/register-memory-outbox.json`
- [x] 交付宿主机 Xray 黑名单出站配置：`infra/xray/sandbox-egress.json`（拦截私网/元数据/有害域名/有害 IP/BT/P2P/SMTP，定向放行 RustFS）
- [x] 交付沙箱内 TUN 路由与代理配置：`sandbox/network/{tun-setup.sh,guest-xray-tun.json}`
- [x] 交付沙箱最小权限 + SELinux 加固策略与 OCI 镜像：`sandbox/selinux/{dot_sandbox.te,dot_sandbox.fc,README.md}`、`sandbox/images/base/Dockerfile`
- [x] 新增数据库迁移 `backend/migrations/00002_phase2_memory_and_sandbox.sql`（`episodic_memories`、`archive_documents`、`archive_chunks`、`memory_outbox_events`、`assistant_sandboxes`、`assistants.archived_until_seq`）

### B. 混合检索记忆（`core/memory/{search,episodic,archive,indexer}` + ES v8 + Kafka）
- [x] 官方 SDK 全面对齐：`adapter/openai` 迁至 `github.com/openai/openai-go/v3`（Responses API SSE + Embeddings 512 维批量/Redis 缓存），`adapter/mcp` 迁至 `github.com/modelcontextprotocol/go-sdk/mcp`
- [x] 实现 `core/memory/search`（结构感知 Markdown/代码/时间线分块器、RRF $k=60$ 融合器、标准 Debezium OutboxEvent 协议）
- [x] 实现 `adapter/elasticsearch/`（官方 `github.com/elastic/go-elasticsearch/v8`，强制 `routing=user_id`、`analysis-ik` BM25 `tags^2 + content^1` + 512d `int8_hnsw` kNN + 幂等 Partial Update + `delete_by_query`）
- [x] 实现 `adapter/kafka/` 与 `backend/cmd/indexer/`（纯 Go `github.com/twmb/franz-go` 攒批消费、仅正文/tags 变化算 Embedding、状态变更免 Embedding、DLQ 死信与 `--reindex` 全量回填）
- [x] 实现精简 `core/memory/episodic` + `adapter/postgres/episodic_repo.go`（砍掉写死 `kind`/`title`/`confidence`；自由标签 Top-30 收敛 + 非硬过滤；双时间 `valid_to`/`superseded_by`；同 PG 事务写 Outbox）
- [x] 实现 `core/memory/archive` + `adapter/postgres/archive_repo.go`（对话时间线增量与 Compact 前兜底归档、文档/笔记、Tavily `web_extract(save_to_archive)` 网页快照、图片 + PDF 统一走 `gpt-6.2-astra` Base64 提取并拒绝音视频；Neighbor Expansion）
- [x] 扩展 `MemoryCurator` 协同维护 L1 `working` + L2 `episodic` 并触发轮末对话归档；注册主 Agent 工具 `episodic_memory_search`、`episodic_memory_record`、`episodic_memory_invalidate`、`archive_search`、`media_inspect`（图片/PDF Base64 按需水合，绝不自动塞上下文）

### C. 云端沙箱子系统（CubeSandbox + `yuki-sandboxd`）
- [x] 实现 `backend/internal/sandboxd/` 与 `backend/cmd/sandboxd/`：
  - 持久化、可复用、同步超时自动转异步的 Linux PTY Shell 会话引擎（`creack/pty` + 内核 termios 关回显 + `source` 临时脚本与拆分随机哨兵 + 长轮询 RingBuffer + `-pgid` 进程组信号清理 + 清洗敏感环境变量）
  - 安全工作区路径防软链穿越 + 文件读取/目录列表/原子写入/乐观锁 SHA-256 精准编辑 + 零永久凭证 Presigned URL 流式导入导出 RustFS
- [x] 实现 `core/sandbox` + `adapter/postgres/sandbox_repo.go` + `adapter/cubesandbox/`（CubeAPI 控制面三态生命周期 + CubeProxy 数据面 + AES-256-GCM Token 加密 + RustFS Presign 编排与 `HeadObject` 验真）
- [x] 注册 10 个沙箱内置工具（`sandbox_shell_*`、`sandbox_file_*`），挂载用户端 L2/L3 与沙箱管理 REST API 并全量同步 `docs/api/openapi.yaml`

### D. 验证与提交
- [x] 更新 `internal/core/arch_test.go`（严禁 `core` 引入 `openai-go`、`go-elasticsearch`、`franz-go`、`modelcontextprotocol`、`creack/pty`、`clickhouse-go`、`google.golang.org/grpc`）
- [x] 补齐全量单元测试并通过 `docker compose config --quiet`、`go build ./...`、`go vet ./...`、`go test -race -count=1 ./...`（28 个测试包全绿）

### E. 日志审计数据湖与风控策略下发（Round 2）
- [x] 新增 ClickHouse 24.8 服务与初始化 DDL `infra/clickhouse/init.sql`（ZSTD MergeTree `dot_audit.audit_logs` & `dot_audit.llm_request_logs`，90 天 TTL）、`infra/debezium/register-audit-outbox.json`，宿主机 `infra/xray/sandbox-egress.json` 开启 gRPC API `:10085`（`StatsService`/`RoutingService`/`HandlerService`）与 `stats`
- [x] 新增迁移 `backend/migrations/00003_phase2_audit_and_risk.sql`（防篡改哈希链 `audit_events`、`audit_outbox_events`、版本化 `risk_policies` 及默认基线策略种子）
- [x] 实现 `pkg/redact`（`StripBase64DataURIs` & `SanitizeAuditJSON`）、`core/audit`（控制面哈希链、高频 Outbox、Claim-Check 原始 LLM JSON 去 Base64 落 RustFS、SELinux AVC 解析器）与 `core/risk`（单调版本 `PolicyCache`、Tool AVC 预检引擎、双 Topic 原子下发）
- [x] 实现官方 `adapter/clickhouse`（`clickhouse-go/v2` ZSTD 批量入库）、`adapter/rustfs/audit_archive.go`（Claim-Check gzip + JSONL 冷归档）、`adapter/xray`（原生 gRPC `StatsService`/`RoutingService` 客户端）、`adapter/kafka/{audit_consumer,policy_consumer}.go`、`adapter/postgres/{audit_repo,risk_repo}.go` 与独立守护进程 `backend/cmd/audit-sink`
- [x] 全链路埋点与 Admin 接口：`adapter/openai` 原始请求去 Base64 审计 Hook（上游 OpenAI 仍发真实 Base64）、`core/agent` Step 5 Tool AVC 拦截与 `tool_call_avc` 审计、`core/sandbox` + `sandboxd` 沙箱调用审计与 SELinux AVC 自动熔断、Admin 低频审计查询与风控策略下发 REST API（100% 同步 `docs/api/openapi.yaml`）及 `wire_api`/`wire_worker` Kafka 实时策略热刷新

---

## 二、开发轮次记录（Round Logs）

### Round 1 — 2026-12-02

#### 本轮计划（Plan）
依据确认后的 [docs/phase2/design.md](design.md)，完成整个 Phase 2 的全部基础设施/安全配置、数据库迁移、官方 SDK 对齐、记忆系统（L2/L3 + ES v8 + Debezium + Kafka Indexer）、沙箱系统（CubeSandbox + `dot-sandboxd` + Xray/TUN + SELinux）、Agent 工具、REST API、OpenAPI 契约与 `-race` 单元测试：

1. **依赖引入与官方 SDK 对齐**：
   - 已引入 `github.com/twmb/franz-go`（Kafka KRaft 客户端）、`github.com/creack/pty`（Linux PTY）、`github.com/openai/openai-go/v3`（OpenAI Responses + Embeddings 官方 SDK）、`github.com/elastic/go-elasticsearch/v8`（ES 官方 v8 SDK）、`github.com/modelcontextprotocol/go-sdk/mcp`（MCP 官方 Go SDK）。
   - 将 V1 的 `adapter/openai/client.go` 升级至官方 `openai-go/v3`（严格保留 6 档推理强度、Base64-only、`encrypted_content` 全量回放、stateless HTTP POST+SSE 红线），并在同包补充 `embeddings.go`。
   - 将 V1 的 `adapter/mcp/client.go` 升级至官方 `modelcontextprotocol/go-sdk/mcp`（支持 `StreamableClientTransport` 与 `CommandTransport`）。
2. **基础设施与安全配置**：
   - 更新 `docker-compose.yaml`、`.env.example`
   - 新增 `infra/elasticsearch/{Dockerfile,mappings/episodic.json,mappings/archive.json}`、`infra/debezium/register-memory-outbox.json`、`infra/xray/sandbox-egress.json`
   - 新增 `sandbox/images/base/Dockerfile`、`sandbox/network/{tun-setup.sh,guest-xray-tun.json}`、`sandbox/selinux/{dot_sandbox.te,dot_sandbox.fc,README.md}`
3. **数据库迁移与配置扩展**：
   - 新增 `backend/migrations/00002_phase2_memory_and_sandbox.sql`
   - 扩展 `backend/internal/app/config.go`（OpenAI Embeddings、Elasticsearch、Kafka、CubeSandbox 配置项）
4. **记忆核心、ES、Kafka Indexer 与工具集成**：
   - 新增 `backend/internal/core/memory/{search,episodic,archive,indexer}/`
   - 新增 `backend/internal/adapter/openai/embeddings.go`、`backend/internal/adapter/elasticsearch/`、`backend/internal/adapter/kafka/`、`backend/internal/adapter/postgres/{episodic_repo,archive_repo}.go`、`backend/cmd/indexer/main.go`
   - 升级 `backend/internal/core/agent/`（`ToolResult.InspectAssets` 支持 `media_inspect` Base64 下一 Step 水合、Compact 前兜底归档、统一 `MemoryCurator` L1+L2+时间线归档）与 `backend/internal/core/agent/tools/{memory,tavily}.go`
5. **沙箱 Guest Agent、CubeSandbox 后端与工具集成**：
   - 新增 `backend/internal/sandboxd/`、`backend/cmd/sandboxd/main.go`
   - 新增 `backend/internal/core/sandbox/`、`backend/internal/adapter/cubesandbox/`、`backend/internal/adapter/postgres/sandbox_repo.go`、`backend/internal/core/agent/tools/sandbox.go`
6. **REST API、App 装配、OpenAPI 与验证**：
   - 新增 `backend/internal/delivery/httpapi/{memory,sandbox}.go`，更新 `routes.go`、`routes_test.go`、`wire_api.go`、`wire_worker.go`、`arch_test.go`、`docs/api/openapi.yaml`
   - 执行全量构建、静态检查、`-race` 单元测试与原子化提交。

#### 本轮改动
1. **设计文档与治理（commit `ca5962f`）**：新增 `docs/phase2/design.md` 并更新 `docs/phase2/todo.md`。
2. **基础设施、Xray/TUN 黑名单、SELinux 与 OCI 沙箱镜像（commit `75c8d19`）**：
   - `docker-compose.yaml`（PG17 逻辑 WAL + 10GB `max_slot_wal_keep_size`、ES 8 + `analysis-ik`、Kafka KRaft、Debezium Connect、宿主机 `xray-egress`）与 `.env.example`；
   - `infra/elasticsearch/{Dockerfile,mappings/episodic.json,mappings/archive.json}`、`infra/debezium/register-memory-outbox.json`、`infra/xray/sandbox-egress.json`；
   - `sandbox/images/base/Dockerfile`、`sandbox/network/{guest-xray-tun.json,tun-setup.sh}`、`sandbox/selinux/{dot_sandbox.te,dot_sandbox.fc,README.md}`。
3. **官方 Go SDK 迁移与 Embeddings 客户端（commit `ad46b89`）**：
   - `backend/internal/adapter/openai/{client,embeddings,client_test}.go` 迁移至官方 `openai-go/v3`（Responses API 流式 SSE 严格保留全部 9 条红线 + 512d 批量 Embeddings 与 Redis 查询缓存）；
   - `backend/internal/adapter/mcp/{client,client_test}.go` 迁移至官方 `modelcontextprotocol/go-sdk/mcp`（Streamable HTTP + stdio）；
   - `backend/internal/core/arch_test.go` 扩展禁用列表守护四层依赖边界。
4. **数据库迁移与配置（commit `7baeda9`）**：
   - `backend/migrations/00002_phase2_memory_and_sandbox.sql`（`episodic_memories`、`archive_documents`、`archive_chunks`、`memory_outbox_events`、`assistant_sandboxes`、`assistants.archived_until_seq`）；
   - `backend/internal/app/config.go` 新增 ES、Kafka、OpenAI Embeddings、CubeSandbox 配置与校验。
5. **L2/L3 记忆、ES v8、Kafka Indexer（commit `fec79a6`）**：
   - `backend/internal/core/memory/{search,episodic,archive,indexer}/` 及完整单测；
   - `backend/internal/adapter/elasticsearch/`（官方 `go-elasticsearch/v8`）、`backend/internal/adapter/kafka/`（`franz-go`）、`backend/internal/adapter/postgres/{episodic_repo,archive_repo}.go`、`backend/cmd/indexer/main.go`（支持实时 CDC 消费与 `--reindex` 回填）。
6. **云端沙箱 `dot-sandboxd` 与 CubeSandbox（commit `1ecf1d5`）**：
   - `backend/internal/sandboxd/` + `backend/cmd/sandboxd/main.go`（真实 Linux PTY 持久会话、同步自动转异步、长轮询、`-pgid` 信号清理、防软链穿越、乐观锁编辑、Presigned URL 导入导出）；
   - `backend/internal/core/sandbox/`、`backend/internal/adapter/cubesandbox/`、`backend/internal/adapter/postgres/sandbox_repo.go`、`backend/internal/core/media/service.go`（`PrepareSandboxImport`/`PrepareSandboxExport`）。
7. **Agent Loop 工具、统一 Curator、REST API 与 OpenAPI（commit `5d266c0`）**：
   - `backend/internal/core/agent/{ports,loop,runner,persist,compact,curator,phase2_test}.go`；
   - `backend/internal/core/agent/tools/{memory,sandbox,tavily}.go`；
   - `backend/internal/delivery/httpapi/{memory,sandbox,routes,routes_test}.go`、`backend/internal/app/{bridges,wire_api,wire_worker}.go`、`docs/api/openapi.yaml`。
8. **验证结果**：
   - `docker compose config --quiet`：PASS
   - `bash -n sandbox/network/tun-setup.sh` & 全部 5 份新增 JSON 配置校验：PASS
   - `go -C backend build ./...`（含 `cmd/{api,worker,migrate,indexer,sandboxd}` 全部 5 个可执行程序）：PASS
   - `go -C backend vet ./...`：PASS
   - `go -C backend test -race -count=1 ./...`：全部 **22 个测试包** PASS（含真实 Linux PTY 会话测试、架构边界测试、OpenAPI 路由 100% 对齐测试、官方 OpenAI/MCP/ES SDK 合约测试）。

#### 距离架构设计提案的差距
1. **真实外部中间件全链路联调待执行**：按本轮约定本地暂未拉起 Docker 栈，尚未针对真实运行的 PostgreSQL 17 逻辑复制槽 + Debezium Connector + Kafka KRaft + Elasticsearch 8 (`analysis-ik` 插件) + CubeSandbox (KVM/PagetableVM) + 宿主机 Xray/沙箱内 TUN 执行端到端冒烟测试。
2. **SELinux 策略与 microVM 引导集成实测待在目标宿主机/Guest 内核验证**：`sandbox/selinux/{dot_sandbox.te,dot_sandbox.fc}` 与 `sandbox/network/tun-setup.sh` 已完整交付，需在开启 SELinux Enforcing 的 CubeSandbox Guest 内核（如 OpenCloudOS / RHEL / Debian SELinux）上实际编译 `dot_sandbox.pp`、运行 `semodule -i` 并实测 `dot_workspace_t` 权限阻断与 `tun0` kill-switch 链路；同时 CubeSandbox microVM 的 init 引导脚本需按具体 CubeTemplate 规范串接 `dot-tun-setup` → `xray(UID 998)` → `envd(:49983)` + `dot-sandboxd(UID 999, :49990)`。
3. **后台空闲沙箱自动休眠与 Outbox 过期清理定时调度器待挂载**：`sandbox.Service.PauseIdleSandboxes` 方法与 `memory_outbox_events(created_at)` 索引已就绪，但尚未在 `cmd/worker` 中注册定期触发 `PauseIdleSandboxes` 和清理已消费 `memory_outbox_events` 的系统级 Temporal Schedule / 定时协程。
4. **ES 向量量化进一步压缩与大规模压测待补齐**：当前 ES Mapping 采用 ES 8.17 原生 `int8_hnsw`（512 维，已较 float32 1536d 省约 12x 内存）；如未来达到十亿级切片可切换 `bbq_hnsw`（1-bit 二值量化 + oversampling rescore）并补齐 10 万租户模拟压测与 PG 按 `user_id` 哈希分区迁移脚本。
5. **数据库仓储代码生成（`sqlc`）与 WebP 缩略图**：沿用 V1 现状（手写强类型 `pgx/v5` 仓储、纯 Go JPEG 缩略图），且前端 `frontend/app` 与 `frontend/admin` 尚未对接 Phase 2 新增的记忆与沙箱管理界面。

---

### Round 2 — 2026-12-02

#### 本轮计划（Plan）
依据确认后的 [docs/phase2/design.md](design.md) 第四部分，落地全链路日志审计数据湖（Outbox → Debezium → Kafka → ClickHouse / RustFS）与基于 Kafka 的风控策略下发体系：

1. **基础设施、DDL 与数据库迁移**：
   - 更新 `docker-compose.yaml`（新增 ClickHouse 服务挂载初始化 DDL，宿主机 `xray-egress` 暴露 gRPC API `:10085`）、`.env.example` 与 `backend/internal/app/config.go`；
   - 升级 `infra/xray/sandbox-egress.json` 开启 `api`（`StatsService`/`RoutingService`/`HandlerService`）与 `stats`；
   - 新增 `infra/clickhouse/init.sql`（ZSTD MergeTree 表 `audit_logs`、`llm_request_logs`，按月分区 + 90 天 TTL）与 `infra/debezium/register-audit-outbox.json`；
   - 新增迁移 `backend/migrations/00003_phase2_audit_and_risk.sql`（防篡改哈希链 `audit_events`、`audit_outbox_events`、`risk_policies`）。
2. **核心脱敏、审计与风控领域层（零外部 SDK）**：
   - 扩展 `backend/pkg/redact/`：新增 `StripBase64DataURIs`（剥离模型请求 JSON 中全部内联 Base64）与 `RedactJSONSecrets`；
   - 新增 `backend/internal/core/audit/`（统一 `Event`、哈希链控制面审计、Claim-Check 模型原始 JSON 落 RustFS + Outbox、SELinux `avc: denied` 解析器）；
   - 新增 `backend/internal/core/risk/`（版本化 `Policy`/`PolicySpec`、单调版本热刷新 `PolicyCache`、`EvaluateToolAVC` 拦截器、`Service.DispatchPolicy` 原子落库 + Outbox 下发）；
   - 更新 `backend/internal/core/arch_test.go` 禁止 `core` 引入 `clickhouse-go` 与 `grpc`。
3. **ClickHouse / RustFS / Kafka / Xray API 适配器与 `cmd/audit-sink`**：
   - 新增 `backend/internal/adapter/clickhouse/`（官方 `github.com/ClickHouse/clickhouse-go/v2` 批量入库）；
   - 新增 `backend/internal/adapter/rustfs/audit_archive.go`（gzipped JSONL 冷归档 + Claim-Check 原始模型 JSON 归档）；
   - 新增 `backend/internal/adapter/xray/`（基于 `google.golang.org/grpc` 的轻量 Xray `StatsService` 采集 + `RoutingService` 动态黑名单下发客户端）；
   - 新增 `backend/internal/adapter/kafka/{audit_consumer,policy_consumer}.go`（`dot.audit.events.v1` 攒批消费双写 ClickHouse + RustFS、`dot.risk.policy.v1` 多端热更新与 Xray 同步）；
   - 新增 `backend/internal/adapter/postgres/{audit_repo,risk_repo}.go` 与 `backend/cmd/audit-sink/main.go`。
4. **埋点接入、Admin 接口、OpenAPI 与验证**：
   - `adapter/openai/client.go` 挂载模型原始请求/响应 JSON 脱敏去 Base64 审计 Hook；
   - `core/agent` Step 5 接入 `ToolAVC` 拦截与 `tool_call_avc` 审计事件；
   - `core/sandbox` 与 `internal/sandboxd` 接入沙箱调用审计与 SELinux AVC 采集/自动熔断；
   - `delivery/httpapi/` 新增 `GET /api/v1/admin/audit-logs`（仅查低频 PG 审计）、`GET /api/v1/admin/risk-policies`、`POST /api/v1/admin/risk-policies/dispatch`，同步更新 `docs/api/openapi.yaml`、`wire_api.go`、`wire_worker.go`；
   - 全量执行 `docker compose config --quiet`、`go build ./...`、`go vet ./...`、`go test -race -count=1 ./...` 并原子化提交。

#### 本轮改动
1. **架构设计与计划落盘（commit `d865504`）**：在 `docs/phase2/design.md` 补充第四部分（分层审计数据湖、Base64 剥离 Claim-Check、Xray gRPC 采集与同步、Kafka 风控策略下发 vs Redis Pub/Sub 职责边界）并在 `docs/phase2/todo.md` 登记 Round 2 计划。
2. **基础设施、DDL、Xray API 与迁移（commit `2f09158`）**：
   - 更新 `docker-compose.yaml`（新增 ClickHouse 24.8 服务、宿主机 `xray-egress` 暴露 `127.0.0.1:10085` gRPC API）、`.env.example`、`backend/internal/app/config.go`；
   - 升级 `infra/xray/sandbox-egress.json`（开启 `api` `StatsService`/`RoutingService`/`HandlerService`、`stats` 与 `policy` 流量统计）；
   - 新增 `infra/clickhouse/init.sql`（`dot_audit.audit_logs` 与 `dot_audit.llm_request_logs`，ZSTD MergeTree 按月分区 90 天 TTL）、`infra/debezium/register-audit-outbox.json`、`backend/migrations/00003_phase2_audit_and_risk.sql`（防篡改哈希链 `audit_events`、`audit_outbox_events`、`risk_policies` + v1 默认基线策略）。
3. **核心脱敏、审计与风控领域层（commit `0616c20`）**：
   - `backend/pkg/redact/{redact,redact_test}.go`：新增 `StripBase64DataURIs`（把任意 `data:<mime>;base64,...` 替换为 `[base64_stripped mime=<m> sha256=<prefix> b64_bytes=<n>]`）与 `SanitizeAuditJSON`（递归脱敏密钥字段 + 剥离内联 Base64）；
   - `backend/internal/core/audit/{types,selinux,ports,service,service_test}.go`：实现统一 `Event`、SHA-256 防篡改哈希链 `ComputeEventHash`、低频 PG 控制面审计、高频 Outbox 遥测、Claim-Check 原始 LLM JSON 压缩归档与 Linux SELinux `avc: denied` 解析器；
   - `backend/internal/core/risk/{types,avc,ports,service,service_test}.go`：实现版本化 `PolicySpec`、线程安全单调版本 `PolicyCache`（预编译正则）、确定性 Tool AVC 评估（租户覆写、精确/通配禁用、单轮调用上限、参数正则拦截、动态升级至 Review Agent）与原子双 Topic 下发；
   - `backend/internal/core/arch_test.go`：追加禁用 `github.com/ClickHouse/clickhouse-go` 与 `google.golang.org/grpc`。
4. **ClickHouse v2、RustFS、Kafka、Xray gRPC 适配器与 `cmd/audit-sink`（commit `d4d2fe5`）**：
   - `backend/internal/adapter/clickhouse/{sink,sink_test}.go`：基于官方 `github.com/ClickHouse/clickhouse-go/v2` 实现 ZSTD 原生批量写入 `audit_logs` & `llm_request_logs` 及 `MultiSink` 扇出；
   - `backend/internal/adapter/rustfs/audit_archive{,_test}.go`：实现 `PutGzipJSON`（Claim-Check 原始模型 JSON）与 `AuditArchiveSink`（按日分区 gzipped JSONL 冷归档）；
   - `backend/internal/adapter/xray/{client,client_test}.go`：基于 `google.golang.org/grpc` + `protowire` 实现轻量原生 gRPC 客户端（零 `xray-core` 依赖膨胀），支持 `StatsService/QueryStats` 与 `RoutingService/RemoveRule+AddRule`（限定 `sandbox-socks-in`/`sandbox-http-in` 防误伤管理端口），并在本地真实 `grpc.NewServer()` 下完成单测闭环；
   - `backend/internal/adapter/kafka/{audit_consumer,policy_consumer,audit_consumer_test}.go`：实现 `dot.audit.events.v1` 攒批双写消费者 + DLQ + 主动发布，以及 `dot.risk.policy.v1` 多端广播/共享组 `PolicyWatcher`；
   - `backend/internal/adapter/postgres/{audit_repo,risk_repo}.go`：通过 PG 事务级 Advisory Lock 保障 `audit_events` 哈希链与 `risk_policies` 版本号严格单调并同事务写 `audit_outbox_events`；
   - `backend/cmd/audit-sink/main.go`：统一编排 Kafka → ClickHouse+RustFS 消费入湖、30s 定时 Xray gRPC 流量采集入 Kafka、Kafka → Xray 动态黑名单实时同步。
5. **全链路埋点、Admin 接口、OpenAPI 与装配（commit `b5905ed`）**：
   - `backend/internal/adapter/openai/{client,audit_hook_test}.go`：新增 `LLMAuditHook` 捕获原始请求/响应 JSON 与耗时用量（单测验证：发往 OpenAI 上游仍保留完整真实 Base64 Data URI 严守平台红线 #3，而落入 RustFS 审计归档的副本已 100% 剥离 Base64）；
   - `backend/internal/core/agent/{types,ports,loop,runner,audit_risk_test}.go`：Step 5 接入 Tool AVC 预检（在 Review Agent 之前静态阻断或动态升级）并全量发射 `tool_call_avc` 遥测；
   - `backend/internal/core/sandbox/{service,audit_selinux_test}.go` & `backend/internal/sandboxd/{selinux,selinux_test,server}.go`：接入 `sandbox_call` 审计、`HandleSELinuxAVC`（高危告警 + 按策略 `auto_kill_on_avc` 自动销毁重置沙箱）与 `GET /v1/security/avc`；
   - `backend/internal/delivery/httpapi/{audit_risk,admin,account,routes,routes_test}.go` & `docs/api/openapi.yaml`：新增 Admin 专属 `GET /api/v1/admin/audit-logs`（仅查低频 PG 控制面审计，不扫全量日志）、`GET /api/v1/admin/risk-policies`、`POST /api/v1/admin/risk-policies/dispatch`，并为关键管理动作补齐控制面审计；
   - `backend/internal/app/{bridges,wire_api,wire_worker}.go`：`cmd/api` 与 `cmd/worker` 均装配启动期 PG 快照加载 + 后台 Kafka `dot.risk.policy.v1` 热刷新协程、去 Base64 模型原始审计 Hook、Tool AVC 与沙箱 SELinux 联动。
6. **验证结果**：
   - `docker compose config --quiet`：PASS
   - `go -C backend build ./...`（含 `cmd/{api,worker,migrate,indexer,sandboxd,audit-sink}` 全部 6 个可执行程序）：PASS
   - `go -C backend vet ./...`：PASS
   - `go -C backend test -race -count=1 ./...`：全部 **28 个测试包** PASS（含 `arch_test.go` 四层边界检查、`routes_test.go` OpenAPI 100% 路由对齐与 Admin RBAC 校验、真实本地 Xray gRPC 服务端测试、OpenAI 上游保留 Base64 vs 审计剥离 Base64 双重验证、Tool AVC 拦截与动态升级测试、SELinux AVC 自动熔断重置测试）。

#### 距离架构设计提案的差距
1. **真实外部中间件全链路联调待执行**：按约定本地暂未启动 Docker 栈，尚未针对真实运行的 PostgreSQL 17 逻辑复制槽 + Debezium `dot-audit-outbox-connector` + Kafka KRaft（含 `dot.risk.policy.v1` `cleanup.policy=compact` topic 参数初始化）+ ClickHouse 24.8 + RustFS + 宿主机 Xray-core gRPC API `:10085` 进行端到端联调与延迟压测。
2. **宿主机/Guest SELinux AVC 实时采集守护回传待部署对接**：`core/sandbox.HandleSELinuxAVC` 与 `dot-sandboxd` 的 `GET /v1/security/avc` 已就绪，但在开启 SELinux Enforcing 的宿主机/microVM 上，仍需在生产部署阶段配齐宿主机 `auditd` 日志采集器（或 `cmd/audit-sink` / CubeSandbox 宿主机 agent 周期轮询/推送）将真实内核 `avc: denied` 日志路由至 `HandleSELinuxAVC` 或 `dot.audit.events.v1`。
3. **ClickHouse 生产高可用与 RustFS 生命周期策略自动化**：当前 `docker-compose.yaml` 与 `infra/clickhouse/init.sql` 面向单节点开发/中小规模部署（`MergeTree` + 90 天 TTL）；生产多副本集群需切换为 `ReplicatedMergeTree` + ClickHouse Keeper，并在 RustFS Bucket 侧配置 `audit/llm-raw/` 与 `audit/archive/` 前缀的 365 天自动过期 Lifecycle Rule，同时补充 `audit_outbox_events` 周期性历史清理任务（如保留 7 天后批量 `DELETE`）。
4. **管理后台前端 UI 与审计哈希链离线巡检 CLI 待对接**：后端已完整交付 `GET /api/v1/admin/audit-logs`、`GET /api/v1/admin/risk-policies`、`POST /api/v1/admin/risk-policies/dispatch`，但 `frontend/admin`（Next.js 管理后台）尚未新增对应的低频安全审计列表页与风控策略编辑/下发表单；同时离线校验 `audit_events` 全链 `prev_hash`/`event_hash` 完整性的独立巡检子命令可在后续迭代补充。

---

### Round 3（全栈真机联调与 Xray 26 gRPC 修复）— 2026-12-02

#### 本轮改动
1. **Podman + SELinux 基础设施全栈拉起与 `docker-compose.yaml` 兼容修复**：
   - `docker-compose.yaml`：为全部 5 处只读 Bind Mount 补充 `:ro,z` SELinux relabel 标记（兼容标准 Docker 与 SELinux Enforcing 宿主机 Podman），为 `elasticsearch` 和 `xray-egress` 构建项显式声明 `image` 与 `build.network: host`；
   - 拉起全部 10 个中间件容器（PG17、Redis、RustFS、Temporal + UI、ES8、Kafka KRaft、Debezium、ClickHouse 24.8、带 Loyalsoldier + Chocolate4U `geosite.dat`/`geoip.dat` 的 Xray 26.11.9），完成 DB 迁移、Kafka 3 Topic 初始化（含 `dot.risk.policy.v1` `cleanup.policy=compact`）与双 Debezium Connector 注册运行。
2. **修复 Xray 26.11.9 动态风控规则 gRPC 同步协议与路由兜底缺陷**：
   - `backend/internal/adapter/xray/client.go` & `client_test.go`：对照上游 `XTLS/Xray-core` 26 官方 `app/router/config.proto`、`common/geodata/geodat.proto` 与 `app/router/router.go`，修复 4 处联调暴露的真实 Bug：
     1. 修正 `RoutingRule` Wire 字段号（`inbound_tag=8`、`protocol=9`、`rule_tag=19`，修复旧值 `7/16/18` 导致的 `proto: cannot parse invalid wire-format data`）；
     2. 升级 `domain`（字段 2）与 `ip`（字段 10）为 Xray 26 `DomainRule` / `IPRule` 封装，并原生支持动态下发 `geosite:` / `geoip:` / `ext:` 规则；
     3. 按条件分类拆分为独立 `rule_tag`（`-domains` / `-ips` / `-ports` / `-bittorrent`）满足 Xray 禁止重复 `ruleTag` 约束，并新增 `ListRules` 巡检方法；
     4. 将 `AddRuleRequest.shouldAppend` 设为 `true`，避免 `false` 清空静态 `xray-api` / `direct-rustfs` / `geosite` 基线规则；
   - `infra/xray/sandbox-egress.json`：移除末尾冗余的 `network: tcp,udp -> direct-public` 兜底规则，修复 `IPIfNonMatch` 二阶段 DNS 解析后私有 IP SSRF 阻断被提前短路以及动态追加规则无法命中的问题（未命中规则自然回落至默认第一个 outbound `direct-public`）。
3. **端到端全链路联调验证结果（39/39 通过）**：
   - 后端 4 进程（`cmd/{api,worker,indexer,audit-sink}`）全部在线，`/healthz` & `/readyz`（PG/Redis/RustFS/Temporal/ES 五项全 `ok`）；
   - 端到端验证：邀请码注册 + Refresh Token 轮换 + `sync/bootstrap` + Assistant/Working-Memory + Temporal Schedule 真实创建/修改/删除 + Custom MCP CRUD + RustFS Multipart 上传与预签名下载（字节一致）+ Client WebSocket 建连与实时 `message.created` 推送及 `ack_read`；
   - 风控与审计闭环验证：管理后台下发新版风控策略后，`worker` 与 `audit-sink` 均经 Kafka `dot.risk.policy.v1` 实时热更新并同步至宿主机 Xray gRPC，实测 Xray 代理阻断 `127.0.0.1`、`169.254.169.254`、静态 `geosite`/矿池域名与动态下发测试域名；PG → Debezium → Kafka → `audit-sink` → ClickHouse `dot_audit.audit_logs` 已实时写入 `control_plane`、`xray_egress` 与 `llm_raw_request` 三类记录；
   - `go -C backend test -race ./...`：全部测试包 PASS。

#### 距离架构设计提案的差距
1. **真实上游 LLM / Tavily 调用与 Embedding 向量检索验收**：本地联调 `.env` 中 `OPENAI_API_KEY` 与 `TAVILY_API_KEY` 仍为占位符，Temporal `ExecuteStepActivity` 已验证触发并直达 OpenAI Responses 接口（返回 `401 Unauthorized`），填入有效密钥后即可完成端到端多气泡回复、工具审核与 ES 向量入库验收。
2. **CubeSandbox 宿主机与 Guest SELinux AVC 实机联调**：按本轮联调范围暂未拉起 CubeSandbox VM，宿主机/Guest 真实 `auditd` `avc: denied` 采集回传仍待部署阶段联调。
3. **ClickHouse 生产高可用与 RustFS 生命周期策略、审计哈希链离线巡检 CLI**：同 Round 2，留待生产化运维阶段补齐。

---

### Round 4（管理后台动态配置 Provider / 模型 / Tavily，去除环境变量硬编码依赖）— 2026-12-02

#### 本轮计划（Plan）
将 LLM（OpenAI Responses / Embeddings）与 Tavily 联网搜索的 Provider 接入信息（Base URL、AES-256-GCM 加密 API Key、超时/缓存参数）及模型目录（对话模型、向量模型、上下文上限、推理强度）全面迁移至数据库 + 管理后台动态配置，支持 `cmd/api`、`cmd/worker`、`cmd/indexer` 热生效（环境变量仅保留为可选兜底）：

1. **数据库迁移**：新增 `backend/migrations/00004_providers_and_models.sql`，创建 `providers` 与 `provider_models` 表并幂等预置默认 `OpenAI`（含 `gpt-6.2-astra`、`text-embedding-3-small`）与 `Tavily`（密钥留空待后台填写）。
2. **核心领域与持久化**：
   - 新增 `backend/internal/core/provider/{types,ports,service,service_test}.go`（AES-256-GCM 密钥加解密与脱敏提示、6 档推理强度与 Astra 272k/128k 校验、5s 内存缓存与写后立即失效、LLM/Embedding/Tavily 动态路由解析）；
   - 新增 `backend/internal/adapter/postgres/provider_repo.go`。
3. **动态运行时适配器与装配**：
   - 在 `backend/internal/adapter/openai/` 新增动态路由 `DynamicClient` 与 `DynamicEmbeddingClient`（按 `(baseURL, keyHash)` 复用 SDK 连接池）；
   - 在 `backend/internal/adapter/tavily/` 新增 `DynamicClient`（动态读取后台配置的 Tavily Key/URL/缓存时长）；
   - 更新 `backend/internal/core/agent/`（Reviewer/Curator/Compact 动态读取 `system_settings`）、`backend/internal/core/chat/`（默认对话模型回落）、`backend/internal/app/{wire_api,wire_worker,bridges}.go` 与 `backend/cmd/indexer/main.go`。
4. **HTTP API 与 OpenAPI 契约**：
   - 新增 `backend/internal/delivery/httpapi/providers.go`，注册 `/api/v1/admin/providers{,/:id,/:id/test}`、`/api/v1/admin/models{,/:id}` 与 `/api/v1/models`（用户可用模型目录），全量补齐控制面审计与 RBAC 单测；
   - 同步更新 `docs/api/openapi.yaml` 与 `.env.example`。
5. **管理后台前端与全栈联调**：
   - 在 `frontend/admin` 新增 `/providers`（模型与服务商配置页，含大模型服务商、模型目录、联网搜索 Tavily 独立配置与在线连接测试），并将 `/settings`、`/templates` 模型输入升级为后台实时模型选择器；
   - 执行实时 DB 迁移、重编并重启后台进程、运行 `go test -race` / `tsc` / `eslint` / `next build` 及全链路 E2E 验证后原子提交。

#### 本轮改动
1. **数据库迁移（`backend/migrations/00004_providers_and_models.sql`）**：
   - 新增 `providers`（`category IN ('llm','search')`、`driver IN ('openai_responses','tavily')`、AES-256-GCM 密文列 `api_key_enc`、脱敏提示 `api_key_hint`、`extra_config` JSONB、每类唯一默认部分索引）与 `provider_models`（`model_type IN ('chat','embedding')`、上下限/向量维度/6 档推理强度、每类型唯一默认部分索引）；
   - 幂等预置默认 `OpenAI`（含 `gpt-6.2-astra` 272k/128k 与 `text-embedding-3-small` 512d）和 `Tavily`（密钥留空，管理后台即开即配）。
2. **核心领域与持久化**：
   - `backend/internal/core/provider/{types,ports,service,service_test}.go`：实现 AES-256-GCM 密钥加解密、脱敏掩码（绝不回传明文）、留空保留原密钥、Astra 272k/128k 与 6 档 `reasoning_effort` 强校验、5s 内存缓存与写后立即失效、LLM/Embedding/Tavily 动态路由解析（兼容非占位符环境变量兜底）；
   - `backend/internal/adapter/postgres/provider_repo.go`：事务安全维护每类/每类型唯一 `is_default` 切换。
3. **动态运行时适配器与全进程接入**：
   - `backend/internal/adapter/openai/{dynamic,dynamic_test}.go` & `backend/internal/adapter/tavily/dynamic.go`：实现按 `(baseURL, sha256(apiKey))` 复用连接池的 `DynamicClient` / `DynamicEmbeddingClient` / `tavily.DynamicClient` 及 `ProbeOpenAICompatible` / `ProbeTavily` 在线连通性探测；
   - `backend/internal/core/agent/{reviewer,curator,loop,compact}.go`、`backend/internal/core/memory/archive/extractor.go`、`backend/internal/core/chat/service.go`、`backend/internal/app/{bridges,wire_api,wire_worker}.go`、`backend/cmd/indexer/main.go`：`cmd/api`、`cmd/worker`、`cmd/indexer` 全面切换至数据库动态解析 Provider/模型/Tavily 与 `system_settings`（含 `embedding_model`），后台修改 5s 内热生效、无需重启；
   - `.env.example` 明确将 `OPENAI_API_KEY` 与 `TAVILY_API_KEY` 标注为可选启动兜底项。
4. **HTTP API 与 OpenAPI 同步**：
   - `backend/internal/delivery/httpapi/{providers,routes,routes_test}.go` & `docs/api/openapi.yaml`：新增 10 个路由（`/api/v1/models` 及 `/api/v1/admin/{providers,models}` CRUD + `/providers/:id/test`），全部写操作写入 `audit_events` 控制面审计且绝不落盘明文密钥。
5. **验证结果**：
   - `go -C backend build ./...` & `go -C backend test -race ./...`：全部测试包 PASS（含四层边界 `arch_test.go`、OpenAPI 100% 路由覆盖与 Admin RBAC 单测、`core/provider` 与 `adapter/openai` 动态路由/探测单测）；
   - Live PG17 迁移 `00004_providers_and_models.sql` 成功；Live E2E 实测（16/16 PASS）：预置服务商查询、加密存储与掩码不泄露、部分更新保留密钥、本地模拟上游真机 `POST /test`（LLM + Tavily）、Astra/6 档校验拦截、用户态 `GET /api/v1/models` 过滤向量模型与零密钥外露、控制面审计留痕。

#### 距离架构设计提案的差距
1. **多节点写后即时失效广播**：当前 `api` 进程写后即时失效本地缓存，`worker` 与 `indexer` 依赖 5s 内存缓存自然刷新（最多 5s 延迟）；如需亚秒级全集群同步，后续可复用 Redis Pub/Sub 广播 `provider.updated` 失效事件。
2. **移动端（`frontend/app`）新建/编辑助手模型选择器对接**：后端已开放用户态 `GET /api/v1/models`，`frontend/app` 后续可在助手设置页直接下拉拉取管理员启用的对话模型列表。
3. **非 OpenAI 协议驱动扩展**：当前 LLM 驱动遵循平台红线 #4 严格限定 `openai_responses`（支持 OpenAI 官方及兼容网关），搜索驱动支持 `tavily`；后续如需多协议网关或额外搜索源，可基于 `category + driver` 直接扩展。

---

### Round 5（全量补齐并规范上游 Responses API `prompt_cache_key` ≤ 64 字符与确定性缓存路由）— 2026-12-03

#### 本轮计划（Plan）
核查所有发往上游 OpenAI Responses API（`POST /v1/responses`）的调用链，补齐遗漏的 `prompt_cache_key` 并消除超长（82~85 字符，超出 OpenAI 官方 64 字符上限）导致的缓存路由失效风险：
1. `backend/internal/adapter/openai/client.go` & `client_test.go`：
   - 新增 `normalizePromptCacheKey(raw, model, instructions)`：在适配器层强保证**每一次** `POST /v1/responses` 请求均必定携带非空且 `<= 64` 字符的 `prompt_cache_key`（空值自动按 `model + instructions` 确定性派生 `dot:auto:<sha256[:32]>`；超过 64 字符自动确定性哈希压缩为 `dot:<sha256[:48]>`），并将实际发出的规范化键值同步写入 `LLMAuditRecord.Meta.PromptCacheKey`。
   - 补充单测验证空值自动派生、超长（>64 字符）自动确定性压缩与合规键值原样透传。
2. `backend/internal/core/agent/{runner,compact,curator,reviewer}.go`：
   - 将主循环、Compact、Curator、Reviewer 四个调用方的 `PromptCacheKey` 统一规范为紧凑且全局唯一的 `<= 64` 字符格式：`dot:chat:<assistantID>:e<epoch>`（48 字符）、`dot:compact:<assistantID>`（48 字符）、`dot:curator:<assistantID>`（48 字符）、`dot:review:<userID>`（47 字符）。
   - 在 `runner.go` `resolveStepTools` 对动态 MCP 工具按名称稳定排序，防止工具列表顺序抖动击穿上游 KV Prefix Cache。
3. `backend/internal/core/memory/archive/{extractor,service_test}.go` & `backend/internal/app/bridges.go`：
   - 为 L3 图片/PDF 视觉提取链路（`visualLLMBridge.ExtractFromDataURI`）透传 `userID` 并显式补齐 `PromptCacheKey: dot:visual:<userID>`（47 字符），消除全仓唯一遗漏 `PromptCacheKey` 的上游 Responses 请求。
4. 全量执行 `go -C backend build ./...`、`go -C backend vet ./...`、`go -C backend test -race -count=1 ./...`，并重编重启本地运行中的 `api`、`worker`、`indexer` 服务验证生效。

#### 本轮改动
1. **适配器层强约束（`backend/internal/adapter/openai/{client,client_test}.go`）**：
   - 新增 `normalizePromptCacheKey(raw, model, instructions)`（上限 `64` 字符，严格符合 OpenAI Responses API `prompt_cache_key` 规范）：无条件为每一次 `POST /v1/responses` 请求设置 `prompt_cache_key`（调用方未传时按 `model + instructions` 确定性派生 `dot:auto:<sha256[:32]>`；超过 64 字符时确定性压缩为 `dot:<sha256[:48]>`），并同步记录规范化后的实际发送键至 `LLMAuditRecord.Meta.PromptCacheKey`。
   - 新增 `TestStreamResponseAlwaysSendsCompliantPromptCacheKey` 覆盖空值派生、超长压缩与确定性复用。
2. **全量上游调用方对齐 ≤ 64 字符键并消除遗漏**：
   - `backend/internal/core/agent/runner.go`：主循环升级为 `dot:chat:<assistantID>:e<epoch>`（48 字符，原 82 字符），并在 `resolveStepTools` 中按工具名稳定排序动态 MCP 工具以防顺序抖动击穿 KV Prefix Cache。
   - `backend/internal/core/agent/{compact,curator,reviewer}.go`：分别升级为 `dot:compact:<assistantID>`（48 字符，原 85 字符）、`dot:curator:<assistantID>`（48 字符，原 85 字符）、`dot:review:<userID>`（47 字符）。
   - `backend/internal/core/memory/archive/{extractor,service_test}.go` & `backend/internal/app/bridges.go`：为 L3 图片/PDF 视觉提取请求（`visualLLMBridge.ExtractFromDataURI`）透传 `userID` 并补齐 `PromptCacheKey: dot:visual:<userID>`（47 字符）与 `AuditUserID`。
3. **验证结果**：
   - `go -C backend build ./...`：**PASS**
   - `go -C backend vet ./...`：**PASS**
   - `go -C backend test -race -count=1 ./...`：**全部 29 个测试包 PASS**
   - 重编并重启本地运行中的 `api`、`worker` 与 `indexer` 进程，实机生效。

#### 距离架构设计提案的差距
1. **多节点 Provider 写后即时失效广播、CubeSandbox 宿主机 SELinux AVC 实时采集及 ClickHouse 生产高可用**：同 Round 2~4，留待后续生产化阶段补齐。

---

### Round 6（全仓彻底更名为 Yuki：Go 模块、基础设施、沙箱、前后端与文档）— 2026-12-03

#### 本轮计划（Plan）
将整个 Monorepo 从 `Dot` 彻底全量更名为 `Yuki`（GitHub 仓库 `github.com/AspirinMX/yuki`，移动端包名 `app.pagefault.yuki`，URL Scheme `yuki`），所有本地开发服务与基础设施容器均保持停机状态，完成后一次性提交：
1. **后端（`backend/`）**：
   - `backend/go.mod` 及全部 `.go` 文件导入路径与 `internal/core/arch_test.go`：`github.com/AspirinMX/dot` → `github.com/AspirinMX/yuki`。
   - 全量更新运行期默认配置、Kafka Topic / 消费组、ES 索引与分词器、ClickHouse 库名、RustFS 桶与主机白名单、Temporal 队列、Prompt Cache Key 前缀（`yuki:*`）、Xray 动态规则标签（保留 Xray `dotless:` 语法关键字不动）、MCP 客户端标识、`yuki-sandboxd` 守护进程脚本边界/前缀/环境变量、迁移 `00003_phase2_audit_and_risk.sql` 默认策略与全部单测夹具。
2. **基础设施、Compose、环境变量与云端沙箱**：
   - `docker-compose.yaml`、`.env.example` 与本地 `.env`（保留现有真实密钥，仅更新 `dot` 标识为 `yuki`）。
   - `infra/postgres/init.sql`、`infra/clickhouse/init.sql`、`infra/elasticsearch/mappings/{episodic,archive}.json`、`infra/debezium/{register-memory-outbox,register-audit-outbox}.json`、`infra/xray/sandbox-egress.json`。
   - `sandbox/images/base/Dockerfile`、`sandbox/network/tun-setup.sh`，将 `sandbox/selinux/dot_sandbox.{te,fc}` 重命名为 `yuki_sandbox.{te,fc}` 并更新 `sandbox/selinux/README.md`。
3. **移动端与管理后台（`frontend/app/`、`frontend/admin/`）**：
   - 移动端包名、Bundle ID、Android 原生目录与配置全量迁移至 `app.pagefault.yuki`，App 名 `Yuki`，slug `yuki-app`，scheme `yuki`（`android/app/src/main/java/app/pagefault/yuki/`、`build.gradle`、`settings.gradle`、`strings.xml`、`AndroidManifest.xml`）；`src/lib/api/dot.ts` → `yuki.ts`（`yukiApi`），`DotWsClient` → `YukiWsClient`，持久化键与登录/注册/个人页品牌文案更新为 `Yuki` / `Y`（保留视觉小圆点属性名如 `dotColor`/`markDot`/`pulseDot`）。
   - 管理后台包名 `yuki-admin`、页面标题/侧边栏/登录页品牌 `Y` / `Yuki 管理后台`、Cookie 键 `yuki_admin_{access,refresh}`、邀请码默认前缀 `YUKI` 及 `.env.{example,local}`。
4. **文档、OpenAPI、Agent 规范与 Git 远程**：
   - 同步更新 `CONTRIBUTING.md`、`frontend/app/AGENTS.md`、`frontend/admin/AGENTS.md`、`docs/api/{openapi,ws-events}.yaml`、`docs/backend-architecture.md`、`docs/app/design-and-guidelines.md`、`docs/admin/frontend-guidelines.md`、`docs/phase2/design.md`。
   - 更新 `git remote origin` 为 `ssh://git@github.com/AspirinMX/yuki.git`。
5. **全量验证与单次提交**：
   - 运行 Go `build` / `vet` / `test -race`、App `tsc` / `eslint`、Admin `tsc` / `eslint` / `next build`、Shell/JSON/Compose 语法校验与全仓残留扫描，确认零残留后按 `CONTRIBUTING.md` 一次性提交。

#### 本轮改动
1. **服务全面停机**：停止全部本地开发进程（`api`、`worker`、`indexer`、`audit-sink`、Admin Next.js、Expo Metro）并通过 `podman compose -f docker-compose.yaml down` 停机并移除全部 10 个基础设施容器（保留原有命名数据卷未删除）。
2. **后端全量迁移（`backend/`）**：
   - `backend/go.mod` 与 141 个 `.go` 文件（含 `internal/core/arch_test.go`）全量将 `github.com/AspirinMX/dot` 迁移为 `github.com/AspirinMX/yuki`。
   - 57 个后端源码、单测及迁移文件（`migrations/00003_phase2_audit_and_risk.sql`）完成所有运行期标识迁移：默认管理员邮箱 `admin@yuki.local`、初始邀请码 `YUKI-INIT-2026`、邀请码默认前缀 `YUKI`、PG 库/用户/密码 `yuki`/`yukipassword`、Temporal 队列 `yuki-agent-queue`、RustFS 桶 `yuki-media` 与白名单 `yuki-rustfs:9000`、ES 索引 `yuki_{episodic,archive}_v1` 与 `yuki_*_analyzer`、Kafka 主题 `yuki.{memory.index,audit.events,risk.policy}.*` 与消费组 `yuki-*`、ClickHouse 库 `yuki_audit`、Prompt Cache Key `yuki:*`、Xray 动态黑名单标签 `yuki-dynamic-risk-blacklist`（严格保留 Xray 原生 `dotless:` 规则语法）、MCP 客户端名及 `yuki-sandboxd`（`/tmp/yuki-sandboxd`、`__YUKI_INIT_`、`__YUKI_SENTINEL_`、`__yuki_ec`、`YUKI_INTERNAL_`、`.yuki-{import,write}-*`）。
3. **基础设施、Compose、环境变量与沙箱**：
   - 更新 `docker-compose.yaml`、`.env.example` 与本地 `.env`（保留既有密钥）、`infra/postgres/init.sql`、`infra/clickhouse/init.sql`、`infra/elasticsearch/mappings/{episodic,archive}.json`、`infra/debezium/{register-memory-outbox,register-audit-outbox}.json`、`infra/xray/sandbox-egress.json`。
   - 更新 `sandbox/images/base/Dockerfile`、`sandbox/network/tun-setup.sh`（`yukitun`、`/etc/yuki-sandbox`、`/run/yuki-tun`、`yuki-sandboxd`、`yuki-tun-setup`），重命名 `sandbox/selinux/dot_sandbox.{te,fc}` → `yuki_sandbox.{te,fc}` 并更新 `sandbox/selinux/README.md`。
4. **前端全量迁移（`frontend/app/`、`frontend/admin/`）**：
   - 移动端包名与 Bundle ID 统一为 `app.pagefault.yuki`，App 名 `Yuki`、slug `yuki-app`、URL Scheme `yuki`；同步更新原生 Android 工程（`android/app/src/main/java/app/pagefault/yuki/`、`build.gradle`、`settings.gradle`、`strings.xml`、`AndroidManifest.xml`）；`src/lib/api/dot.ts` → `yuki.ts`（`yukiApi`），`DotWsClient` → `YukiWsClient`，本地存储键 `yuki_*`，品牌文案 `Y` / `Yuki`（保留 `dotColor`/`markDot`/`pulseDot` 等 UI 圆点标识）。
   - 管理后台更新为 `yuki-admin`、`Y` / `Yuki 管理后台`、Cookie `yuki_admin_{access,refresh}`、默认邀请码前缀 `YUKI` 与 `.env.{example,local}`。
5. **文档、OpenAPI 契约与 Git 远程**：
   - 更新 `CONTRIBUTING.md`、`frontend/{app,admin}/AGENTS.md`、`docs/api/{openapi,ws-events}.yaml`、`docs/backend-architecture.md`、`docs/app/design-and-guidelines.md`、`docs/admin/frontend-guidelines.md`、`docs/phase2/design.md` 及各阶段 Todo 标题。
   - 更新 `git remote origin` 为 `ssh://git@github.com/AspirinMX/yuki.git`。
6. **验证结果**：
   - `go -C backend build ./... && go -C backend vet ./... && go -C backend test -race -count=1 ./...`：**全部 29 个测试包 PASS**
   - `frontend/app`：`tsc --noEmit` & `eslint src`：**PASS**（0 errors, 0 warnings）
   - `frontend/admin`：`tsc --noEmit`、`eslint src`、`next build`：**PASS**（17/17 路由编译通过）
   - `podman compose -f docker-compose.yaml config --quiet`、`bash -n sandbox/network/tun-setup.sh`、9 个 JSON 配置文件解析：**PASS**
   - 全仓（除历史 todo 日志、lockfile 与 légit `dotless:` / UI `dotColor` 等圆点词外）静态扫描：**0 残留**。

#### 距离架构设计提案的差距
1. **本地目录重命名与远端仓库同步（需用户手动执行）**：GitHub 仓库需在网页端由 `dot` 更名为 `yuki`，本地目录需在退出当前会话后执行 `mv ~/Development/dot ~/Development/yuki`，Android 真机需按 `app.pagefault.yuki` 重编安装开发客户端并可卸载旧版 `app.pagefault.dot`。
2. **多节点 Provider 写后即时失效广播、CubeSandbox 宿主机 SELinux AVC 实时采集及 ClickHouse 生产高可用**：同 Round 2~5，留待后续生产化阶段补齐。

---

### Round 7（微信好友式随机主动聊天 + 自建 NewsNow 容器与共享趣味新闻分享）— 2026-12-03

#### 本轮计划（Plan）
将产品形态进一步贴近「活着的微信好友」：用户无需为每个好友手写定时任务，也不通过 Tavily 查新闻（避免多用户账单爆炸），而是由后端统一调度、按用户随机挑选一位助手主动发起闲聊或基于注册所选兴趣分享自建 NewsNow 新鲜热点：
1. **基础设施与共享 NewsNow 适配器**：
   - `docker-compose.yaml` & `.env.example` & `backend/internal/app/config.go`：新增 `newsnow` 容器（`ghcr.io/ourongxing/newsnow:latest`，端口 `4444`，启用内置缓存），新增 `NEWSNOW_BASE_URL`、`NEWSNOW_CACHE_TTL`、`PROACTIVE_ENABLED`、`PROACTIVE_SCAN_INTERVAL` 配置项（所有容器保持停机，仅校验 Compose 语法）。
   - 新增 `backend/internal/core/proactive/`（零基础设施依赖）：`interests.go`（规范兴趣卡片目录与 NewsNow 源映射、校验归一化）、`types.go`、`ports.go`、`service.go` + `service_test.go`。
   - 新增 `backend/internal/adapter/newsnow/{client,client_test}.go`：调用 `GET /api/s?id={source_id}` 并结合 Redis `ByteCache` 做全局共享缓存（默认 20m，千人共享一份抓取），彻底零 Tavily 账单。
   - 扩展 `backend/internal/adapter/redis/proactive.go`：提供用户级每日主动计数、冷却时间戳与已分享新闻去重集合（14 天 TTL）。
2. **用户兴趣画像与 Account API**：
   - `backend/internal/core/account/{types,service,service_test}.go`：在 `UserSettings` JSONB 新增 `interests`、`onboarding_completed`、`proactive_enabled`（默认开启）；`Register` 支持可选传入 `interests`；`UpdateMe` 改为**合并更新** `UserSettings`（防止仅改兴趣或开关时误覆盖 `timezone`/`locale`）。
   - `backend/internal/delivery/httpapi/{account,routes,routes_test}.go` & `docs/api/openapi.yaml`：新增 `GET /api/v1/interests` 返回官方兴趣卡片目录，同步更新 `openapi.yaml`。
3. **随机主动聊天 & 趣味新闻分享引擎 + Temporal 集群唯一巡检**：
   - `backend/internal/core/agent/{types,loop,reminder,context}.go`：扩展 `DueScheduleEvent.Kind`（兼容旧历史回放，`""`/`"schedule"` / `"proactive_chat"` / `"proactive_news"`）；`loop.go` 在 `ScheduleID == uuid.Nil` 时跳过 `MarkScheduleTriggered`；`reminder.go` 对 `proactive_chat` 仅注入极简随机闲聊信号（**零额外记忆灌水，完全信任 L0 上下文**），对 `proactive_news` 注入去重后的 NewsNow 候选条目并要求绝不调用 Tavily；微调 `context.go` 沟通指令更贴近自然微信好友口吻。
   - `backend/internal/core/agent/tools/{send_message,news}.go`：`send_message` 支持可选 `web_sources` 链接卡片（复用移动端现有 `web_sources` 芯片展示）；新增免费共享源内置工具 `fetch_hot_news`（走 NewsNow 共享缓存，供平时聊热点时替代 Tavily）。
   - `backend/internal/core/proactive/service.go`：用户级定时巡检——免打扰时段（用户时区 `23:00–08:00`）、每日主动上限、距最近聊天冷却、排除连续 2 条主动未回复的助手，**在符合条件的助手里随机挑选 1 位**，按冷却与概率发起 `proactive_news`（匹配用户兴趣 + NewsNow 共享缓存 + 用户级去重）或 `proactive_chat`（随机寒暄，零注入）。
   - `backend/internal/delivery/temporal/`、`backend/internal/adapter/temporal/dispatcher.go` & `backend/internal/app/{bridges,wire_api,wire_worker}.go`、`backend/cmd/worker/main.go`：注册 `ProactiveTickWorkflow` + `RunProactiveTickActivity` 并在 Worker 启动时幂等确保集群唯一 Temporal Schedule `yuki-proactive-tick`（`Overlap: Skip`），同时装配 `newsnow` 客户端与 `fetch_hot_news` 工具。
4. **验证**：执行 `podman compose -f docker-compose.yaml config --quiet`、`go -C backend build ./...`、`go -C backend vet ./...`、`go -C backend test -race -count=1 ./...`（含 `arch_test.go`、`routes_test.go`、`replay_test.go`）。

#### 本轮改动
分 3 次原子提交落地全链路后端与基础设施能力：
1. **Commit 1（`aca7911`）— 自建 NewsNow 容器 + 共享缓存适配器 + 去重状态存储**：
   - `docker-compose.yaml`、`.env.example`、`backend/internal/app/config.go`：新增 `newsnow` 服务容器（`ghcr.io/ourongxing/newsnow:latest`，端口 `4444`，启用内置缓存与 `newsnow-data` 持久化卷）及 `NEWSNOW_*` / `PROACTIVE_*` 配置项。
   - 新增 `backend/internal/core/proactive/{interests,types,ports}.go`（零外部 SDK 依赖）：定义 9 类消费级兴趣卡片目录及其 NewsNow 源池映射、归一化校验与窄端口接口。
   - 新增 `backend/internal/adapter/newsnow/{client,client_test}.go`：调用 `GET /api/s?id=...` 并通过 Redis `ByteCache` 共享源缓存（默认 20m），千人共享同一份热点抓取，彻底零 Tavily 新闻账单。
   - 新增 `backend/internal/adapter/redis/proactive.go`：提供用户级每日主动计数、冷却时间戳与 14 天新闻去重集合。
2. **Commit 2（`d73b2bb`）— 用户兴趣设置合并更新 + `GET /api/v1/interests`**：
   - `backend/internal/core/account/{types,service,service_test}.go`：在 `UserSettings` JSONB 新增 `interests`、`onboarding_completed`、`proactive_enabled`（默认 `true`）；`Register` 支持可选传入 `interests`；`UpdateMe` 改为合并式部分更新（保留原有 `timezone`/`locale` 等字段并对兴趣做目录归一化）。
   - `backend/internal/delivery/httpapi/{account,routes}.go` & `docs/api/openapi.yaml`：新增认证端点 `GET /api/v1/interests` 并同步 OpenAPI 契约。
3. **Commit 3（`a1ab0b6`）— 随机挑一位好友主动闲聊 + NewsNow 兴趣分享循环 + 共享热点工具**：
   - 新增 `backend/internal/core/proactive/{service,service_test}.go`：实现用户级巡检协调器——免打扰时段（用户本地时区 `23:00–08:00`）、每日主动上限（2 次）、全助手近期聊天冷却（3h）、按助手排除连续 2 条主动消息未回复的助手，均以 **0 Token 确定性拦截**；对通过门禁的用户**随机挑选 1 位活跃助手**，按冷却与概率发起 `proactive_news`（读取匹配兴趣的 NewsNow 共享缓存并做 14 天用户去重）或 `proactive_chat`（极简空载荷随机触发，**完全信任 L0 上下文，不额外灌水记忆**）。
   - `backend/internal/core/agent/{types,loop_signals,loop,context,reminder}.go`：扩展 `DueScheduleEvent.Kind`（兼容历史回放）、`ScheduleID == uuid.Nil` 跳过显式定时表回写、区分渲染 `[Spontaneous Friend Check-in]`（零记忆灌水）与 `[Interesting News to Share]`（明确禁止调 `web_search`），并微调 `baseMessagingDirective` 为自然微信好友口吻。
   - `backend/internal/core/agent/tools/{send_message,news}.go`：`send_message` 新增可选 `web_sources` 链接芯片参数；新增免费共享内置工具 `fetch_hot_news`（走自建 NewsNow Redis 共享缓存，供日常聊热点替代 Tavily）。
   - `backend/internal/delivery/temporal/{signals,activities,loop_workflow,replay_test}.go`、`backend/internal/adapter/temporal/dispatcher.go`、`backend/internal/app/{bridges,wire_api,wire_worker}.go`：注册 `ProactiveTickWorkflow` + `RunProactiveTickActivity`，并在 Worker 启动时幂等确保集群唯一 Temporal Schedule `yuki-proactive-tick`（默认每 30m、2m Jitter、`Overlap: Skip`）。
4. **验证结果**：
   - `podman compose -f docker-compose.yaml config --quiet`：**PASS**
   - `go -C backend build ./...` & `go -C backend vet ./...`：**PASS**
   - `go -C backend test -race -count=1 ./...`：**全部 31 个测试包 PASS**（含 `arch_test.go` 四层边界检查、`routes_test.go` OpenAPI 路由全覆盖、`replay_test.go` Temporal 回放与 `ProactiveTickWorkflow` 测试、`core/proactive` 与 `adapter/newsnow` 单测）。

#### 距离架构设计提案的差距
1. **实机联调 `newsnow` 容器与端到端主动触发验证待执行**：按约定所有基础设施容器与后端进程保持停机状态；下次启动 Docker/Podman 栈时需拉取 `ghcr.io/ourongxing/newsnow:latest` 镜像、核实国内/海外网络环境下所映射的 NewsNow 源 ID 可用性，并在真实 Temporal 环境下验证 `yuki-proactive-tick` 触发随机好友聊天、NewsNow 分享芯片及离线 Expo Push 推送闭环。
2. **管理后台热点源与主动策略动态化**：当前兴趣目录→NewsNow 源映射及主动节奏默认参数（免打扰 `23:00–08:00`、每日上限 `2`、冷却与概率）位于 `core/proactive` 默认策略中；后续可按需接入 `system_settings` 供管理后台热调整。
3. **多节点 Provider 写后即时失效广播、CubeSandbox 宿主机 SELinux AVC 实时采集及 ClickHouse 生产高可用**：同 Round 2~6，留待生产化阶段补齐。

---

### Round 8（关键词检索与向量检索分数归一化与归一化混合融合）— 2026-12-04

#### 本轮计划（Plan）
将 L2 情景记忆与 L3 归档知识库的混合检索从纯位次 RRF 升级为**分通道分数归一化（统一映射至 `[0, 1]`）+ 归一化加权混合融合**，消除无界 BM25 分数（`[0, +∞)`）与 Elasticsearch `dense_vector` 余弦分数（`(1 + cos)/2 ∈ [0, 1]`）量纲不一致、纯位次丢弃分差幅度及弱语义噪声在无匹配时被误放大的问题：
1. **`backend/internal/core/memory/search/`（零外部 SDK 依赖）**：
   - 新增 `normalize.go`：
     - `NormalizeKeywordHits(hits []RankedHit) []RankedHit`：对 BM25 关键词检索分数做非法值清洗（`NaN`/`±Inf`/`<=0` 归零）、按 `ID` 取最高分去重，采用**零锚定最大值归一化** `score / maxScore ∈ [0, 1]`（保留 BM25 自然零点与真实分差比例，避免双命中强匹配被 Min-Max 压零，兼容单命中与平局，且对用户分片文档量无关）。
     - `NormalizeVectorHits(hits []RankedHit) []RankedHit`：对向量检索分数做非法值清洗与按 `ID` 取最高分去重；针对 Elasticsearch `similarity: cosine` 输出的 `(1 + cos)/2 ∈ [0, 1]`，采用**余弦零点锚定 + 噪声底保护归一化** `max(0, s - 0.5) / max(maxScore - 0.5, 0.15) ∈ [0, 1]`（正交/负相关 `<=0.5` 归零，有效语义最高命中对齐 `1.0`，同时防止全噪声低余弦候选被放大至 `1.0` 压过精确关键词命中；若输入为 `> 1.0` 的非余弦得分则平滑降级为零锚定最大值归一化）。
     - `FuseNormalized(bm25Hits, vecHits []RankedHit, bm25Weight, vecWeight float64) []FusedResult`：对双路先分别归一化，再按权重线性融合为 `[0, 1]` 综合分 `Score`；单路为空时自动按有效路权重重归一，保持单路检索得分同样落在 `[0, 1]`，并输出归一化后的 `BM25Score`、`VectorScore` 与严格确定性排序。
   - 更新 `types.go`：补充 `DefaultBM25Weight`、`DefaultVectorWeight`、`DefaultVectorFloor`、`DefaultVectorMinSpan` 及 `FusedResult.Score`（同时保留 `FuseRRF` 与 `RRFScore` 向后兼容）。
2. **接入 L2 与 L3 混合检索**：
   - `backend/internal/core/memory/episodic/service.go`：将 `Search` 切换为 `search.FuseNormalized(bm25Hits, vecHits, search.DefaultBM25Weight, search.DefaultVectorWeight)`，输出全部位于 `[0, 1]` 的 `Score`、`BM25Score`、`VectorScore`。
   - `backend/internal/core/memory/archive/service.go`：同步将 `Search` 切换为 `search.FuseNormalized(...)`，统一 L2/L3 检索分数量纲。
3. **测试与验证**：
   - 扩充 `backend/internal/core/memory/search/search_test.go`、`backend/internal/core/memory/episodic/service_test.go`、`backend/internal/core/memory/archive/service_test.go`，覆盖正常多命中、双强命中防压零、单命中、平局、全零/负数/`NaN`/`Inf`、重复 ID、低余弦噪声防护、单路降级与双路融合排序。
   - 执行 `go -C backend build ./...`、`go -C backend vet ./...`、`go -C backend test -race -count=1 ./...`（含 `arch_test.go`），确保全部测试包通过。

#### 本轮改动
1. **分通道分数归一化与归一化混合融合（`backend/internal/core/memory/search/`）**：
   - 新增 `backend/internal/core/memory/search/normalize.go`：
     - `NormalizeKeywordHits`：对无界 BM25 分数做非法值清洗（`NaN`/`±Inf`/`<= 0` → `0`）与按 `ID` 取最高分去重，采用零锚定最大值归一化 `s / maxScore ∈ [0, 1]`，保留 BM25 自然零点与真实相对分差，避免小候选集强次优项被纯 Min-Max 压零。
     - `NormalizeVectorHits`：对 ES `dense_vector` 余弦分数（`_score = (1 + cos)/2 ∈ [0, 1]`）采用余弦零点锚定 + 噪声底保护归一化 `max(0, s - 0.5) / max(maxScore - 0.5, 0.15) ∈ [0, 1]`（正交/负相关归零、有效检索顶部对齐 `1.0`、纯低余弦噪声保持压制；对 `> 1.0` 的非余弦相似度自动降级为零锚定最大值归一化）。
     - `FuseNormalized`：先分别归一化关键词与向量两路得分，再按权重线性融合为 `[0, 1]` 综合分 `Score`；单路无命中时自动按有效通道重归一，使纯 BM25 或纯向量降级结果同样完整映射到 `[0, 1]`，并保证严格确定性排序。
   - 更新 `backend/internal/core/memory/search/types.go` & `rrf.go`：新增 `DefaultBM25Weight`（`0.5`）、`DefaultVectorWeight`（`0.5`）、`DefaultVectorFloor`（`0.5`）、`DefaultVectorMinSpan`（`0.15`）及 `FusedResult.Score`，同时保留 `FuseRRF`（并为其补齐归一化 `Score`）保持完全向后兼容。
2. **接入 L2 与 L3 混合检索**：
   - `backend/internal/core/memory/episodic/service.go` & `backend/internal/core/memory/archive/service.go`：`Search` 均由 `FuseRRF` 切换为 `search.FuseNormalized(bm25Hits, vecHits, search.DefaultBM25Weight, search.DefaultVectorWeight)`，对外返回的 `Score`、`BM25Score`、`VectorScore` 全部统一归一化至 `[0, 1]`。
3. **测试与验证结果**：
   - 扩充 `backend/internal/core/memory/search/search_test.go`（`TestNormalizeKeywordHits`、`TestNormalizeVectorHits`、`TestFuseNormalized`）、`backend/internal/core/memory/episodic/service_test.go` 与 `backend/internal/core/memory/archive/service_test.go`。
   - `go -C backend build ./...`：**PASS**
   - `go -C backend vet ./...`：**PASS**
   - `go -C backend test -race -count=1 ./...`：**全部 31 个测试包 PASS**（含 `arch_test.go` 四层依赖检查）。

#### 距离架构设计提案的差距
1. **混合检索权重与向量噪声底动态配置**：当前 `DefaultBM25Weight = 0.5`、`DefaultVectorWeight = 0.5`、`DefaultVectorMinSpan = 0.15` 为代码默认常量；若后续需按助手/业务线动态微调关键词与语义权重，可接入 `system_settings` 热更新。
2. **实机联调 `newsnow` 容器、管理后台主动策略动态化、多节点 Provider 失效广播、CubeSandbox SELinux AVC 采集与 ClickHouse 生产高可用**：同 Round 2~7，留待后续生产化阶段补齐。

---

### Round 9（CubeSandbox 浏览器工具与截图消息）— 2026-12-04

#### 本轮计划（Plan）

1. 按用户修订，`sandbox/browser/` 只保留单次执行 JavaScript 的 Playwright runner 和冒烟用例，使用 pnpm 和锁文件。镜像预装 Chromium 和字体。
2. `backend/internal/sandboxd/` 和 `backend/cmd/sandboxd/main.go` 通过认证路由在微虚拟机内以工作区 UID 执行脚本，限制输出、截图和运行时间。修复镜像转换丢失 ACL 后的工作区读写权限，保留 TUN 门禁和工作区文件导出边界。
3. `backend/internal/core/sandbox/`、`backend/internal/adapter/cubesandbox/`、`backend/internal/core/agent/{ports.go,tools/}`、`backend/internal/app/wire_{api,worker}.go` 仅注册一个 `playwright` 工具，复用现有浏览器执行审核、截图资产导出与图片消息。
4. 更新 `docs/phase2/design.md` 和相关测试，运行 Go 构建、竞态测试、Playwright 脚本与容器冒烟。

#### 本轮改动

- `sandbox/browser/{package.json,pnpm-lock.yaml,worker.mjs,worker.test.mjs}` 使用锁定的 pnpm 和 Playwright。单次脚本以新的 Chromium 上下文执行，可使用原生 API，输出文本并导出最多三张 PNG。`sandbox/images/base/Dockerfile` 安装浏览器与字体，使用共享 GID 1000 支持工作区访问，更新 Xray 以加载现有 TUN 配置。
- `backend/internal/sandboxd/{browser,server,shell,files}.go`、`backend/cmd/sandboxd/main.go` 接入认证端点、执行期限、输出限制和截图导出。进程以 UID 1000 运行，身份切换失败时直接报错。导出仅接受工作区内的普通文件。`sandbox/network/tun-setup.sh`、`sandbox/selinux/yuki_sandbox.{te,fc}` 加入网络策略就绪标记、工作区环回控制端口保护和 IPv6 直连限制。
- `backend/internal/core/sandbox/{browser,service}.go`、`backend/internal/adapter/cubesandbox/client.go`、`backend/internal/core/agent/{ports.go,tools/browser.go,tools/send_message.go}` 与 `backend/internal/app/wire_{api,worker}.go` 只注册一个经 Review Agent 审核的 `playwright` 工具。脚本截图复用 RustFS 导出，`send_message` 校验资产所有权和上传状态，使用现有 `image` 消息部件发送图片。
- `docs/phase2/design.md` 记录脚本契约和模板发布。新增 Go 回归覆盖 CubeProxy 转发、认证、网络门禁、截图资产导出及图片消息。Go build、vet、34 个测试包的 race 测试与本机真实 Chromium 脚本测试均通过。

#### 距离架构设计提案的差距

- 按用户要求，验证止于代码层面。pnpm 版镜像容器实测、真实 CubeSandbox PVM 模板发布、Guest SELinux 与 App 真机链路留待部署。
- 每次调用使用新的浏览器上下文。需要跨调用复用的浏览器状态应由脚本显式写入工作区。

---

### Round 10（CubeSandbox 沙箱镜像启动链与出网联调）— 2026-12-04

#### 本轮计划（Plan）

在 QEMU 虚拟机（`~/.local/share/yuki-vm`）中真实构建并发布 CubeSandbox 沙箱模板，同时补齐镜像内缺失的启动链路：

1. 镜像内置 CubeSandbox `envd`，新增 root 启动入口：启动 envd → 从 envd `POST /init` 下发的创建时环境变量中取回 `SANDBOX_AUTH_TOKEN` → 执行 `yuki-tun-setup` → 以 UID 998 启动 guest Xray → 降权至 UID 999/GID 1000 运行 `yuki-sandboxd`。
2. 修复 microVM 内核缺失 `xt_owner`/`xt_multiport`/`REJECT` 导致的 TUN 规则失败，并为宿主机代理增加带源地址的精确路由。
3. 为 guest Xray 增加 `fakedns` + `dns-out`，解决 SOCKS 链路下 UDP DNS 不可用的问题。
4. 构建本地镜像并推送至 VM 可访问的 OCI registry，创建模板并用真实沙箱冒烟验证 envd、鉴权、TUN、DNS 与 HTTPS 出网。

#### 本轮改动

1. **镜像启动链**：
   - `sandbox/images/base/Dockerfile`：新增固定 digest 的 `cubesandbox-base` 阶段并 `COPY --from` 内置 `envd`；新增 `SANDBOX_HOST_XRAY_IP`/`SANDBOX_HOST_XRAY_PORT` 构建参数（默认仍为 `169.254.1.1:10808`，本地构建可覆盖）；安装 `tini`、创建 `envd`（UID 997）账号、预建 `/var/log/{envd,xray}.log`，入口改为 root 启动的 `tini -- yuki-entrypoint`。
   - 新增 `sandbox/images/base/entrypoint.sh`：root 启动阶段拉起 envd（UID 997）、轮询 `GET :49983/envs` 取回 `SANDBOX_AUTH_TOKEN`（创建时 `envVars` 不会进入容器进程环境）、执行 `yuki-tun-setup`、以 UID 998 启动 Xray、最后 `setpriv` 将 `yuki-sandboxd` 降权至 UID 999/GID 1000，并为子 shell 保留 `setuid/setgid/kill` 环境能力。
2. **网络与 DNS**：
   - `sandbox/network/tun-setup.sh`：microVM 内核无 `xt_multiport`/`xt_owner`/`REJECT`，改为普通 `--dport` + `DROP`；放开 `/dev/net/tun` 给 UID 998；为宿主机代理增加 `ip route ... src <eth0>` 的 table 100 精确路由，避免策略路由先选 tun0 源地址 `198.18.0.1`；移除无 `xt_owner` 时的 host-gateway mark 规则。
   - `sandbox/network/guest-xray-tun.json`：上游端口改为 `__HOST_XRAY_PORT__` 模板变量；新增 `fakedns`（`198.19.0.0/16`）、`dns` 与 `dns-out` 出站，端口 53 流量交给 Xray 本地应答，TCP/SNI 以域名形式交给 SOCKS 上游远端解析。
3. **实机验证**：
   - `podman build --build-arg SANDBOX_HOST_XRAY_IP=10.0.2.2 --build-arg SANDBOX_HOST_XRAY_PORT=7897 ...` 构建 1.7 GB 镜像并推送至本地 registry。
   - `cubemastercli tpl create-from-image --allow-out-cidr 10.0.2.2/32 ...` 创建模板 `yuki-sandbox-base-v1`（`tpl-0a15e261cb1f4f44aa9779ee`），状态 `READY`。
   - 沙箱冒烟：envd `/health` 204、sandboxd `/healthz` 200、无 token 401、带 token 开 shell 201、工作区进程 UID 1000、`tun0` UP、`/run/yuki-tun/ready` 存在。
   - 出网：沙箱到 `10.0.2.2:7897` TCP 放通，DNS 返回 fakedns 地址，`https://www.baidu.com` 校验通过并返回 200；`https://example.com` 被上游 Fortinet 代理 MITM 并返回 403。

#### 距离架构设计提案的差距

1. **宿主机 Xray 尚未部署**：当前本地模板直接指向宿主 7897 SOCKS 代理（构建参数），`infra/xray/sandbox-egress.json` 的黑名单链路仍未实机接入；模板通过 `--allow-out-cidr 10.0.2.2/32` 放行该出口。
2. **空闲沙箱定时暂停未挂载**：CubeSandbox 会在 provider 超时（约 15~20 分钟）销毁沙箱，而 `cmd/worker` 尚未调度 `PauseIdleSandboxes`，`assistant_sandboxes` 会残留 `running` 记录并导致 CubeProxy 404；本轮已手工清理一条失效记录，后续需接入定时调度或在 404 时自动重建。
3. **SELinux 与 CubeSandbox AVC 采集仍未实机验证**：guest 内核本次未启用 SELinux Enforcing。
4. **镜像构建参数为本地环境值**：`10.0.2.2:7897`、模板 `allow-out` CIDR 与 VM 侧 TemplateCenter `NO_PROXY` drop-in 均属于本地部署配置，未写入通用默认值。

---

### Round 11（定时任务固定间隔调度）— 2026-12-04

#### 本轮计划（Plan）

在现有 `cron` / `once` 定时任务之外新增 `schedule_type=interval`，让用户可以把任务设置为“每 N 分钟连续执行”（最小 10 分钟），而不是只能按天/周/月或单次执行：

1. **数据库迁移** `backend/migrations/00005_schedule_interval.sql`：扩展 `assistant_schedules.schedule_type` CHECK 以允许 `interval`，新增 `interval_minutes INTEGER`（`>= 10`）。
2. **核心层** `backend/internal/core/chat/{types,service,service_test}.go`：新增 `ScheduleTypeInterval`、`AssistantSchedule.IntervalMinutes`、创建/更新校验（interval 必填且 ≥10 分钟，cron/once 不接受该字段），interval 忽略 `cron_expr`/`run_at`。
3. **持久层** `backend/internal/adapter/postgres/chat_repo.go`：INSERT/SELECT/UPDATE/scan 增加 `interval_minutes`。
4. **Temporal** `backend/internal/adapter/temporal/dispatcher.go`：interval 使用 `client.ScheduleIntervalSpec{Every: N * time.Minute}`，复用现有 `ScheduleTriggerWorkflow` 动作。
5. **Agent 工具** `backend/internal/core/agent/tools/schedule.go`：`schedule_create` 枚举增加 `interval`，新增 `interval_minutes` 参数说明（最小 10 分钟）。
6. **接口契约** `docs/api/openapi.yaml`：更新定时任务创建/更新说明与字段；App `frontend/app` 增加「间隔」频率、分钟数输入、回填与人类可读摘要，日历/列表兼容 interval。
7. **文档**：同步 `README.md` / `README_zh-CN.md` 的定时任务能力描述。
8. **验证**：`go -C backend build ./...`、`go -C backend test ./internal/core/chat ./internal/adapter/temporal ./internal/core/agent/tools`、迁移实库执行、`npx tsc --noEmit` 与 `npx expo lint`。

#### 本轮改动

1. **数据库**：新增 `backend/migrations/00005_schedule_interval.sql`，将 `assistant_schedules.schedule_type` CHECK 扩展为 `cron | once | interval`，新增 `interval_minutes INTEGER` 与 `>= 10` 约束；已在本地 PostgreSQL 实库执行（goose version 5）。
2. **核心层**：`backend/internal/core/chat/{types,service}.go` 新增 `ScheduleTypeInterval`、`AssistantSchedule.IntervalMinutes`、`CreateScheduleInput/UpdateScheduleInput.IntervalMinutes`；创建时 interval 必须 10~43200 分钟，忽略 `cron_expr`/`run_at`；更新时仅 interval 可改间隔，cron/once 传 `interval_minutes` 会被拒绝。
3. **持久层**：`backend/internal/adapter/postgres/chat_repo.go` 的 INSERT/SELECT/UPDATE/RETURNING 与 `scanSchedule` 全部同步 `interval_minutes`。
4. **Temporal**：`backend/internal/adapter/temporal/dispatcher.go` 对 interval 使用 `client.ScheduleIntervalSpec{Every: N*time.Minute}`，复用 `ScheduleTriggerWorkflow`，无限次执行。
5. **Agent 工具**：`backend/internal/core/agent/tools/schedule.go` 的 `schedule_create` 枚举增加 `interval` 与 `interval_minutes`（10~43200），模型可直接创建“每 N 分钟”任务。
6. **接口契约**：`docs/api/openapi.yaml` 定时任务创建说明同步为 cron / fixed-interval / one-shot。
7. **App**：`frontend/app/src/lib/types/api.ts`、`lib/api/yuki.ts`、`lib/formatters/chat.ts`、`app/schedule/editor.tsx` 增加「间隔」频率、执行间隔分钟输入、回填与摘要（`每 N 分钟/小时`）；日历视图将 interval 任务视为每天可触发。
8. **文档**：`README.md` / `README_zh-CN.md` 与 `docs/backend-architecture.md` 同步固定间隔能力。
9. **验证结果**：
   - `go -C backend build ./...`：**PASS**
   - `go -C backend test ./internal/core/chat`：**PASS**（新增 interval 创建/更新校验用例）
   - 实库端到端：登录 → 创建 interval=10 → Temporal schedule `Spec [{"every":"10m 0s"}]` → DELETE 204 → DB 记录归零
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**
   - `CI=1 pnpm --dir frontend/app exec expo lint`：**PASS**

#### 距离架构设计提案的差距

1. **App 需重新构建 APK 才能看到「间隔」入口**：后端 API、Agent 工具与 Temporal 已生效，移动端界面改动尚未打包发布。
2. **调度类型创建后不可切换**：`UpdateSchedule` 沿用原设计不允许修改 `schedule_type`，interval 与 cron/once 之间需删除重建。
3. **间隔上限为 30 天**：`interval_minutes <= 43200`，按用户“最小 10 分钟”的要求实现上限保护，后续如需更长周期可调整或改用 cron。
4. **interval 为绝对间隔**：不绑定用户时区，按 Temporal interval 从上一次调度时间起算；日历页当前把 interval 任务显示在每个日期上，后续可按需改为单独分组。

---

### Round 12（后端 CI 与 GHCR 镜像发布 + App 构建产物版本化）— 2026-12-04

#### 本轮计划（Plan）

1. **新增后端 CI** `.github/workflows/backend.yml`：`backend/**` 变更触发 `go vet` 与 `go test`；`main` 分支与 `v*` 标签在测试通过后构建并推送镜像到 GHCR，PR 只构建不推送。
2. **新增后端镜像** `backend/Dockerfile`：通过 `--build-arg SERVICE=api|worker|migrate|indexer|audit-sink` 每个镜像只包含一个命令二进制，运行用户为 UID/GID 65532。
3. **App 构建产物版本化** `.github/workflows/android-apk.yml`：APK 文件名与 artifact 名称加入 `v<expo.version>[+versionCode]`。

#### 本轮改动

1. **后端 CI**：新增 `.github/workflows/backend.yml`，`test` 任务执行 `go vet ./...` 与 `go test -count=1 ./...`；`image` 任务按 `api / worker / migrate / indexer / audit-sink` 矩阵分别构建并推送 `ghcr.io/<owner>/yuki-<service>`，标签包含分支、短 SHA、语义化版本与默认分支 `latest`，GHA 缓存按 service 分 scope。
2. **后端镜像**：新增 `backend/Dockerfile`，多阶段构建 `CGO_ENABLED=0` 静态二进制，运行层为 `debian:bookworm-slim` + `ca-certificates` + `tzdata`，非 root 用户 UID/GID 65532，入口仅运行该镜像对应的单一命令。
3. **App 产物命名**：`.github/workflows/android-apk.yml` 的 `prepare` 任务读取 `app.json` 的 `expo.version` 与 `android.versionCode`，APK 与 artifact 名改为 `yuki-android-v<version>[+<versionCode>]-<build_type>-<abi>-<ref>.apk`。
4. **验证结果**：
   - `go build ./...`：**PASS**
   - `go test ./...`：**PASS**（全部 package）
   - 两个 workflow YAML：`yaml.safe_load` 解析 **PASS**
   - `podman build --build-arg SERVICE=api`：**PASS**；镜像内以 UID 65532 启动，二进制正常加载配置并在无 PostgreSQL 时按预期报错退出
   - `node -p require('./app.json').expo.version`：输出 `1.0.0`

#### 距离架构设计提案的差距

1. **仅构建 `linux/amd64`**：如需 ARM 部署需在 workflow 中增加 `platforms` 或 `TARGETARCH`。
2. **GHCR 包默认私有**：推送后需在 GitHub 包设置中确认可见性；私有包供部署使用时需配置拉取凭据。
3. **compose 尚未接入后端镜像**：`docker-compose.yaml` 仍只包含基础设施，本地 API/Worker 仍按宿主机进程部署；迁移仍需手工执行 `yuki-migrate up`。
4. **无镜像签名与 SBOM**：未接入 cosign / provenance 校验，后续可按需补充。

---

### Round 13（README 精简、Compose 全栈编排与部署说明重写）— 2026-12-04

#### 本轮计划（Plan）

1. 删除 `README.md` / `README_zh-CN.md` 的「项目亮点 / Highlights」与「仓库结构 / Repository Layout」，仅保留实机截图展示。
2. 把完整应用纳入 `docker-compose.yaml`：后端 5 个服务（migrate / api / worker / indexer / audit-sink）与管理后台全部归入 `app` profile，沙箱出网单独 `sandbox` profile；重写部署指南为可直接执行的命令。
3. 在沙箱部署章节引用腾讯云 CubeSandbox PVM 官方配置文档 URL，并为 `xray-egress` 增加云服务商 ToS 合规警告。

#### 本轮改动

1. **README 精简**：两个 README 删除项目亮点与仓库结构章节，保留截图、简介、部署、文档与许可证；简介重写为强调助手的主动性，并明确与以会话为单位的聊天产品的差异；截图说明去掉夸张文案与截图之外的虚构细节；顶部补充 Go / PostgreSQL / Temporal / Redis / Kafka / Elasticsearch / React / CubeSandbox / Playwright / SELinux 的 for-the-badge 技术栈徽章，以及 Backend CI / Admin Console CI / Android APK 的 workflow 状态徽章。
2. **Compose 全栈编排**：`docker-compose.yaml` 新增 `yuki-migrate` / `yuki-api` / `yuki-worker` / `yuki-indexer` / `yuki-audit-sink` / `yuki-admin`，全部归入 `app` profile；后端镜像通过 `YUKI_IMAGE_PREFIX` / `YUKI_IMAGE_TAG` 指向 GHCR，统一 host 网络与 `env_file: .env`；`yuki-migrate` 为一次性任务，其余服务通过 `service_completed_successfully` 等迁移完成后启动。
3. **管理后台容器与 CI**：`frontend/admin/next.config.ts` 开启 `output: "standalone"`；新增 `frontend/admin/Dockerfile`（Node 22 + pnpm 12.25.1 三阶段构建）与 `.dockerignore`；新增 `.github/workflows/admin-image.yml`，PR 执行 `tsc --noEmit` 与 `eslint src`，main / `v*` 标签构建并推送 `ghcr.io/<owner>/yuki-admin`；Compose 的 `yuki-admin` 直接拉取该镜像并监听 `:3000`。
4. **沙箱隔离**：`xray-egress` 增加 `sandbox` profile，默认 `docker compose up -d` 只启动基础设施；云端工作区使用 `--profile app --profile sandbox` 显式开启。
5. **`.env.example`**：新增 `YUKI_IMAGE_PREFIX` / `YUKI_IMAGE_TAG` 与 `BACKEND_API_URL`。
6. **部署说明**：核心版主路径改为 `docker compose --profile app up -d`（基础设施 + 后端 + 管理后台 + 迁移）；同时给出本地构建后端镜像与 `go run` 两套替代方案；沙箱章节引用 PVM 文档（<https://cubesandbox.com/zh/guide/pvm-deploy.html> 与英文版）、模板构建/注册命令，并在 `xray-egress` 启动前加入 ToS 合规 WARNING。
7. **验证结果**：`docker compose config --quiet` 通过；`--profile app` 展开 `yuki-migrate/api/worker/indexer/audit-sink/admin`；`pnpm --dir frontend/admin build` 通过并生成 `.next/standalone/server.js`；`pnpm exec tsc --noEmit` 与 `pnpm exec eslint src` 通过；`admin-image.yml` / `backend.yml` YAML 解析通过；两个 README 无「项目亮点 / 仓库结构 / Highlights / Repository Layout」与 `podman` 残留，代码围栏成对闭合；PVM 链接经 Tavily 抓取确认可访问。

#### 距离架构设计提案的差距

1. **应用容器使用 host 网络**：依赖 Linux 宿主机与 `.env` 中的 `localhost` 服务地址；Docker Desktop（macOS / Windows）不支持该模式，跨机部署需改 `.env` 中的连接地址。
2. **GHCR 后端镜像需先由 main 分支 workflow 发布**：本地构建时必须按 `YUKI_IMAGE_PREFIX/yuki-<service>:<tag>` 打标签，否则 Compose 会尝试拉取远端镜像。
3. **GHCR 管理后台镜像同样依赖 main workflow**：fork 需等待自己的 `admin-image.yml` 发布，或修改 `YUKI_IMAGE_PREFIX` 指向自己的仓库。
4. **本机无 Docker daemon**：未实机执行镜像构建，仅通过 `pnpm build` / `tsc` / `eslint` 验证管理后台产物。
5. **未补充 iOS 构建说明**：README 目前仍以 Android APK 为主，iOS IPA / 签名流程未文档化。
6. **模板构建未纳入 CI**：沙箱模板仍需本地 `docker build`，按约定 Xray egress 不进入公开 GHCR。
7. **截图未更新**：沿用既有四张实机截图。

---

### Round 14（云主机 PVM + CubeSandbox 部署落地与避坑记录）— 2026-12-05

#### 本轮计划（Plan）

1. 在 Ubuntu 26.04 云主机上部署完整栈：Docker Compose 基础设施、后端、管理后台，以及 PVM 模式 CubeSandbox。
2. 记录部署过程中实际踩到的内核、网络、端口、Redis、沙箱出网等问题，形成独立文档。
3. 在两个 README 的自部署章节用 INFO 提示引用该文档。

#### 本轮改动

1. **云主机部署**：安装 PVM 宿主内核并设为默认启动项，加载 `kvm_pvm`；修复 netplan 默认路由与 systemd-resolved；部署 Compose 全栈与 CubeSandbox v0.8.0。
2. **端口与配置**：Yuki Redis 挪到 16379、RustFS console 挪到 19001、Debezium 挪到 18084；CubeSandbox API/Proxy/LCM 等端口错开；修正 CubeMaster/TemplateCenter 的 Redis 地址。
3. **沙箱模板**：构建并推送 Yuki 沙箱镜像，创建模板 `tpl-2132ecab30ec429fab5a5f84`（节点公网 IP 作为出网网关、`--allow-out-cidr` 放行、`--env` 覆盖 `SANDBOX_HOST_XRAY_IP`）。
4. **文档**：新增 `docs/deployment-pitfalls.md`，按「现象 → 原因 → 处理」记录 PVM 网络、端口冲突、CubeMaster 指标、沙箱出网、ClickHouse 健康检查、xray-egress 构建等问题；两个 README 增加 `[!NOTE]` 引用，文档列表补充链接。
5. **验证结果**：沙箱创建成功，envd `/health` 204、sandboxd `/healthz` 200，沙箱内 `curl https://example.com` 返回 200；`yuki-api` `/healthz` 200；无残留测试沙箱。

#### 距离架构设计提案的差距

1. **沙箱出网未走标准网关**：当前使用节点公网 IP + ufw 放行，`169.254.68.5` 的宿主可达性尚未解决。
2. **xray-egress 镜像构建仍未修复**：目前用手工容器 + 挂载配置运行，不归 Compose 管理。
3. **CubeSandbox WebUI 被禁用**：其 `/health` 探针会挂起，暂未排查。
4. **OpenResty 未配置**：三个域名的监听规则仍由部署方维护。

---

### Round 15（沙箱空闲暂停、失效恢复与 AVC 采集）— 2026-12-05

#### 本轮计划

1. 在 `backend/internal/core/sandbox/{ports,service,types,browser}.go`、`backend/internal/adapter/{cubesandbox/client,postgres/sandbox_repo}.go` 和沙箱生命周期迁移中接通按助手串行的创建、恢复、暂停与重置，确认失效实例后自动恢复可用快照或冷启动。为正在执行的调用预留时间，避免巡检暂停活跃沙箱。同步手动暂停冲突响应的 OpenAPI 契约。
2. 在 `backend/internal/delivery/temporal`、`backend/internal/adapter/temporal/dispatcher.go` 和 `backend/internal/app/wire_worker.go` 注册集群级沙箱巡检，复用现有 Temporal Schedule 和沙箱服务。
3. 通过 `backend/internal/adapter/cubesandbox/client.go` 调用沙箱的鉴权 AVC 接口，在 `backend/internal/core/{sandbox,audit}` 复用解析、审计和风险处置，使用稳定 ID 去重。通过 `backend/{cmd/sandboxd,internal/sandboxd}` 支持部署指定的只读审计日志。
4. 在 `backend/internal/core/sandbox`、`backend/internal/adapter/cubesandbox` 和 `backend/internal/delivery/temporal` 增加失效实例、暂停/恢复、并发与 AVC 回归，运行后端构建、vet 与竞态测试。记录真实 CubeSandbox 和 SELinux Enforcing 的验证结果与可用环境限制，按原子改动提交。

#### 本轮改动

- `core/sandbox/{service,ports,types,browser}.go`、`adapter/postgres/sandbox_repo.go` 和迁移 `00006_sandbox_guest_uses.sql` 使用按助手加锁的事务更新生命周期，记录 Guest 调用租约与最近活动，在暂停前重新检查。控制面确认实例已消失时，优先尝试已有快照，再按需冷启动。手动暂停正在被调用的沙箱返回 409，已同步 `docs/api/openapi.yaml`。
- `adapter/cubesandbox/client.go` 查询实际实例状态并区分已不存在与临时错误。创建时使用超时暂停。首次接触旧实例时关闭其超时销毁，避免手动快照被后续回收。Worker 装配、Temporal Dispatcher、Workflow 与 Activity 注册每 30 秒运行、跳过重叠的巡检。
- `core/sandbox/avc.go` 批量轮询 Guest 鉴权接口。`core/audit/{ports,selinux,service}.go` 和 `adapter/postgres/audit_repo.go` 对重复日志使用稳定的 Outbox ID。Enforcing 拒绝可触发对原实例的重置，permissive 记录只写审计。Guest 服务及 CLI 支持指定只读审计日志，每次读取最多 1 MiB 尾部的 50 条拒绝记录。已同步 `docs/phase2/design.md` 与 `sandbox/selinux/README.md`。
- 回归覆盖无实例重建、旧实例超时接管、并发冷启动、活跃调用与暂停冲突、Temporal 巡检、AVC 鉴权与去重。通过后端构建、vet 与全仓竞态测试、OpenAPI YAML 校验、PostgreSQL 17 迁移升级/回滚/重升。使用临时 CubeSandbox v0.8.0 PVM 环境验证了真实暂停、文件随快照恢复、实例消失后重建、旧超时配置更新和 Guest AVC 接口连接。

#### 距离架构设计提案的差距

- 测试用 CubeSandbox Guest 没有启用 SELinux，真实内核 AVC、审计日志权限及 Enforcing 下的重置链路仍需在相应 Guest 模板验收。Guest 接口逐批读取最近日志，尚未覆盖基于持久日志位点的无损回传和宿主机审计回传。
- 已被 CubeSandbox 回收且没有可恢复快照的沙箱只能冷启动，原工作区与 PTY 会话无法恢复。跨 PostgreSQL 与 CubeSandbox 的远程调用仍有进程中途退出时遗留实例的可能，新实例会在 CubeSandbox 的超时暂停策略下释放运行资源。
- Round 14 的网关、Xray 镜像、CubeSandbox WebUI 和 OpenResty 部署缺口继续见该轮记录。

---

### Round 16（2 GiB 附件分片直传、视觉副本与沙箱原件）— 2026-12-05

#### 本轮计划

1. 修改 `backend/internal/core/media`、`adapter/{rustfs,postgres}`、`delivery/httpapi` 和 OpenAPI，将附件入口切换为所有文件统一的 RustFS 预签名分片上传。加入上传会话迁移、服务端分片验收、失败重试、取消与过期清理。
2. 修改 App 的 `src/lib/api/{client,yuki}` 和 `components/chat/glass-composer.tsx`，上传选择器提供的文件字节。原生端通过 FileHandle 有界读取，Web 通过 Blob 分片。入口按 2 GiB 校验。
3. 在 Media 服务和图像适配器中为模型生成独立的压缩视觉副本，宽高分别限制在 4000 像素。Agent 上下文及历史工具同时向助手提供附件引用，非图像直接走引用。更新后端镜像及 API/Worker 装配。
4. 修改 `core/sandbox`、`adapter/cubesandbox`、Guest 文件导入和 Temporal Activity 心跳，流式导入大小最多 2 GiB 的原始对象。实测对象存储分片、图片尺寸以及沙箱原件字节校验，完成构建、竞态、App 类型检查和 lint 后提交。

#### 本轮改动

- `core/media/{types,ports,service,uploads}.go`、RustFS 分片适配、`adapter/postgres/media_repo.go` 和迁移 `00007_media_multipart_uploads.sql` 实现全量预签名直传。分片签名绑定具体长度，完成接口比对 RustFS 清单并校验成品大小。数据库行锁串行处理完成和取消。对象先完成时，可通过重试恢复数据库状态。Temporal Worker 每 15 分钟清理已过期的 24 小时会话。
- `delivery/httpapi/{media,routes}.go`、`docs/api/openapi.yaml` 和 `core/chat` 接通初始化、签名、完成、取消和聊天资产校验。客户端只能发送已完成且归当前用户的附件。移除旧的表单上传入口。`docker-compose.yaml` 与 `.env.example` 提供 RustFS 浏览器来源配置。
- `core/media/vision.go`、`adapter/visionimage/processor.go`、API/Worker 装配和 Dockerfile 接通 libvips。图片按需生成最长边 4000 像素的 JPEG，独立保存在 RustFS 并短时缓存。Agent 新消息、上下文回放、Compact 和 `timeline_read` 携带附件引用。`media_inspect` 和 L3 视觉归档只向模型发送图片。图片处理失败时，助手仍能使用附件引用导入。
- `core/sandbox`、CubeSandbox 客户端、Guest 导入协议及文件服务支持流式导入最多 2 GiB 的原件，校验长度和可用的原有 SHA-256。导入等待期间，Temporal Activity 持续上报心跳。
- 后端全仓竞态测试、vet、构建及 App 类型检查和 ESLint 通过。OpenAPI 与 Compose YAML 通过解析。PostgreSQL 17 的迁移升级、回滚与重升通过。用真实 RustFS 和 Debian libvips 验证签名拒绝错误长度、不同用户隔离、过期和取消、横竖图尺寸和 PNG 原件一致性。实传 128 个 16 MiB 分片，Guest 导入后 SHA-256 与上传字节一致。RustFS 的 Web PUT 预检返回允许的测试来源。

#### 距离架构设计提案的差距

- 新直传资产以唯一 ID 入库，暂不计算全文件 SHA-256 或按内容去重。导入时验证对象长度，并计算并返回导入文件的 SHA-256。已知 SHA-256 的历史资产继续校验该摘要。
- 在创建 RustFS 会话后、数据库持久化之前硬退出，可能遗留无数据库记录的 multipart 会话。常规取消和过期清理覆盖已记录会话。极大图像仍受服务器可用临时磁盘和解码时间约束。
- 直传和沙箱原件集成测试使用本地 RustFS、PostgreSQL 和真实 Guest 文件服务。生产反向代理、真实微虚机网络、Android/iOS 真机与浏览器选取器尚未实测。部署需一起更新 API、Worker、Guest 和 App，并运行迁移。

---

### Round 17（业务删除统一为单向软删除）— 2026-12-05

#### 本轮计划

1. 新增迁移 `00008_business_soft_deletes.sql`，为业务资源保留删除状态并调整活跃唯一约束。在 `backend/internal/adapter/postgres/{chat,agent,working,episodic,archive,account,mcp,provider,sandbox}_repo.go` 过滤已删除资源，确保旧 ID、父资源级联、关键词/向量检索和后台任务一致。
2. 改造 `core/chat`、`core/sandbox`、Temporal Adapter 与 Worker，持久化助手和计划任务的待停用状态，取消助手工作流，暂停调度并保留沙箱快照。沙箱重置保留旧工作区的快照记录并建立干净的新生命周期。临时租约、未完成分片及临时文件继续回收。
3. 更新 `core/memory`、Elasticsearch Adapter、OpenAPI 和架构文档。删除事件保留检索投影的失效标记，数据库读取始终过滤已删除资料。按需同步 App 和管理端删除后果文案。
4. 验证旧 ID 失效、重复删除幂等、同名重建、父资源删除后的关联访问，以及后台任务的重试和延迟事件。执行迁移与后端、受影响前端的验证，记录后提交。

#### 本轮改动

- 迁移 `00008_business_soft_deletes.sql` 为业务表增加删除标记，为有效名称和键建立部分唯一约束，并持久化待停用资源及退役沙箱。邀请码保留原凭证唯一约束。PostgreSQL 的 Chat、Agent、Working、Episodic、Archive、Account、MCP、Provider 和 Sandbox 仓储按删除状态过滤读写。工作记忆复用 `is_deleted`，重建同键条目时产生新 ID。历史消息、归档分块和邀请码核销留存。
- 助手与子资源的删除标记、搜索删除事件和 `resource_deactivations` 在同一事务写入。Chat 删除事件同步 App 清理缓存。HTTP 的助手子路由校验当前有效助手，Agent 在启动、处理排队调度及执行工具前再检查有效状态。公开模型目录直接查询数据库。
- Temporal 使用原地更新或暂停调度，Worker 定期重试停用。删除助手后取消其工作流、暂停并退役沙箱。显式沙箱重置及 AVC 处置复用退役路径，保留快照登记。新工作区使用独立实例 ID。
- Elasticsearch 为 L2 条目和 L3 分块按 ID 持久化删除标记。迟到的写入走部分更新，保留标记。活跃及历史检索排除已删除记录，重建索引的来源查询也过滤已删除行。同步 OpenAPI、WebSocket、架构文档以及 App 和管理端文案。
- 后端全仓竞态、vet、构建和两个前端的 TypeScript 与 ESLint 检查通过。真实 PostgreSQL 通过迁移升级、空状态回滚与重升、删除后的物理数据留存、旧 ID 失效、同名重建及停用任务重试。真实 Elasticsearch 通过严格映射升级和删除标记早于写入的验证。真实 Temporal 通过在位更新、暂停和取消工作流验证。沙箱退役在服务回归测试中通过。

#### 距离架构设计提案的差距

- 业务删除只对实施后的操作生效。已有聊天原文、旧摘要和已经持久化的审计可能包含过去引用的内容，保留历史记录。运行中已经交给外部系统的请求受对方取消能力约束。不同进程的运行时供应商快照最多可缓存 5 秒。
- 保留的数据继续占用存储。没有面向用户的恢复或永久清理入口。外部沙箱已经被供应商回收且此前没有快照时，无法保留其工作区。当前沙箱退役测试使用受控 Provider，尚未在真实 CubeSandbox 上重跑本轮整条链路。
- 需要在同一发布窗口更新 API、Worker 与 Indexer 并运行迁移。删除标记写入之后，旧版本的查询会暴露这些记录，因此迁移回滚会拒绝此状态。

---

### Round 18（沙箱出站切换 hev-socks5-tunnel 与外部 SOCKS5）— 2026-12-05

#### 本轮计划（Plan）

1. 将沙箱内出站转发从 Xray 改为 hev-socks5-tunnel：新增固定版本构建阶段与 `sandbox/network/{tun-setup.sh,render-hev-config.sh}`，默认使用 SOCKS5 原生 UDP 与 Mapped DNS，保留 TCP UDP 模式与 system DNS 作为可配置回退。
2. 删除随项目内置的 `xray-egress`：移除 `infra/xray/`、Compose 服务、Guest Xray 二进制与 `guest-xray-tun.json`、`SANDBOX_HOST_XRAY_*`、`XRAY_SOCKS_PORT`、`XRAY_HTTP_PORT`、`XRAY_API_PORT`。
3. 保留可选的外部 Xray API 集成：`adapter/xray`、`audit-sink` 的 StatsService 审计采集与 RoutingService 动态黑名单同步继续存在，`XRAY_API_ADDR` 改由部署者配置并默认关闭。
4. 后端新增 `SANDBOX_EGRESS_SOCKS5_*` 与 `SANDBOX_EGRESS_DNS_MODE` 配置，创建沙箱时经 CubeSandbox `envVars` 注入；更新 SELinux、`.env.example`、Compose 注释、README、Phase 2 设计与部署避坑文档。
5. 验证：`go -C backend build/vet/test -race`、`bash -n`、Compose YAML 解析、hev 配置渲染样例校验；如本机具备 Docker/CubeSandbox，再执行真实模板与出网冒烟。

#### 本轮改动

1. **沙箱出站切换**：`sandbox/images/base/Dockerfile` 固定 hev-socks5-tunnel `2.20.0` 源码构建阶段并替换 Guest Xray；新增 `sandbox/network/render-hev-config.sh`，重写 `tun-setup.sh` 与 `entrypoint.sh`，默认使用 SOCKS5 原生 UDP、Mapped DNS 与 fail-closed iptables 出网策略；`guest-xray-tun.json` 与 `infra/xray/` 全部删除。
2. **后端配置**：`app/config.go` 新增 `SANDBOX_EGRESS_SOCKS5_ADDR/PORT/USERNAME/PASSWORD/UDP_ADDR/UDP_MODE` 与 `SANDBOX_EGRESS_DNS_MODE`，校验 IPv4 字面量、端口、UDP/DNS 模式与认证组合；`XRAY_API_ADDR` 默认改为空。`core/sandbox` 新增 `EgressConfig`，创建沙箱时把非空配置写入 CubeSandbox `envVars`。`wire_api` / `wire_worker` 接通配置。
3. **保留可选 Xray API**：`adapter/xray`、`audit-sink` 的 `StatsService` 采集与 `RoutingService` 动态黑名单同步保留，仅在部署方配置 `XRAY_API_ADDR` 时启用；相关注释与文档改为“外部 Xray”。
4. **基础设施与文档**：Compose 删除 `xray-egress` 服务；`.env.example`/`.env` 替换 `XRAY_*` 与 `SANDBOX_HOST_XRAY_*`；SELinux 文件上下文和 `yuki_tun_t` 更新为 hev 并补充 `net_admin/net_raw`；两个 README、Phase 2 设计与部署避坑文档同步。
5. **验证**：`go -C backend build ./...`、`go -C backend vet ./...`、`go -C backend test -race -count=1 ./...` 全部通过；`bash -n` / `sh -n` 通过；渲染样例通过 PyYAML 解析，并用本地构建的 hev-socks5-tunnel 2.20.0 验证配置可解析；`docker compose config --quiet` 通过。Docker/Podman 镜像构建在本机因 Docker socket 权限与构建网络代理不可用未执行，hev 源码本地构建与二进制启动验证通过。

#### 距离架构设计提案的差距

- 未在真实 CubeSandbox microVM、Guest SELinux Enforcing 内核与真实上游 SOCKS5 上完成端到端冒烟；沙箱内 `iptables`、TUN、UDP relay 与 `mapdns` 仍需要在目标模板验证。
- 已有沙箱与旧快照继续使用原 Xray 模板，必须显式重建或新建实例后才会走 hev-socks5-tunnel。
- 上游 SOCKS5 只支持单个 IPv4 字面量；不支持域名、多地址轮换或 IPv6 上游。UDP relay 地址与入口不一致时需要手工配置 `SANDBOX_EGRESS_SOCKS5_UDP_ADDR`。
- `mapdns` 模式下沙箱看不到真实 IP，域名解析到私网地址时的 SSRF 防护依赖上游代理；沙箱内只保留 IP 字面量与静态私网/保留地址拦截。
- RustFS 导入/导出现在与普通公网流量一样经上游 SOCKS5，代理必须能解析并访问 `RUSTFS_PUBLIC_ENDPOINT`。
- 沙箱创建后不会热更新 SOCKS5 配置；修改 `.env` 只影响新建或重建的沙箱。
- hev-socks5-tunnel 作为后台子进程启动，当前只在启动阶段检查存活，运行期异常退出没有自动重启或快速失败上报。
- 外部 Xray API 的入站/出站 tag 仍固定为 `sandbox-socks-in`、`sandbox-http-in` 与 `block`；部署方的 Xray 配置必须匹配。
- 上游代理用户名/密码经 CubeSandbox `envVars` 下发，Cube 控制面可见；生产环境建议使用仅允许沙箱出口的专用代理账号。
- 原 `infra/xray/sandbox-egress.json` 的 geosite/geoip/恶意域名/IP/RustFS 定向放行基线已移除，需由部署方在上游代理重建；沙箱内只保留静态私网/保留地址与高危端口拦截。
- 管理端「内部文件存储放行地址」不再有内置 Xray 静态配置承接；RustFS 定向放行需要在上游代理配置，动态黑名单字段仍通过外部 Xray API 生效。

---

### Round 19（Elasticsearch 改用官方镜像 + IK 插件初始化）— 2026-12-05

#### 本轮计划（Plan）

1. Elasticsearch 服务改用官方 `docker.elastic.co/elasticsearch/elasticsearch:8.19.26`（当前最新 8.19.x 维护补丁，不锁 digest），删除自建 `yuki-elasticsearch` 镜像、`infra/elasticsearch/Dockerfile` 与 `infra-images` CI。
2. 新增一次性 `elasticsearch-plugins` 初始化服务：使用同一官方镜像，从镜像自身的 `lib/elasticsearch-*.jar` 推导版本，安装匹配版本的 InfiniLabs `analysis-ik` 到共享插件卷与 `config/analysis-ik` 卷，并 chown 给 UID 1000；Elasticsearch 启动前等待其成功完成。
3. 更新 `.env.example`/`.env` 的 `ELASTICSEARCH_IMAGE` 覆盖项、README、Phase 2 设计、部署避坑文档与 round 记录。
4. 说明首次从 8.17.x 数据卷升级到 8.19.26 前必须备份 `elasticsearch-data`，升级后不能直接回退；后续评估 9.x 迁移。
5. 验证：`docker compose config --quiet`、官方镜像 tag/plugin 包检查、初始化脚本在官方镜像中的实际安装、后端构建与测试；如环境允许，再启动 Elasticsearch 验证 `ik_smart`/`ik_max_word` 与索引映射。

#### 本轮改动

1. **官方镜像**：Compose 的 `elasticsearch` 与一次性的 `elasticsearch-plugins` 均改为 `${ELASTICSEARCH_IMAGE:-docker.elastic.co/elasticsearch/elasticsearch:8.19.26}`；不再使用 digest 锁定旧补丁。删除 `infra/elasticsearch/Dockerfile` 与 `.github/workflows/infra-images.yml`。
2. **IK 初始化**：新增 `infra/elasticsearch/install-ik.sh`，从官方镜像的 `lib/elasticsearch-*.jar` 推导 ES 版本，安装匹配的 InfiniLabs `analysis-ik` 到 `elasticsearch-plugins` 与 `elasticsearch-ik-config` 两个共享卷，chown 给 UID 1000；Compose 用 `service_completed_successfully` 等待初始化完成。支持 `ELASTICSEARCH_IMAGE` 覆盖。
3. **文档**：README/README_zh-CN、Phase 2 设计、部署避坑文档同步更新官方镜像、插件初始化与 8.17 -> 8.19 数据卷升级注意事项。
4. **验证**：`docker compose config --quiet` 通过；官方 8.19.26 tag 与 `analysis-ik-8.19.26.zip` 均确认存在；`install-ik.sh` 在官方 Elasticsearch 8.19.23 镜像中实际执行成功，完成插件下载、安装、配置目录生成与 UID 1000 授权；后端构建与测试不受影响。

#### 距离架构设计提案的差距

- 未在真实 Docker 环境中启动完整 Elasticsearch 并使用共享卷验证 `ik_smart`/`ik_max_word`、`int8_hnsw` 查询与索引写入；初始化脚本本身已在官方镜像中实测通过。
- ES 8.17.x 数据卷首次升级到 8.19.26 的集群元数据迁移未实测；升级前必须备份 `elasticsearch-data`，升级后的数据卷不能直接回退。
- 没有自动依赖更新；后续需要评估 9.x 兼容性迁移，并在 Elastic 发布新的 8.19.x 补丁时更新 Compose 中的官方 tag。
- 若指定的 8.19.x 补丁尚无匹配的 IK 插件包，初始化会失败；需要选择已发布 IK 包的补丁。
