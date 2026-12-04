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

---

### 补充修复（Tavily Streamable HTTP MCP 双协议兼容 + MCP CookieJar + 聊天页重复轮询修复）— 2026-12-02

#### 本轮计划（Plan）
1. 在 `backend/internal/adapter/tavily/` 新增 Streamable HTTP MCP 支持（`mcp.go`、`client.go`、`dynamic.go`、`client_test.go`）：自动识别 `https://mcp.tavily.com/mcp` 等 MCP 端点，通过官方 `github.com/modelcontextprotocol/go-sdk/mcp` 的 `StreamableClientTransport` + `Authorization: Bearer` + `cookiejar` 粘性会话调用 `tavily_search` / `tavily_extract`（兼容 `tavily-search` / `tavily-extract`），同时保留原有 `https://api.tavily.com` REST API 支持，使管理后台「测试连接」与 Agent Loop 联网工具对两种接入方式无缝通过。
2. 在 `backend/internal/adapter/mcp/client.go` 为通用远程 HTTP MCP 客户端补充 `cookiejar.New(nil)`，避免 AWS ALB 等负载均衡粘性会话丢 Session。
3. 更新 `frontend/admin/src/features/providers/providers-view.tsx` 搜索服务商地址占位提示，并修复 `frontend/app/src/app/chat/[id].tsx` 中因 `assistants` 依赖导致的重复拉取消息/已读循环。

#### 本轮改动
1. `backend/internal/adapter/tavily/{mcp.go,client.go,dynamic.go,client_test.go}`：
   - 新增 `isMCPEndpoint` 自动检测 MCP 端点（主机前缀 `mcp.` 或路径含 `/mcp`），对 `Search` / `Extract` 自动走 Streamable HTTP MCP（含 `cookiejar.New(nil)` 保持 `AWSALB` 粘性会话 + `Authorization: Bearer` 鉴权 + 自动发现 `tavily_search`/`tavily-search` 与 `tavily_extract`/`tavily-extract` 工具名 + JSON/纯文本双解析 + Redis 缓存）；对标准 REST 端点（`https://api.tavily.com`）保持原逻辑不变。
   - 新增单元测试 `TestTavilyMCPSearchExtractAndProbe` 覆盖有效/无效 Key 探测、缓存命中与 Extract 流程。
2. `backend/internal/adapter/mcp/client.go`：为通用 Streamable HTTP MCP 客户端增加 `cookiejar.New(nil)`，防止远程负载均衡粘性会话失效。
3. `frontend/admin/src/features/providers/providers-view.tsx`：搜索服务商地址占位提示更新为 `https://api.tavily.com 或 https://mcp.tavily.com/mcp`。
4. `frontend/app/src/app/chat/[id].tsx`：使用 ref 读取 `assistants` 缓存状态，避免 `markRead` 更新 `assistants` 导致聊天页循环请求 `GET /messages` 与 `POST /read`。
5. **验证结果**：
   - `go -C backend test -v ./internal/adapter/tavily/... ./internal/adapter/mcp/... ./internal/core/provider/...`：**PASS**
   - `pnpm --dir frontend/admin exec tsc --noEmit` & `pnpm --dir frontend/app exec tsc --noEmit && eslint src/app/chat/[id].tsx`：**PASS**
   - 重编并重启 `api`（`:8080`）与 `worker`，实测调用管理后台 `POST /api/v1/admin/providers/01950000-0000-7000-8000-000000000002/test` 真实连接 `https://mcp.tavily.com/mcp` 返回 `{"ok":true,"latency_ms":1365,"message":"MCP connection verified"}`。

#### 距离架构设计提案的差距
- 无新增架构偏离；Tavily 现已同时支持 REST 与 Streamable HTTP MCP 两种官方接入方式，Phase 2 记忆检索仍按原规划保留在 `docs/phase2/todo.md`。

---

### 安全加固（禁用 `stdio` MCP，仅开放 HTTP MCP）— 2026-12-04

#### 本轮计划（Plan）
消除多用户场景下任意已认证用户通过注册 `stdio` MCP Server 在后端宿主机触发 RCE 的 P0 漏洞，全链路禁用 `stdio` 仅开放远程 HTTP MCP：
1. **`backend/internal/core/agent/mcp.go`**：
   - `CreateServer` 仅允许 `transport == "http"`（留空默认 `"http"`），明确拒绝 `"stdio"` 等其他传输协议；校验 `endpoint_or_cmd` 必须为合法的 `http://` 或 `https://` URL，并忽略/清空命令行 `args`。
   - `UpdateServer` 拒绝修改或启用历史 `transport != "http"` 的服务器记录，并在更新 `endpoint_or_cmd` 时强制校验 `http://` / `https://` URL。
   - `ListUserTools` 增加纵深防御，自动跳过历史数据库中残留的非 `http` 记录，绝不向 `MCPTransport` 派发。
2. **`backend/internal/adapter/mcp/client.go`**：
   - 彻底移除 `os/exec` 引入与 `case "stdio":` 本地子进程执行逻辑（`exec.CommandContext` + `mcpsdk.CommandTransport`）。
   - `connect` 仅接受 `"http"`（或空串回落 `"http"`）并校验 URL scheme 与 host，任何 `"stdio"` 或未知 transport 一律返回错误。
3. **前端类型与契约同步**：
   - 收窄 `frontend/app/src/lib/types/api.ts` 与 `frontend/app/src/lib/api/yuki.ts` 中 `MCPServer.transport` 为 `'http'`；同步更新 `docs/api/openapi.yaml` 摘要说明仅支持 HTTP MCP。
4. **单元测试与验证**：
   - 在 `backend/internal/core/agent/m4_test.go` 与 `backend/internal/adapter/mcp/client_test.go` 新增测试，覆盖 `stdio` 注册/更新/列表跳过/客户端连接拒绝及非法 URL 校验。
   - 运行 `go vet ./...`、`go test -race ./...` 及 `frontend/app` 类型与 lint 检查，按 `CONTRIBUTING.md` 原子提交。

#### 本轮改动
1. **后端核心业务层收口（`backend/internal/core/agent/mcp.go`）**：
   - 新增 `validateHTTPMCPEndpoint` 校验 MCP 端点必须为合法 `http://` 或 `https://` URL（非空 hostname）。
   - `CreateServer` 仅允许 `transport == "http"`（留空默认 `"http"`），明确拒绝 `"stdio"` 等其他传输方式并清空命令行 `Args`。
   - `UpdateServer` 拒绝修改或重新启用历史非 `http` 记录，更新 `endpoint_or_cmd` 时强制校验 HTTP(S) URL。
   - `ListUserTools` 跳过历史数据库中残留的非 `http` 记录，提供纵深防御。
2. **后端 MCP 适配器移除本地命令执行（`backend/internal/adapter/mcp/client.go`）**：
   - 移除 `os/exec` 依赖及 `case "stdio":` 分支（`exec.CommandContext` + `mcpsdk.CommandTransport`），仅允许 Streamable HTTP 传输并在 `connect()` 内复检 HTTP(S) URL。
3. **前端类型与契约同步**：
   - `frontend/app/src/lib/types/api.ts`、`frontend/app/src/lib/api/yuki.ts` 将 MCP `transport` 类型收窄为 `'http'`；同步更新 `docs/api/openapi.yaml` 注册摘要说明 `stdio` 已禁用。
4. **单元测试与验证结果**：
   - 新增 `TestMCPClientRejectsStdioTransportAndInvalidEndpoint`（`backend/internal/adapter/mcp/client_test.go`）与 `TestMCPServiceDisablesStdioAndValidatesHTTPEndpoint`（`backend/internal/core/agent/m4_test.go`）。
   - `cd backend && go vet ./... && go test -race -count=1 ./...`：**PASS**（全部包通过，零数据竞争）。
   - `cd frontend/app && pnpm exec tsc --noEmit && pnpm exec eslint src`：**PASS**（0 errors, 0 warnings）。

#### 距离架构设计提案的差距
- 历史迁移脚本 `migrations/00001_init_v1_schema.sql` 中 `mcp_servers.transport` 的 CHECK 约束仍保留 `('http', 'stdio')` 与 `args` 列以兼容已有库表，实际运行态已由 `core/agent` 与 `adapter/mcp` 双层强制仅开放 HTTP MCP。
- 远程 HTTP MCP 的 SSRF 防护（解析 IP 后拦截回环/私网/Link-Local 地址与重定向校验）留待下一批 P0 安全修复提交。
