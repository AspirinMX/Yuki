# M2 阶段 Todo 提案：工作记忆（分段+条目）+ Curator Agent + Tavily Search + 审核 Agent

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：补齐分段条目式工作记忆（`core/memory/working`）及仅 Delta 广播机制、异步 Memory Curator Agent、Tavily 实时联网工具（验证流式并发工具执行），以及替代 HITL 的高风险工具 Review Agent。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 分段条目式工作记忆 (`core/memory/working`)
- [x] 实现助手创建时默认初始化基础记忆段（`user_profile`、`preferences`、`active_goals`、`constraints`）
- [x] 实现分段（`working_memory_sections`）与条目（`working_memory_entries`）完整 CRUD，所有写操作在事务内递增 `assistants.working_memory_rev` 并写入 `working_memory_changelog`
- [x] 实现 Delta 查询与渲染器（仅查询 `rev > last_injected_working_rev` 且跳过主 Agent 上一步自行写入的条目以防回声），接入 Step 2 `<system-reminder type="working-memory-delta">`
- [x] 联动 Step 3 Compact：重建新 Epoch 时将当前活跃工作记忆快照锚定进 `context_checkpoints`，推进 `baseline_working_rev`
- [x] 开放用户端工作记忆管理 REST API（`/assistants/{id}/working-memory`、分段/条目增删改、`/changelog`），变更时通过 Redis Pub/Sub 广播 `working_memory.changed`

### 2. 工作记忆工具与异步 Memory Curator Agent (`core/agent`)
- [x] 注册主 Agent 与 Curator 共用的工作记忆工具集：`working_memory_create_section`、`working_memory_add_entry`、`working_memory_update_entry`、`working_memory_delete_entry`、`working_memory_read_all`
- [x] 实现异步 **Memory Curator Agent**（`core/agent/curator.go`）：主 Agent 本轮结束后异步读取本轮新增交互与当前工作记忆大纲，通过标准工具提炼/更新/清理过时条目
- [x] 编写单测验证：工作记忆无变化时 Step 2 零注入；有变化时仅增量广播且历史前缀保持逐字节不变（保 Prompt Cache 命中率）

### 3. Tavily Search 联网能力 (`adapter/tavily` + `core/agent/tools/tavily.go`)
- [x] 实现 Tavily HTTP 客户端（`POST /search` 与 `POST /extract`），支持 `search_depth`、`topic`、`time_range`、`max_results`、`include_domains`、`exclude_domains`、`include_images`
- [x] 接入 Redis 10 分钟查询结果缓存（`cache:tavily:{sha256}`）与结果文本结构化裁剪（防 L0 膨胀）
- [x] 注册 `web_search` 与 `web_extract` 工具（风险级别 `safe`），验证单步 SSE 并发触发多次搜索时的流式并发执行与来源元数据落库

### 4. 审核 Agent (`core/agent/reviewer.go`)
- [x] 建立工具风险分级策略（`safe` / `review_required`）并在工具流式调度前接入 Review Agent 中间层
- [x] 实现轻量 Review Agent（支持独立配置模型与推理档位，结构化输出 `{allow, reason}`，输入含用户意图 + 工具名 + 参数）
- [x] 审核放行则正常执行；拦截则不执行并返回 `{"status":"blocked_by_reviewer","reason":"..."}` 给主 Agent 自主调整
- [x] 将 `review_decision` 与 `review_reason` 完整写入 `tool_calls` 表，并通过 WS 推送 `run.tool.reviewed` 事件
- [x] 同步更新 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`

---

## 二、阶段验收标准

1. 主 Agent、Curator Agent 与用户通过 API 修改工作记忆条目后，均能精准递增 `working_memory_rev`；下一轮请求日志确认仅末尾追加增量 `<system-reminder>`，绝不重复全量塞入工作记忆。
2. 连续多轮对话验证 OpenAI 返回的 `cached_tokens` 命中率稳定维持高位。
3. 提问实时资讯时，模型可并发发起多次 Tavily `web_search` 并结合 `web_extract` 返回整理后的多条简短回复；重复相同查询命中 Redis 缓存。
4. 触发标记为 `review_required` 的测试工具时，Review Agent 正常放行/拦截，拦截原因回流给主 Agent 且 `tool_calls` 表完整记录审核日志。

---

## 三、开发轮次记录（Round Logs）

### Round 1 (2026-12-02)

#### 本轮计划
- 分段条目式工作记忆（`core/memory/working/{ports,service,service_test}.go`、`adapter/postgres/working_repo.go`、`delivery/httpapi/working_memory.go`）：实现默认分段初始化、分段与条目 CRUD、事务递增 `working_memory_rev` 与 `working_memory_changelog`、仅 Delta 渲染（防主 Agent 回声）、`working_memory.changed` 实时广播及用户端 REST API。
- 工作记忆工具与异步 Memory Curator Agent（`core/agent/tools/working_memory.go`、`core/agent/curator.go`）：实现 5 个工作记忆工具与异步整理 Agent，接线至 `wire_api.go` 与 `wire_worker.go`。
- Tavily Search（`adapter/tavily/{client,client_test}.go`、`core/agent/tools/tavily.go`）：实现 `web_search` 与 `web_extract`、Redis 10 分钟结果缓存与结构化文本裁剪。
- 审核 Agent（`core/agent/reviewer.go`、`core/agent/m2_test.go`）：实现高风险工具内联自动评审（放行/拦截回流并记录 `tool_calls.review_decision/review_reason`），补充全套 M2 单元测试，同步更新 `docs/api/openapi.yaml` 并原子提交。

#### 本轮改动
- 分段条目式工作记忆：新增 `internal/core/memory/working/{ports,service,service_test}.go`、`internal/adapter/postgres/working_repo.go`、`internal/core/agent/tools/working_memory.go`、`internal/delivery/httpapi/working_memory.go`。实现默认 4 分段初始化、事务递增 `working_memory_rev` 与变更日志、防主 Agent 自写回声的增量 Delta 广播、`working_memory.changed` 实时事件与完整 REST API。
- Tavily Search：新增 `internal/adapter/tavily/{client,client_test}.go` 与 `internal/core/agent/tools/tavily.go`，实现 `web_search` 与 `web_extract`、Redis 10m 查询缓存与内容长度裁剪。
- 审核与整理子代理：新增 `internal/core/agent/{reviewer,curator,m2_test}.go`，实现高风险工具 Review Agent 自动评审拦截与异步 Memory Curator Agent，并将 M2 能力全部接线至 `wire_api.go`、`wire_worker.go` 与 `routes.go`；同步更新 `docs/api/openapi.yaml`。
- 验证结果：`go build ./...` 与 `go test -race ./...` 全量通过（含 `core/memory/working`、`adapter/tavily`、`core/agent` 与 `core/arch_test.go`）。

#### 距离架构设计提案的差距
- RustFS 媒体上传/缩略图/Base64 水合服务、定时任务 REST 与工具、Expo Push 离线通知尚未接线（M3 阶段实现）。
- 多用户 MCP Client、Admin 完整大盘/模板/运行审计/全局配置接口及 Temporal `WorkflowReplayer` 回归测试尚未完成（M4 阶段实现）。
