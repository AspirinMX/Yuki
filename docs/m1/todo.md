# M1 阶段 Todo 提案：邀请码多用户 + 类 Telegram 实时通信 + Codex 6 步 Agent Loop

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：完成从“邀请码注册登录 → 创建助手 → 类 Telegram 多端聊天 → Codex 6 步 Agent Loop 调用 `gpt-6.2-astra` → 非流式原子 `send_message` 回复 → 80% 自研 Compact 与 500 步软提醒/硬停”的全链路闭环。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 多用户账户与邀请码准入 (`core/account`)
- [x] 实现邀请码管理与原子核销逻辑（`invite_codes` + `invite_redemptions`，防并发超领）
- [x] 实现用户注册（必填有效 `invite_code`）、密码哈希（Argon2id）、登录、JWT Access Token + Refresh Token 轮换与登出
- [x] 实现 RBAC 中间件（`user` / `admin`）与多端设备会话管理（`user_sessions`）
- [x] 实现 30 秒一次性 WebSocket 握手票据（`POST /api/v1/auth/ws-ticket`，存 Redis）
- [x] 实现管理端基础接口：`/api/v1/admin/invite-codes`（创建/批量生成/禁用/查核销）与 `/api/v1/admin/users`（列表/启停/改角色）

### 2. 助手管理与类 Telegram 消息时间线 (`core/chat` + `delivery/ws` + `adapter/redis`)
- [x] 实现助手 CRUD（自动初始化默认模型配置：272k/128k、80% 压缩比、`reasoning_effort`、500+50 步策略）与手动上下文重置（`POST /assistants/{id}/context/reset`）
- [x] 实现消息时间线服务：事务原子递增 `assistants.last_seq`、`client_msg_id` 幂等去重、双向游标分页（`before_seq`/`after_seq`）、已读水位（`POST /assistants/{id}/read`）
- [x] 实现多端同步接口：`GET /api/v1/sync/bootstrap` 与 `GET /api/v1/sync/delta`
- [x] 实现客户端 WebSocket 网关（`delivery/ws` + `coder/websocket`）与 Redis Pub/Sub 按 `user_id` 广播：推送 `message.created`、`assistant.status`（`idle`/`typing`/`running_tool`/`compacting`）、`assistant.unread_updated`

### 3. OpenAI Responses API 适配器 (`adapter/openai`)
- [x] 实现纯 HTTP POST + SSE 客户端对接 `POST /v1/responses`（`gpt-6.2-astra`，严禁上游 WebSocket、严禁 `previous_response_id`、严禁调用专有 compact 端点）
- [x] 强校验 6 档推理强度枚举（`none` / `low` / `medium` / `high` / `xhigh` / `max`）与输出上限（≤ 128k）
- [x] 请求固定携带 `store: false`、`include: ["reasoning.encrypted_content"]` 与 `prompt_cache_key`
- [x] 完整解析 SSE 事件并产出 `reasoning`（含 `encrypted_content`、`summary`、`id`）、`function_call`（`output_item.done` 即刻产出回调）、`assistant_message` 与精确 `usage`

### 4. Codex 6 步 Agent Loop 与 Temporal 外壳 (`core/agent` + `delivery/temporal`)
- [x] Step 1 (`context.go`)：组装不可变 `instructions`（内置人类多次短消息与 `send_message` 强约束）+ `context_checkpoints` + `context_items`，**无条件原样回传所有加密思维链（跨模型不丢弃）**
- [x] Step 2 (`reminder.go`)：构建 `<system-reminder>`（当前时间/时区、运行中新到用户消息、超 500 步软提醒）
- [x] Step 3 (`compact.go`)：判定估算输入 ≥ 272k × 80%（217.6k）时，自主发普通 Responses 请求完成同步 Compact，写入 `context_checkpoints(epoch + 1)` 保留近期完整轮次与工具配对；补齐手动 Compact API
- [x] Step 4–5 (`runner.go`)：消费上游 HTTP SSE 维持 `typing` 状态与 Temporal Heartbeat，收到完整 `function_call` 立即并发执行工具
- [x] 内置非流式原子 `send_message` 工具（`tools/send_message.go`）与 `timeline_read` 工具：原子落库 `messages` 并广播 `message.created`（原始 `output_text` 仅内部落库不推给用户）
- [x] Step 6 (`persist.go`)：单事务全量落库 `system_reminders`、`tool_calls`、`context_items` 与 `agent_runs` Token/步数统计
- [x] 步数收敛策略：无硬上限；超 `500` 步注入提醒，再经 `50` 步未结束则强制停止并写入系统提示消息
- [x] 薄层 Temporal 外壳（`delivery/temporal` + `adapter/temporal`）：`AssistantLoopWorkflow`（ID: `assistant-loop:{uid}:{aid}`），实现空闲防抖合并（如 800ms）、运行中收件箱排队（下步 Step 2 注入）、`SigCancel` 取消、`ContinueAsNew` 与 15m 空闲休眠
- [x] 实现运行追踪接口：`GET /assistants/{id}/runs`、`GET /runs/{run_id}/trace`（返回完整 `tool_calls` 与 `system_reminders`）、`POST /runs/{run_id}/cancel`
- [x] 同步更新 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`

---

## 二、阶段验收标准

1. 未带有效邀请码无法注册；用管理员生成的邀请码注册两个用户，互相无法访问对方的助手、消息与 WS 事件。
2. 同一账号两端同时在线，发消息实时同步；连发 3 条消息空闲时防抖合并触发，运行中插话在下一轮 Step 2 的 `<system-reminder>` 中被模型自然感知。
3. 模型仅通过 `send_message` 工具产出多条简短完整气泡，不出现半成品流式草稿；原始 `output_text` 不泄露到聊天列表。
4. 切换助手模型后抓包/单测验证历史 `reasoning.encrypted_content` 仍原样回传。
5. 调低测试配置阈值可验证 80% 自研 Compact、500 步软提醒与硬停兜底均按预期触发，且每次 `tool_calls` 与 `system_reminders` 均可从 PG 完整查询。

---

## 三、开发轮次记录（Round Logs）

### Round 1 (2026-12-02)

#### 本轮计划
- 多用户账户与邀请码（`core/account`、`adapter/postgres/account_repo.go`、`adapter/redis/realtime.go`、`delivery/httpapi/{middleware.go,account.go}`）：实现原子邀请码核销注册、Argon2id 登录、JWT Access + 轮换 Refresh Token、30s WS Ticket、RBAC 中间件及 `/admin/invite-codes`、`/admin/users`。
- 助手与类 Telegram 时间线（`core/chat`、`adapter/postgres/chat_repo.go`、`delivery/httpapi/chat.go`、`delivery/ws/hub.go`）：实现助手 CRUD、原子 `seq` 幂等消息写入、双向游标分页、已读水位、`/sync/bootstrap` & `/sync/delta`、上下文重置以及客户端 WebSocket 网关 + Redis Pub/Sub 广播。
- OpenAI Responses API 客户端（`adapter/openai`）：实现纯 HTTP POST + SSE 客户端，强制 `store: false`、`include: ["reasoning.encrypted_content"]`、6 档 `reasoning_effort`、Base64-only 多模态校验，严禁上游 WS、`previous_response_id` 与专有 compact 端点。
- Codex 6 步 Agent Loop 与 Temporal 外壳（`core/agent`、`adapter/postgres/agent_repo.go`、`delivery/temporal`、`adapter/temporal`）：完成 6 步循环、`send_message` 非流式原子工具、`timeline_read` 工具、80%（217.6k）自研同步 Compact、500 步软提醒与硬停兜底、跨模型无条件回传加密思维链、`tool_calls` & `system_reminders` 一等公民入库，以及单助手 `AssistantLoopWorkflow`。
- 编写单元测试（账户/邀请码、OpenAI SSE 与约束校验、Codex 6 步循环/80% Compact/500 步策略/跨模型加密思维链回传/Temporal Workflow 测试），同步更新 `docs/api/` 并按功能原子提交。

#### 本轮改动
- 账户与邀请码：`internal/core/account/{types,ports,service,service_test}.go`、`internal/adapter/postgres/account_repo.go`、`internal/adapter/redis/realtime.go`、`internal/delivery/httpapi/{errors,middleware,account}.go`。完成原子邀请码核销注册、Argon2id 密码校验、JWT + Refresh Token 轮换、30s 一次性 WS Ticket、RBAC 及管理端邀请码/用户接口。
- 助手时间线与客户端 WS：`internal/core/chat/{types,ports,service,service_test}.go`、`internal/adapter/postgres/chat_repo.go`、`internal/delivery/httpapi/chat.go`、`internal/delivery/ws/hub.go`。实现原子 `seq`、`client_msg_id` 幂等、双向分页、已读水位、`/sync/bootstrap` & `/sync/delta` 与 Redis Pub/Sub 实时推送。
- OpenAI Responses API：`internal/adapter/openai/{client,client_test}.go`。纯 HTTP POST + SSE、`store: false`、`include: ["reasoning.encrypted_content"]`、6 档推理强度校验、Base64-only 多模态强校验，彻底禁止上游 WS、`previous_response_id` 与专有 compact 端点。
- Codex 6 步 Agent Loop & Temporal 外壳：`internal/core/agent/{types,ports,loop_signals,context,reminder,compact,runner,persist,loop,loop_test}.go`、`internal/core/agent/tools/{send_message,timeline}.go`、`internal/core/memory/working/types.go`、`internal/adapter/postgres/agent_repo.go`、`internal/delivery/temporal/{signals,activities,loop_workflow,loop_workflow_test}.go`、`internal/adapter/temporal/dispatcher.go`、`internal/delivery/httpapi/{agent,routes}.go` 及 `internal/app/{wire_api,wire_worker}.go`。
- 契约同步：更新 `docs/api/openapi.yaml` 覆盖全部 M1 用户与管理接口。
- 验证结果：`go build ./...` 与 `go test -v -race ./...` 全部通过（含 `core/arch_test.go`、`core/account`、`core/chat`、`adapter/openai`、`core/agent`、`delivery/temporal`、`delivery/httpapi`）。

#### 距离架构设计提案的差距
- 工作记忆实现（`core/memory/working` 完整服务/仓储/API）、异步 Memory Curator Agent、Tavily Search 工具与 Review Agent 审核实现尚未接线（M2 阶段实现）。
- RustFS 媒体上传/缩略图/Base64 水合服务、定时任务 REST/工具暴露与 Expo Push 离线通知尚未接线（M3 阶段实现）。
- 多用户 MCP Client、Admin 完整看板（`/admin/overview`、模板 CRUD、运行与审核审计、全局设置）与 Temporal `WorkflowReplayer` 回归测试尚未完成（M4 阶段实现）。
