# M1 阶段 Todo 提案：邀请码多用户 + 类 Telegram 实时通信 + Codex 6 步 Agent Loop

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：完成从“邀请码注册登录 → 创建助手 → 类 Telegram 多端聊天 → Codex 6 步 Agent Loop 调用 `gpt-6.2-astra` → 非流式原子 `send_message` 回复 → 80% 自研 Compact 与 500 步软提醒/硬停”的全链路闭环。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 多用户账户与邀请码准入 (`core/account`)
- [ ] 实现邀请码管理与原子核销逻辑（`invite_codes` + `invite_redemptions`，防并发超领）
- [ ] 实现用户注册（必填有效 `invite_code`）、密码哈希（Argon2id）、登录、JWT Access Token + Refresh Token 轮换与登出
- [ ] 实现 RBAC 中间件（`user` / `admin`）与多端设备会话管理（`user_sessions`）
- [ ] 实现 30 秒一次性 WebSocket 握手票据（`POST /api/v1/auth/ws-ticket`，存 Redis）
- [ ] 实现管理端基础接口：`/api/v1/admin/invite-codes`（创建/批量生成/禁用/查核销）与 `/api/v1/admin/users`（列表/启停/改角色）

### 2. 助手管理与类 Telegram 消息时间线 (`core/chat` + `delivery/ws` + `adapter/redis`)
- [ ] 实现助手 CRUD（自动初始化默认模型配置：272k/128k、80% 压缩比、`reasoning_effort`、500+50 步策略）与手动上下文重置（`POST /assistants/{id}/context/reset`）
- [ ] 实现消息时间线服务：事务原子递增 `assistants.last_seq`、`client_msg_id` 幂等去重、双向游标分页（`before_seq`/`after_seq`）、已读水位（`POST /assistants/{id}/read`）
- [ ] 实现多端同步接口：`GET /api/v1/sync/bootstrap` 与 `GET /api/v1/sync/delta`
- [ ] 实现客户端 WebSocket 网关（`delivery/ws` + `coder/websocket`）与 Redis Pub/Sub 按 `user_id` 广播：推送 `message.created`、`assistant.status`（`idle`/`typing`/`running_tool`/`compacting`）、`assistant.unread_updated`

### 3. OpenAI Responses API 适配器 (`adapter/openai`)
- [ ] 实现纯 HTTP POST + SSE 客户端对接 `POST /v1/responses`（`gpt-6.2-astra`，严禁上游 WebSocket、严禁 `previous_response_id`、严禁调用专有 compact 端点）
- [ ] 强校验 6 档推理强度枚举（`none` / `low` / `medium` / `high` / `xhigh` / `max`）与输出上限（≤ 128k）
- [ ] 请求固定携带 `store: false`、`include: ["reasoning.encrypted_content"]` 与 `prompt_cache_key`
- [ ] 完整解析 SSE 事件并产出 `reasoning`（含 `encrypted_content`、`summary`、`id`）、`function_call`（`output_item.done` 即刻产出回调）、`assistant_message` 与精确 `usage`

### 4. Codex 6 步 Agent Loop 与 Temporal 外壳 (`core/agent` + `delivery/temporal`)
- [ ] Step 1 (`context.go`)：组装不可变 `instructions`（内置人类多次短消息与 `send_message` 强约束）+ `context_checkpoints` + `context_items`，**无条件原样回传所有加密思维链（跨模型不丢弃）**
- [ ] Step 2 (`reminder.go`)：构建 `<system-reminder>`（当前时间/时区、运行中新到用户消息、超 500 步软提醒）
- [ ] Step 3 (`compact.go`)：判定估算输入 ≥ 272k × 80%（217.6k）时，自主发普通 Responses 请求完成同步 Compact，写入 `context_checkpoints(epoch + 1)` 保留近期完整轮次与工具配对；补齐手动 Compact API
- [ ] Step 4–5 (`runner.go`)：消费上游 HTTP SSE 维持 `typing` 状态与 Temporal Heartbeat，收到完整 `function_call` 立即并发执行工具
- [ ] 内置非流式原子 `send_message` 工具（`tools/send_message.go`）与 `timeline_read` 工具：原子落库 `messages` 并广播 `message.created`（原始 `output_text` 仅内部落库不推给用户）
- [ ] Step 6 (`persist.go`)：单事务全量落库 `system_reminders`、`tool_calls`、`context_items` 与 `agent_runs` Token/步数统计
- [ ] 步数收敛策略：无硬上限；超 `500` 步注入提醒，再经 `50` 步未结束则强制停止并写入系统提示消息
- [ ] 薄层 Temporal 外壳（`delivery/temporal` + `adapter/temporal`）：`AssistantLoopWorkflow`（ID: `assistant-loop:{uid}:{aid}`），实现空闲防抖合并（如 800ms）、运行中收件箱排队（下步 Step 2 注入）、`SigCancel` 取消、`ContinueAsNew` 与 15m 空闲休眠
- [ ] 实现运行追踪接口：`GET /assistants/{id}/runs`、`GET /runs/{run_id}/trace`（返回完整 `tool_calls` 与 `system_reminders`）、`POST /runs/{run_id}/cancel`
- [ ] 同步更新 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`

---

## 二、阶段验收标准

1. 未带有效邀请码无法注册；用管理员生成的邀请码注册两个用户，互相无法访问对方的助手、消息与 WS 事件。
2. 同一账号两端同时在线，发消息实时同步；连发 3 条消息空闲时防抖合并触发，运行中插话在下一轮 Step 2 的 `<system-reminder>` 中被模型自然感知。
3. 模型仅通过 `send_message` 工具产出多条简短完整气泡，不出现半成品流式草稿；原始 `output_text` 不泄露到聊天列表。
4. 切换助手模型后抓包/单测验证历史 `reasoning.encrypted_content` 仍原样回传。
5. 调低测试配置阈值可验证 80% 自研 Compact、500 步软提醒与硬停兜底均按预期触发，且每次 `tool_calls` 与 `system_reminders` 均可从 PG 完整查询。

---

## 三、开发轮次记录（Round Logs）

<!-- 按 AGENTS.md 规范记录每一轮的「本轮计划」「本轮改动」「距离架构设计提案的差距」 -->
