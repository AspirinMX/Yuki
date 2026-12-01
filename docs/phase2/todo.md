# Phase 2 阶段 Todo：混合检索记忆（ES + Debezium + Kafka）与云端沙箱（CubeSandbox + `dot-sandboxd`）

> **架构设计文档**：[docs/phase2/design.md](design.md) · **V1 基线总纲**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **状态**：**进行中**（本地暂不联调外部中间件，全部核心代码、基础设施/安全配置、迁移、OpenAPI 与 `-race` 单测一次落地到位）。

---

## 一、任务总清单

### A. 基础设施、迁移与安全配置
- [ ] 更新 `docker-compose.yaml` 与 `.env.example`（PG17 `wal_level=logical` + `max_slot_wal_keep_size`；新增 Elasticsearch + `analysis-ik`、Kafka KRaft、Debezium Connect）
- [ ] 交付 ES 索引 Mapping 与自定义 IK 镜像配置：`infra/elasticsearch/{Dockerfile,mappings/episodic.json,mappings/archive.json}`
- [ ] 交付 Debezium Outbox Connector 注册配置：`infra/debezium/register-memory-outbox.json`
- [ ] 交付宿主机 Xray 黑名单出站配置：`infra/xray/sandbox-egress.json`（拦截私网/元数据/有害域名/有害 IP/BT/P2P/SMTP，定向放行 RustFS）
- [ ] 交付沙箱内 TUN 路由与代理配置：`sandbox/network/{tun-setup.sh,guest-xray-tun.json}`
- [ ] 交付沙箱最小权限 + SELinux 加固策略与 OCI 镜像：`sandbox/selinux/{dot_sandbox.te,dot_sandbox.fc,README.md}`、`sandbox/images/base/Dockerfile`
- [ ] 新增数据库迁移 `backend/migrations/00002_phase2_memory_and_sandbox.sql`（`episodic_memories`、`archive_documents`、`archive_chunks`、`memory_outbox_events`、`assistant_sandboxes`、`assistants.archived_until_seq`）

### B. 混合检索记忆（`core/memory/{search,episodic,archive}` + ES + Kafka Indexer）
- [ ] 实现 `core/memory/search`（结构感知分块器、RRF $k=60$ 融合器、检索与向量端口）
- [ ] 实现 `adapter/openai/embeddings.go`（`text-embedding-3-small` 512 维批量打包、指数退避重试、Redis 24h 查询向量缓存）
- [ ] 实现 `adapter/elasticsearch/`（ES REST/Bulk/Search 客户端，`routing=user_id`、BM25 `tags^2 + content^1` + 512d kNN + 幂等 Partial Update）
- [ ] 实现 `adapter/kafka/` 与 `backend/cmd/indexer/`（`franz-go` 攒批消费、仅文本变化算 Embedding、状态变更免 Embedding、DLQ 死信与 `--reindex` 全量回填）
- [ ] 实现精简 `core/memory/episodic` + `adapter/postgres/episodic_repo.go`（去写死 `kind`/`title`/`confidence`；自由标签 Top-30 收敛 + 非硬过滤；双时间 `valid_to`/`superseded_by`；同 PG 事务写 Outbox）
- [ ] 实现 `core/memory/archive` + `adapter/postgres/archive_repo.go`（对话时间线增量与 Compact 前兜底归档、文档/笔记、Tavily `web_extract` 网页快照、图片 + PDF 统一走 `gpt-6.2-astra` Base64 提取；Neighbor Expansion）
- [ ] 扩展 `MemoryCurator` 协同维护 L1 `working` + L2 `episodic` 并触发轮末对话归档；注册主 Agent 工具 `episodic_memory_search`、`episodic_memory_record`、`archive_search`、`media_inspect`（图片/PDF Base64 按需水合），升级 `web_extract(save_to_archive)`

### C. 云端沙箱子系统（CubeSandbox + `dot-sandboxd`）
- [ ] 实现 `backend/internal/sandboxd/` 与 `backend/cmd/sandboxd/`：
  - 持久化、可复用、同步自动转异步的 PTY Shell 会话引擎（`source` 临时脚本 + 加密随机哨兵、长轮询 RingBuffer + 滚动日志、`-pgid` 进程组信号清理、降权 `workspace` + 清敏感环境变量）
  - 安全文件读写/目录列表/精准乐观锁编辑/短时效 Presigned URL 流式导入导出 RustFS
- [ ] 实现 `core/sandbox` + `adapter/postgres/sandbox_repo.go` + `adapter/cubesandbox/`（CubeAPI 控制面三态生命周期 + CubeProxy 数据面 + RustFS Presign 编排与资产验真）
- [ ] 注册 10 个沙箱内置工具（`sandbox_shell_*`、`sandbox_file_*`），挂载用户端 L2/L3 与沙箱管理 REST API 并全量同步 `docs/api/openapi.yaml`

### D. 验证与提交
- [ ] 更新 `internal/core/arch_test.go`（严禁 `core` 引入 Kafka/ES/PTY 等外部 SDK）
- [ ] 补齐全量单元测试：`sandboxd` 真实 Linux PTY 同步/异步/复用/信号/文件编辑/导入导出测试、Indexer 攒批/状态变更免 Embed/DLQ 测试、ES DSL/RRF 测试、`episodic` 双时间覆盖与多用户隔离测试、`archive` 分块/图片+PDF 提取/`media_inspect` Base64 水合测试、OpenAPI 路由全量对齐测试
- [ ] 全量执行 `docker compose config --quiet`、`go build ./...`、`go vet ./...`、`go test -race -count=1 ./...` 全部通过并按 `CONTRIBUTING.md` 原子化多行提交

---

## 二、开发轮次记录（Round Logs）

### Round 1 — 2026-12-02

#### 本轮计划（Plan）
依据确认后的 [docs/phase2/design.md](design.md)，完成整个 Phase 2 的全部基础设施/安全配置、数据库迁移、记忆系统（L2/L3 + ES + Debezium + Kafka Indexer）、沙箱系统（CubeSandbox + `dot-sandboxd` + Xray/TUN + SELinux）、Agent 工具、REST API、OpenAPI 契约与 `-race` 单元测试：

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
   - 新增 `backend/internal/core/memory/{search,episodic,archive}/`
   - 新增 `backend/internal/adapter/openai/embeddings.go`、`backend/internal/adapter/elasticsearch/`、`backend/internal/adapter/kafka/`、`backend/internal/adapter/postgres/{episodic_repo,archive_repo}.go`、`backend/cmd/indexer/main.go`
   - 升级 `backend/internal/core/agent/`（`ToolResult.InspectAssets` 支持 `media_inspect` Base64 下一 Step 水合、Compact 前兜底归档、统一 `MemoryCurator` L1+L2+时间线归档）与 `backend/internal/core/agent/tools/{memory,tavily}.go`
5. **沙箱 Guest Agent、CubeSandbox 后端与工具集成**：
   - 新增 `backend/internal/sandboxd/`、`backend/cmd/sandboxd/main.go`
   - 新增 `backend/internal/core/sandbox/`、`backend/internal/adapter/cubesandbox/`、`backend/internal/adapter/postgres/sandbox_repo.go`、`backend/internal/core/agent/tools/sandbox.go`
6. **REST API、App 装配、OpenAPI 与验证**：
   - 新增 `backend/internal/delivery/httpapi/{memory,sandbox}.go`，更新 `routes.go`、`routes_test.go`、`wire_api.go`、`wire_worker.go`、`arch_test.go`、`docs/api/openapi.yaml`
   - 执行全量构建、静态检查、`-race` 单元测试与原子化提交。

#### 本轮改动
<!-- 编码与验证完成后填写 -->

#### 距离架构设计提案的差距
<!-- 编码与验证完成后填写 -->
