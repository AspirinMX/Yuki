# Phase 2 阶段 Todo：混合检索记忆（ES + Debezium + Kafka）与云端沙箱（CubeSandbox + `dot-sandboxd`）

> **架构设计文档**：[docs/phase2/design.md](design.md) · **V1 基线总纲**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **状态**：**Round 1 后端与基础设施代码全部完成并通过 `-race` 验证**（按约定本地暂不启动外部中间件联调）。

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

### C. 云端沙箱子系统（CubeSandbox + `dot-sandboxd`）
- [x] 实现 `backend/internal/sandboxd/` 与 `backend/cmd/sandboxd/`：
  - 持久化、可复用、同步超时自动转异步的 Linux PTY Shell 会话引擎（`creack/pty` + 内核 termios 关回显 + `source` 临时脚本与拆分随机哨兵 + 长轮询 RingBuffer + `-pgid` 进程组信号清理 + 清洗敏感环境变量）
  - 安全工作区路径防软链穿越 + 文件读取/目录列表/原子写入/乐观锁 SHA-256 精准编辑 + 零永久凭证 Presigned URL 流式导入导出 RustFS
- [x] 实现 `core/sandbox` + `adapter/postgres/sandbox_repo.go` + `adapter/cubesandbox/`（CubeAPI 控制面三态生命周期 + CubeProxy 数据面 + AES-256-GCM Token 加密 + RustFS Presign 编排与 `HeadObject` 验真）
- [x] 注册 10 个沙箱内置工具（`sandbox_shell_*`、`sandbox_file_*`），挂载用户端 L2/L3 与沙箱管理 REST API 并全量同步 `docs/api/openapi.yaml`

### D. 验证与提交
- [x] 更新 `internal/core/arch_test.go`（严禁 `core` 引入 `openai-go`、`go-elasticsearch`、`franz-go`、`modelcontextprotocol`、`creack/pty`）
- [x] 补齐全量单元测试并通过 `docker compose config --quiet`、`go build ./...`、`go vet ./...`、`go test -race -count=1 ./...`（22 个测试包全绿）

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
<!-- 编码与验证完成后填写 -->

#### 距离架构设计提案的差距
<!-- 编码与验证完成后填写 -->
