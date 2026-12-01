# M4 阶段 Todo 提案：MCP 扩展 + Admin 后台完备 + 自动化验证

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：接入多用户 MCP 外部工具生态，补齐面向 `frontend/admin` 的全部管理运维 API，并完成核心架构红线与长期运行确定性的自动化测试覆盖，达到 V1 生产可用标准。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 多用户 MCP Client 工具生态 (`core/agent/mcp.go` + `adapter/mcp`)
- [x] 实现 `mcp_servers` CRUD API（支持按用户隔离配置、AES-256-GCM 敏感鉴权凭据加密存储）
- [x] 实现 MCP Client 工具动态发现与执行桥接，默认将外部写操作归类为 `review_required` 交由 Review Agent 审核
- [x] 实现 `GET /api/v1/tools` 统一目录接口，展示内置工具、Tavily 与当前用户可用 MCP 工具及其审核策略

### 2. 管理后台完整 API（面向 `frontend/admin`）
- [x] 实现 `GET /api/v1/admin/overview`（用户总数、邀请码核销数、活跃助手与运行中 Loop 数、平均 Prompt Cache 命中率）
- [x] 实现 `assistant_templates` 完整 CRUD（`/api/v1/admin/assistant-templates`）及用户侧模板列表与基于模板一键创建助手
- [x] 实现运行与审计观测接口：`GET /api/v1/admin/runs`（支持按状态、超步数、`force_stopped` 筛选）、`GET /api/v1/admin/runs/{id}/trace`、`GET /api/v1/admin/tool-calls`（支持筛选 Review Agent 拦截记录）
- [x] 实现全局系统配置接口：`GET / PATCH /api/v1/admin/settings`（默认模型、6 档推理强度、272k/128k 与 80% 压缩比例、500+50 步数策略、Review/Curator 模型配置）

### 3. 契约完善与自动化测试加固
- [x] 完善 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`，并通过单测自动校验全部 Gin 路由与 OpenAPI 100% 一致
- [x] 编写 `core/agent` 纯内存单元测试套件（零 DB/Redis/Temporal 依赖）：覆盖 6 步循环、80% Compact 触发、500 步软提醒与硬停、跨模型 `encrypted_content` 无条件回传、工作记忆仅 Delta 广播与前缀字节一致、Review Agent 拦截回流、多模态 Base64 水合与 MCP 风险分级
- [x] 编写 Temporal `WorkflowReplayer` 确定性注册校验与 `ContinueAsNew`（80 步自动延续状态）测试
- [x] 编写多用户隔离与安全测试（验证跨用户 IDOR 零越权、Admin RBAC 401/403、邀请码原子限次核销、RustFS 路径隔离、多模态 Base64 校验）
- [x] 增强架构边界静态检查（验证 `internal/core` 零引入 `adapter`/`delivery`/基础设施 SDK，且 `internal/adapter` 零引入 `delivery`/`app`）

---

## 二、阶段验收标准

1. 用户可自主挂载一个测试 MCP Server，读取类工具直接执行，写操作类工具必经 Review Agent 评审并在管理后台 `tool_calls` 审计页完整可见。
2. `frontend/admin` 所需的全套 `/api/v1/admin/*` 接口全部就绪并通过 OpenAPI 校验。
3. `go test -race ./...` 全量通过（含 `core/agent` 内存测试、Temporal Replay 确定性测试与多用户隔离测试）。
4. 架构依赖检查脚本通过，零反向依赖。

---

## 三、开发轮次记录（Round Logs）

### Round 1 (2026-12-02)

#### 本轮计划
- 多用户 MCP Client 生态（`core/agent/mcp.go`、`core/agent/tools/mcp.go`、`adapter/mcp/{client,client_test}.go`、`adapter/postgres/mcp_repo.go`、`delivery/httpapi/tools_mcp.go`）：实现 `mcp_servers` 凭据加密存储与 CRUD、MCP JSON-RPC 2.0 工具发现/调用（写操作默认 `review_required` 经 Review Agent 审核）以及 `GET /api/v1/tools` 统一目录接口。
- Admin 完整后台 API（`delivery/httpapi/admin.go`、`routes.go`、`wire_api.go`、`wire_worker.go`）：补齐 `/admin/overview`、`/admin/assistant-templates` CRUD、`/admin/runs`、`/admin/runs/:id/trace`、`/admin/tool-calls` 与 `/admin/settings`。
- 契约与自动化测试加固：补全 `docs/api/openapi.yaml` 并新增 Gin 路由与 OpenAPI 一致性测试（`delivery/httpapi/routes_test.go`）、Temporal `ContinueAsNew` 与 `WorkflowReplayer` 确定性测试（`delivery/temporal/replay_test.go`）、Curator + Delta + Prefix 字节一致端到端测试（`core/agent/m4_test.go`）以及增强版跨层依赖边界测试，按功能原子提交。

#### 本轮改动
- 多用户 MCP Client 生态：新增 `internal/core/agent/mcp.go`、`internal/adapter/mcp/{client,client_test}.go`、`internal/adapter/postgres/mcp_repo.go`、`internal/delivery/httpapi/tools_mcp.go`，实现按用户隔离的 MCP Server 注册（AES-256-GCM 加密鉴权头）、JSON-RPC 2.0 `tools/list` & `tools/call`、外部写操作自动归类 `review_required` 过 Review Agent，以及 `GET /api/v1/tools` 统一目录接口。
- Admin 完整后台治理 API：新增 `internal/delivery/httpapi/admin.go`，挂载 `/admin/overview`、`/admin/assistant-templates` CRUD、`/admin/runs`、`/admin/runs/:id/trace`、`/admin/tool-calls` 与 `/admin/settings`，全部接线至 `routes.go`、`wire_api.go` 与 `wire_worker.go` 并同步补全 `docs/api/openapi.yaml`。
- 自动化测试与边界加固：新增 `delivery/httpapi/routes_test.go`（Gin 全量 40+ 路由与 `docs/api/openapi.yaml` 一致性断言 + Admin RBAC 401/403 校验）、`delivery/temporal/replay_test.go`（80 步 `ContinueAsNew` 状态延续 + `ScheduleTriggerWorkflow` + `WorkflowReplayer` 注册校验）、`core/agent/m4_test.go`（Curator Delta 注入 + L0 前缀字节一致 KV Cache 稳定性 + MCP 隔离与审核拦截），并扩展 `core/arch_test.go` 同时禁止 `adapter → delivery`。
- 验证结果：`go build ./...`、`go vet ./...`、`go test -v -race -count=1 ./...` 全量通过（100% 绿灯，零数据竞争）。

#### 距离架构设计提案的差距
- MCP 传输层当前完整实现了生产主流的无状态 Streamable HTTP JSON-RPC 2.0 客户端，`stdio` 本地子进程传输在 Schema 与校验中已预留，如需在服务器拉起本地子进程 MCP 可在 `adapter/mcp` 增量补充。
- 真实容器联调集成测试（实际连库跑 `cmd/migrate up`、真实 RustFS 预签名上传、真实 OpenAI/Tavily 外网调用）依赖运行态 Docker 与 API Keys，待部署/本地起 `docker compose up -d` 后执行端到端冒烟验证。
- Phase 2 的 `core/memory/episodic` 与 `core/memory/archive` 按架构提案规划留待后续阶段实施（见 `docs/phase2/todo.md`）。
