# Yuki 后端架构与 API 规范

> **仓库形态**：Monorepo（`backend/` Go 1.27.4 `github.com/AspirinMX/yuki` · `frontend/app/` Expo iOS/Android/Web · `frontend/admin/` Next.js 16 管理后台）  
> **核心技术栈**：Go · PostgreSQL 17 · Redis 7 · Temporal · RustFS (S3) · OpenAI Responses API (`gpt-6.2-astra`) · Tavily Search  
> **核心范式**：**多用户（开放注册 + credit 账本）**、按 **助手（Assistant）** 组织的类 Telegram 聊天式 Agent 系统；采用 **Codex 风格统一 6 步 Agent Loop**，用户消息通过非流式原子 **`send_message` 工具调用** 分多次简短发出，全量持久化工具调用、`system_reminder` 与加密思维链；后端采用清晰的 **四层依赖倒置架构（`app` / `delivery` / `core` / `adapter`）**，记忆模块直接以具体语义命名（`core` / `episodic` / `summary`），模型上下文直接归属 `core/agent`；L3 采用 **epoch 摘要 + 两阶段上下文召回**，不再使用文档 chunk RAG。

---

## 一、核心范式与强约束红线

### 1.1 上下文与记忆模块语义边界

模型上下文（概念上的 L0）本质上就是**单次发给模型的有序消息/Item 列表**，直接由 `core/agent` 组装与压缩，不再强行套壳为记忆子包；`core/memory/` 仅承载真正的持久化记忆子系统：

| 概念层级 | 工程职责与语义名 | Go 包路径 | 核心数据库表 |
| :--- | :--- | :--- | :--- |
| **L0（模型上下文）** | **请求上下文列表**（归属 Agent Loop） | `internal/core/agent`（`context.go` / `compact.go`） | `context_items`、`context_checkpoints` |
| **L1（核心记忆）** | **Core Memory**（分段+条目，变更经 reminder 广播） | `internal/core/memory/core` | `core_memory_sections`、`core_memory_entries`、`core_memory_changelog` |
| **L2（情景记忆）** | **Episodic Memory**（提炼事实/事件，混合检索） | `internal/core/memory/episodic` | `episodic_memories` |
| **L3（Epoch 摘要与上下文召回）** | **Epoch Summary + Two-stage Recall**（已关闭 epoch 的工作日志；第一层 summary 检索，第二层按 epoch 细搜原始 context） | `internal/core/memory/summary` | `context_summaries`、`context_summary_chunks`、`context_items`（第二层） |

> **L3 语义变更（2026-12）**：L3 不再是「历史聊天 + 文档切片」的归档知识库，而是**按 epoch 组织的会话记忆**。`archive_documents` / `archive_chunks` / `archive_search` 已删除；L3 只保留 `summary`（描述这个 epoch 干了什么）与 `context`（该 epoch 的原始 items，按 epoch 细搜）。

### 1.2 上游 OpenAI Responses API 与执行红线（Hard Invariants）

| # | 强约束项 | 明确规范 |
| :--- | :--- | :--- |
| **1** | **模型容量规格** | `gpt-6.2-astra` 最大输入 **1M tokens（1,000,000）**，最大输出 **128k tokens（128,000）**；默认 **80% Compact 阈值 = 800,000 tokens** |
| **2** | **推理强度枚举** | OpenAI 全系列模型统一支持 6 档：`none` · `low` · `medium` · `high` · `xhigh` · `max` |
| **3** | **多模态输入编码** | 从 RustFS 读取图片并生成视觉副本，以 **Base64 Data URI**（`data:image/jpeg;base64,...`）作为 `input_image` 送入上游。其他附件提供 `asset_id` 供沙箱导入原件 |
| **4** | **禁止使用的上游特性** | **禁止调用** OpenAI 专有 `compact` 端点（Compact 由后端自主发普通 Responses 请求完成）；**禁止使用** 上游 WebSocket 模式（仅走标准 HTTP POST + SSE `stream: true`）；**禁止使用** `previous_response_id`（始终 `store: false` + 显式 `input` + `prompt_cache_key`） |
| **5** | **加密思维链无条件回传** | 请求固定携带 `include: ["reasoning.encrypted_content"]`，完整落库 `reasoning` 项；回放上下文窗口时**无论是否切换过模型，均无条件原样回传所有加密思维链** |
| **6** | **非流式原子 `send_message`** | 给用户发消息**必须通过 `send_message` 工具调用完成**（不做工具参数流式吐字，杜绝中途失败产生残缺气泡）；系统提示词引导模型像真人在 Telegram 聊天一样分多次发简短消息，原始 `output_text` 仅内部落库不推给用户 |
| **7** | **全量审计落库** | 每一次 **工具调用（`tool_calls`）** 与每一次 **`system_reminder`（`system_reminders`）** 均作为一等公民结构化落库 PostgreSQL，并与 `context_items` 关联 |
| **8** | **Compact 与 Summary 分离** | Compact 只服务下一个 epoch 的交接，允许丢弃过程细节但必须保留约束、决策与完成态影响；L3 Summary 由独立 summary Temporal worker（独立 task queue，可与主 worker 同进程）在 epoch 关闭后异步生成，描述该 epoch 干了什么，**不得从 compact summary 派生**，必须读原始 `context_items`。 |
| **9** | **L3 两阶段与 epoch 边界** | 第一层 `memory_summary_search` 定位 epoch；第二层 `memory_detail_search` 必须带 `epoch`，且只搜该 epoch 内的 items。当前 `current_epoch` 不入 L3；`reasoning` 的可读 `summary` 进入 summary 输入，但 `reasoning` **永不进入搜索索引**。 |

---

## 二、后端四层架构与仓库目录设计

### 2.1 分层原则与依赖方向（Clean / Hexagonal Modular Monolith）

摒弃扁平堆砌的包结构，将 `backend/internal/` 严格划分为 4 个职责单一的层次，并遵守**单向依赖铁律（无循环依赖）**：

```mermaid
flowchart TB
    CMD["cmd/api · cmd/worker · cmd/pipeline · cmd/migrate (进程入口)"]
    APP["internal/app (装配层 Composition Root: 配置与依赖注入接线)"]

    subgraph CoreBoundary["核心业务与边界"]
        DEL["internal/delivery (接入层 Inbound)\nhttpapi · ws · temporal"]
        CORE["internal/core (核心业务层 Domain & Services)\naccount · chat · media · memory/{core,episodic,summary} · agent"]
        ADP["internal/adapter (基础设施适配层 Outbound)\npostgres · redis · rustfs · openai · tavily · temporal · push · telemetry · elasticsearch"]
    end

    CMD --> APP
    APP --> DEL
    APP --> CORE
    APP --> ADP
    DEL --> CORE
    ADP --> CORE
```

- **`internal/core`（零基础设施依赖）**：承载全部领域模型、核心业务规则与端口接口（Repository / LLMClient / ObjectStore / EventBus / LoopDispatcher），**严禁引入** `pgx`、`go-redis`、`gin`、`temporal-sdk` 或 `aws-sdk`。内部同样遵循无环分层：
  - 基础域（互不依赖）：`account`、`chat`、`media`、`memory/core`
  - 编排域：`agent`（直接负责上下文列表组装/压缩，并组合基础域运行 6 步 Codex 循环、审核 Agent 与记忆整理 Agent）
- **`internal/delivery`（入站适配层）**：只做 HTTP 路由/鉴权/参数校验（`httpapi`）、客户端 WebSocket 推送（`ws`）以及 Temporal Workflow 外壳与信号收件箱（`temporal`），调用 `core` 完成业务。
- **`internal/adapter`（出站适配层）**：实现 `core` 定义的外部端口接口（Postgres、Redis、RustFS、OpenAI HTTP SSE、Tavily、Temporal Client、Expo Push），绝不反过来依赖 `delivery`。
- **`internal/app`（装配层）**：唯一同时知晓 `delivery`、`core`、`adapter` 的位置，负责加载配置并分别组装 `cmd/api`、`cmd/worker`、`cmd/pipeline` 依赖树。

### 2.2 对齐 Monorepo 的完整目录树

```text
yuki/
├── AGENTS.md                        # Coding Agent 执行规范与上下文指针
├── CLAUDE.md                        # 指向 AGENTS.md
├── CONTRIBUTING.md                  # 参与开发流程与多行原子化提交规范
├── docker-compose.yaml              # Postgres 17 (pgvector) + Redis 7 + Temporal(+UI) + RustFS
├── .env.example                     # OpenAI / Tavily / RustFS / PG / Redis / Temporal / JWT / 初始 Admin
├── infra/
│   ├── postgres/init.sql            # 启用 pg_trgm（预留 vector）
│   └── temporal/                    # Temporal 初始化配置
├── docs/
│   ├── backend-architecture.md      # 后端架构与 API 规范（本文档）
│   ├── api/                         # REST API 与 WebSocket 事件契约
│   │   ├── openapi.yaml             # User + Admin REST OpenAPI 契约
│   │   └── ws-events.yaml           # Client WebSocket 事件协议
│   ├── admin/frontend-guidelines.md # 管理后台设计规范
│   ├── app/design-and-guidelines.md # 客户端产品与设计规范
│   └── e2b-sandbox-rearchitecture.md # E2B 桌面沙箱重构计划
└── backend/
    ├── go.mod                       # module github.com/AspirinMX/yuki (go 1.27.4)
    ├── cmd/
    │   ├── api/main.go              # HTTP REST + Admin API + Client WS Hub
    │   ├── worker/main.go           # agent Temporal Worker + L3 summary Temporal Worker（同进程、独立 queue）
    │   ├── pipeline/main.go         # memory indexer + audit sink（两个 Kafka consumer）
    │   └── migrate/main.go          # goose 数据库迁移 CLI
    ├── migrations/                  # goose SQL 迁移脚本（PostgreSQL Schema 演进）
    ├── pkg/                         # 零业务依赖通用基础包（id UUIDv7 / pagination / tokens / redact）
    └── internal/
        ├── app/                     # 【装配层】配置解析、校验与各进程依赖接线
        │   ├── config.go            # 含 1M/128k、6 档推理强度枚举校验
        │   ├── wire_api.go / wire_worker.go / wire_summarizer.go
        │   ├── run_indexer.go / run_audit.go
        │   └── pipeline.go          # indexer + audit consumer 并发编排
        │
        ├── delivery/                # 【接入层 Inbound】
        │   ├── httpapi/             # Gin 路由、Auth/RBAC 中间件、User/Admin/Media Handlers
        │   ├── ws/                  # coder/websocket 客户端网关（面向 frontend/app）
        │   └── temporal/            # 薄层 Temporal Workflow（AssistantLoopWorkflow 信号收件箱 + Schedules）
        │
        ├── core/                    # 【核心业务层 Domain & Application】
        │   ├── account/             # 用户、开放注册、多端会话/JWT/WS Ticket、RBAC、Expo Push Token、系统配置
        │   ├── chat/                # 助手实体、模板、类 Telegram 时间线（seq/幂等/分页/已读/同步）、定时任务管理
        │   ├── media/               # 媒体资产、预签名分片上传、视觉副本与 Base64 水合
        │   ├── memory/              # 记忆子系统（仅持久化记忆，上下文列表归属 agent）
        │   │   ├── core/            # L1 核心记忆（分段+条目、版本号变更日志、Delta 渲染）
        │   │   ├── episodic/        # L2 情景记忆（原子事实，混合检索）
        │   │   └── summary/         # L3 epoch 摘要、Markdown 切片与两阶段召回（替代 archive）
        │   └── agent/               # Codex 风格 6 步 Agent Loop 核心引擎
        │       ├── loop.go          # 循环状态机、500 步软提醒与硬停兜底
        │       ├── context.go       # Step 1: 组装发给模型的上下文列表（含加密思维链全量回传 + Base64 水合）
        │       ├── reminder.go      # Step 2: <system-reminder> 构建与入库实体
        │       ├── compact.go       # Step 3: 80%（800k）阈值检测 + 自研 Responses API Compact
        │       ├── runner.go        # Step 4-5: HTTP SSE 消费 + 并发流式工具执行
        │       ├── persist.go       # Step 6: 事务落库 system_reminders / tool_calls / context_items
        │       ├── reviewer.go      # Review Agent（高风险工具自动审核）
        │       ├── curator.go       # Memory Curator Agent（异步整理 L1/L2，不处理 L3）
        │       └── tools/           # 工具注册表与具体工具
        │           ├── send_message.go    # 非流式原子向用户发消息工具
        │           ├── core_memory.go  # 核心记忆分段/条目工具集
        │           ├── tavily.go          # Tavily web_search / web_extract
        │           ├── schedule.go        # 助手自主定时任务工具
        │           ├── timeline.go        # 历史聊天回看工具
        │           ├── memory_recall.go    # L3 两阶段检索：memory_summary_search / memory_detail_search
        │           └── mcp.go             # MCP 外部工具桥接
        │
        └── adapter/                 # 【基础设施适配层 Outbound】
            ├── postgres/            # pgx/v5 + sqlc（Repository 实现与查询 SQL）
            ├── redis/               # Pub/Sub 广播、正在输入状态灯、WS Ticket、Tavily/媒体热缓存
            ├── rustfs/              # S3 Path-Style 对象存储客户端（aws-sdk-go-v2/service/s3）
            ├── openai/              # OpenAI Responses API HTTP SSE 客户端（禁 WS / 禁 compact 端点 / 禁 previous_response_id）
            ├── elasticsearch/       # L2/L3 检索索引（BM25 + kNN；summary chunks / context items）
            ├── kafka/               # Outbox CDC 消费与批量索引写入（memory/audit/risk）
            ├── tavily/              # Tavily HTTP 客户端
            ├── temporal/            # Temporal Client 出站适配器（SignalWithStart / Cancel / Schedule CRUD）
            ├── push/                # Expo Push 通知适配器
            └── telemetry/           # slog + OpenTelemetry
```

### 2.3 运行时进程拓扑

| 进程 | 组成 | 说明 |
| :--- | :--- | :--- |
| `cmd/api` | HTTP / Admin / WS / noVNC Gateway | 请求路径；不承载长任务。 |
| `cmd/worker` | `yuki-agent-queue` + `yuki-summary-queue` | Agent Loop、Curator、Schedules、Sweeps；L3 summary 仍异步，独立 queue 与并发限制。 |
| `cmd/pipeline` | memory indexer + audit sink | 两个 Kafka consumer，分别保留 `yuki-memory-indexer` 与 `yuki-audit-sink` consumer group。 |
| `cmd/migrate` | goose + bootstrap admin | 一次性 Job。 |
| `js-worker` | Rust + deno_core + `runsc` | 独立语言/安全边界，不合并。 |

---

## 三、核心机制：Codex 风格 6 步 Agent Loop

用户消息和待派发通知在同一个 PostgreSQL 事务中写入。Worker 领取通知，等待 Temporal 接受信号后删除记录。超时或进程退出后，未确认的通知会重新派发。Agent 按消息序号读取触发消息，跳过已经持久化到上下文的消息。

### 3.1 循环流程图

```mermaid
flowchart TD
    Trigger["触发信号进入 Signal 收件箱\n(新用户消息 / 定时任务到期)"] --> CheckIdle{"Agent 当前状态?"}
    CheckIdle -->|"空闲 (Idle)"| Debounce["用户消息防抖合并 (如 800ms)\n定时任务立即跳过防抖"]
    CheckIdle -->|"执行中 (Running)"| Enqueue["暂存到收件箱\n(不打断当前 step，下一轮 Step 2 注入)"]
    Debounce --> S1

    subgraph Loop["Codex-Style Agent Loop (单次循环)"]
        S1["1. 组装上下文 (core/agent/context.go)\n不可变 instructions + Epoch Summary + context_items\n(无条件回传加密思维链 + 媒体 Base64 水合)"]
        S2["2. 注入提示词 (Build system-reminder)\n时间 / 到期定时任务 / 新到用户消息 / Core Memory 增量变更 / 超 500 步提醒"]
        S3{"3. 上下文 >= 1M * 80% (800k)?"}
        S3C["3a. 自研同步 Compact（live prompt 交接）\n发普通 Responses 请求生成新 Epoch Summary\n保留近期完整轮次 + 锚定核心记忆基线\n(≠ L3 summary；L3 由独立 summary queue 异步生成)"]
        S4["4. 请求上游 LLM\nPOST /v1/responses (HTTP SSE, store=false,\ninclude=reasoning.encrypted_content, prompt_cache_key)"]
        S5["5. 流式响应 & 流式并发执行工具\n上游走 SSE 保持状态灯与心跳; 收到完整 function_call 立即并发执行\n(send_message 非流式原子发完整气泡; 高风险先过 Review Agent)"]
        S6["6. 持久化落库\n事务落库 system_reminders / tool_calls / context_items (含加密思维链)\n/ Token 统计"]

        S1 --> S2 --> S3
        S3 -->|Yes| S3C --> S4
        S3 -->|No| S4
        S4 --> S5 --> S6
    end

    S6 --> NextCheck{"循环判定"}
    NextCheck -->|"达到软提醒后硬停阈值 (500 + N 步)"| ForceStop["强制停止并写入系统提示消息给用户"]
    NextCheck -->|"本轮有 tool_calls\n或收件箱有新消息/到期定时任务"| S1
    NextCheck -->|"无 tool_calls 且收件箱为空"| Finish["本轮结束 -> 异步 Memory Curator (L1/L2)\n进入空闲等待 (15m 无信号休眠)"]
    Finish --> EpochClose["epoch 关闭时 (compact/reset)\nsummary Temporal worker 异步生成 L3 summary\n当前 epoch 不入 L3"]
```

### 3.2 每一步的关键工程规范

1. **Step 1：组装上下文窗口 (`core/agent/context.go`)**
   - 加载不可变 `instructions`（明确约束：① 仅通过 `send_message` 工具与用户通信，普通文本输出用户不可见；② 像真人在 Telegram 聊天一样**分多次发送简短自然的消息**，不要攒到最后一次输出长篇大论）。
   - 加载当前 `epoch` 的 `context_checkpoints` 与按 `id ASC` 排序的 `context_items`：
     - **加密思维链无条件回传**：所有 `item_type = 'reasoning'`（完整含 `encrypted_content`、`summary`、`id`）原样放回 `input`，**即便助手中途切换过模型也不得剥离**。
     - **多模态 Base64 水合（禁传 URL）**：数据库仅存 `media_asset_id`、`mime_type`、`filename`，组装请求时提供附件编号、文件名和 MIME 类型。图片经 `core/media` 读取 RustFS 中的视觉副本（辅以 Redis 短时缓存），编码为 `data:image/jpeg;base64,...` 填入 `input_image`。
2. **Step 2：注入提示词 `<system-reminder>` (`core/agent/reminder.go`)**
   - 按需汇总：当前时间与用户时区、到期定时任务、运行中新到用户消息、`memory/core` 未见增量变更（`rev > last_injected_core_rev` 且过滤本 Agent 上步自行写入防回声）、以及超过 **500 步**（可配置）时的策略切换/坦诚认输提醒。
3. **Step 3：80% 阈值判定与自研同步 Compact (`core/agent/compact.go`)**
   - 唯一容量硬约束：当估算输入 Token 达到 `1,000,000 * 0.80 = 800,000`（可配置）时，**不调用 OpenAI 专有 compact 端点**，自主发一次常规 `POST /v1/responses` 请求总结较早轮次（保留最近 `K` 轮完整交互及配对 `function_call`/`function_call_output`/`reasoning`），写入新 `context_checkpoints(epoch + 1)` 并锚定当前核心记忆基线，然后重新组装上下文。
   - **Compact ≠ L3 Summary**：Compact 是同步的 live prompt 交接单，允许丢弃已完成过程细节（但保留约束、决策、完成态影响）；L3 Summary 是由 summary Temporal worker 在 epoch 关闭后异步生成的「这个 epoch 干了什么」工作日志，必须从原始 `context_items` 读取（含可读的 `reasoning.summary`），不得从 compact summary 派生。
4. **Step 4 & Step 5：请求上游 LLM + 流式响应与并发流式工具执行 (`core/agent/runner.go`)**
   - 严格通过 `adapter/openai` 发起 **HTTP POST + SSE**（`store: false`，禁用上游 WS 与 `previous_response_id`，`max_output_tokens <= 128000`，`reasoning.effort` 校验 6 档枚举：`none|low|medium|high|xhigh|max`，携带 `include: ["reasoning.encrypted_content"]` 与 `prompt_cache_key`）。
   - 消费 SSE 流维持 `assistant.status = typing` 状态灯与 Temporal Heartbeat。关闭 PTC 时，每当 `response.output_item.done` 产出完整 `function_call` 即并发派发执行。
     - **`send_message`（非流式原子发送）**：收到完整参数立即原子分配 `seq` 落库 `messages`，通过 Redis Pub/Sub 推送完整气泡 `message.created` 并对离线移动端发 Expo Push；单步内多次短 `send_message` 逐条秒发，呈现人类连发节奏且零残缺风险。
     - **`safe` 工具**：核心记忆工具、Tavily `web_search` / `web_extract`、定时任务工具、历史时间线读取直接并发执行。
     - **`review_required` 高风险工具**（如外部写操作 MCP）：先经 **Review Agent (`reviewer.go`)** 判定 `{allow, reason}`，拦截则直接把拒绝原因作为 `function_call_output` 返给主 Agent 自主调整。
   - 启用 PTC 时，先把完整的模型响应、当前 Epoch 和本步上下文引用存入 `agent_program_steps`，再按顺序执行顶层工具调用。流中断时本步尚未执行工具。Temporal 重试使用已保存的响应和已完成的工具结果，避免重新生成或重复执行调用。
5. **Step 6：全量持久化 (`core/agent/persist.go`)**
   - 单事务落库 `system_reminders`、`tool_calls`（含 Review 结论、耗时、关联 `sent_message_id`）、按序 `context_items`（含加密思维链）与最新 Token 计数。
   - PTC 的顶层和子调用在执行前登记，完成后立即更新 `tool_calls`。子调用通过 `parent_tool_call_id` 和 `program_call_index` 关联脚本。仅顶层 `run_code` 生成上游 `function_call_output`。本步提交上下文时同步保存步骤结果，以便 Temporal 丢失活动回执后重试。遇到已登记且结果未知的调用时中止步骤，并在运行结束后保留 `outcome_unknown` 供排查。
   - 单轮达到软提醒阈值后进入宽限期，宽限期耗尽时写入系统提示消息并强制终止。默认在第 500 步提醒，宽限 50 步。
   - 若本步有工具调用或收件箱非空，则进入下一轮 Step 1（按需触发 Temporal `ContinueAsNew`）。否则异步触发 **Memory Curator Agent (`curator.go`)** 整理核心记忆，主循环进入空闲等待（15m 休眠退出）。

---

## 四、记忆子系统设计与工具生态

> **2026-12 记忆架构重构**：L3 从「文档 chunk RAG」改为「epoch summary + 两阶段上下文召回」。旧 archive 表、接口和工具已删除；Summary Worker 保留独立 Temporal task queue，但由 `cmd/worker` 进程托管；当前 epoch 不入 L3。旧 ES 索引可用 `cmd/pipeline --reindex --drop-legacy-archive` 显式删除。

### 4.1 核心记忆（`core/memory/core`，概念对应 L1）

- **分段 + 条目两级结构**：
  - `core_memory_sections`（默认初始化 `user_profile`、`preferences`、`active_goals`、`constraints`，支持动态扩展新段）；
  - `core_memory_entries`（段内精细条目，支持精准新增、更新与软删除）；
  - `core_memory_changelog`（按助手单调递增 `rev` 记录每一次变更）。
- **主 Agent 与 Memory Curator Agent 共用工具**：
  - `core_memory_create_section(slug, title, description)`
  - `core_memory_add_entry(section_slug, entry_key?, content)`
  - `core_memory_update_entry(entry_id, content)`
  - `core_memory_delete_entry(entry_id)`
  - `core_memory_read_all()`（按需查阅，绝不每轮全量塞入上下文）
- **仅增量广播协议**：
  - 仅在新建 Epoch（冷启动或 80% Compact）时锚定一次核心记忆基线；常规循环 Step 2 严格只查询 `rev > last_injected_core_rev` 的未见增量（跳过主 Agent 紧邻上步自行写入防回声），以 `<system-reminder type="core-memory-delta" rev="18..20">` 广播变更，无变更则不注入。

### 4.2 首期工具矩阵与 RustFS 多模态

| 工具名 | 风险级别 | 说明 |
| :--- | :--- | :--- |
| **`send_message`** | `safe` | **唯一面向用户发消息的通道（非流式原子发送）**，支持 `content`、`reply_to_seq?`、`attachment_ids?` |
| `core_memory_*` | `safe` | L1 分段与条目的增删改查，触发 `core_memory.changed` 实时更新前端面板 |
| `episodic_memory_search` | `safe` | L2 原子事实的混合检索（BM25 + 向量），不切 chunk |
| `memory_summary_search` | `safe` | **L3 第一层**：检索已关闭 epoch 的 summary，返回 `summary_id` / `epoch` / `time_range` / `summary` / `coverage` |
| `memory_detail_search` | `safe` | **L3 第二层**：必须带 `epoch`，只搜该 epoch 的原始 items（除 `reasoning` 外全部） |
| `web_search` / `web_extract` (Tavily) | `safe` | 实时联网搜索与正文提取，Redis 10m 结果缓存，结果裁剪并附来源引用 `web_sources` |
| `schedule_create` / `list` / `delete` | `safe` | 助手自主管理 Cron / 固定间隔 / 一次性提醒（映射 Temporal Schedules） |
| `timeline_read` | `safe` | 按 `seq` 回看已压缩进旧 Epoch 的历史聊天原话；L3 未覆盖最近内容时用它兜底 |
| `run_code` | `safe` | 可选的 Deno/V8 Worker。离线加载内置库，每次调用在独立子进程中执行，使用 `export default` 返回 JSON |
| **MCP 外部工具** | 写操作默认 `review_required` | 多用户隔离挂载外部 MCP Server，高风险写操作过 **Review Agent** |

> L3 工具只暴露给 Agent，不提供 App/Admin REST；`memory_detail_search` 只受 epoch scope 约束，不设 L3 调用次数上限，单次结果按 token 截断。

- **PTC（Programmatic Tool Calling）**。`AGENT_PTC_MODE=mixed` 同时提供直调和 JS 编排，`only` 只向主 Agent 暴露 `run_code`，`off` 保留原来的纯计算接口。有 Worker 时默认启用 `mixed`。Go 根据助手当步可用的工具生成参数说明和 JS `tools` 绑定，经认证的双向 gRPC 与 Rust Worker 通信。每个子调用由 Go 校验参数、权限和风险策略，与其他工具共享运行预算。显式标记为只读的调用最多四个并发，写操作按提交顺序执行。每段脚本最多调用 64 次，单次返回最多 256 KiB，累计最多 2 MiB。显式分配给助手的 MCP 工具可以通过 JS 调用，逐个执行并通过 Review Agent。沙箱 Shell 和浏览器操作使用直调。

- **RustFS 附件**（`adapter/rustfs`、`core/media`）：全量附件预签名分片直传，单文件最大 2 GiB，每个完整分片 16 MiB。原始对象存于 `users/{user_id}/media/{yyyy}/{mm}/{id}/{filename}`。API 校验 RustFS 返回的分片序号、大小和 ETag 后组装对象，再校验对象总长度并标记上传完成。上传会话有效期为 24 小时，Worker 定期取消过期会话。
- **图片和原件**：首次需要识图时，API 或 Worker 用 libvips 等比缩小并编码为独立 JPEG。宽和高均不超过 4000 像素。上下文与 `timeline_read` 都提供 `asset_id`。沙箱按该 ID 直接流式下载原始对象并校验长度。历史资产有 SHA-256 时也校验摘要。Web 直传需在 RustFS 的 `RUSTFS_CORS_ALLOWED_ORIGINS` 配置 App 的浏览器来源。公开的 RustFS 端点须保留预签名请求的 Host、路径及查询参数。

### 4.3 情景记忆（L2）与 Epoch 摘要（L3）

- **L2 情景记忆**：保留提炼后的事实与事件，支持助手独享和同一用户跨助手共享；`episodic_memory_search` 在 PostgreSQL + Elasticsearch 上做混合检索。L2 是**原子记忆**，不做 chunk 切分。
- **L3 的语义**：L3 不是文档切片知识库，而是**按 epoch 组织的会话记忆**。旧 `archive_documents` / `archive_chunks` / `archive_search` 已全部删除。
- **L3 的记忆单元是 epoch**：`compact` / `reset` 关闭当前 epoch 后，同事务写入 `context_summaries(status=pending)`，并立即向 Temporal 提交独立 workflow；`cmd/worker` 在专用 task queue `yuki-summary-queue` 上运行 activity，生成 Markdown 工作日志并切片。PostgreSQL 只保存状态与 coverage，不承担排队。
- **Worker 生命周期**：workflow ID 为 `epoch-summary:{assistant_id}:{epoch}`，重复提交幂等；activity 失败按 Temporal RetryPolicy 重试；summary runtime 内的 reconciler 周期性扫描 pending/failed/stale-processing 行并补投 workflow；`cmd/worker --backfill-summaries` 为已存在的 historical epoch 补建 pending 行。
- **Summary 输入**：该 epoch 的全部 items，包括 `user_message`、`assistant_message`、`function_call`、`function_call_output`、`system_reminder`，以及 `reasoning` 中**可读的 `summary` 文本**。`encrypted_content` 是密文，任何 worker 都无法读取，只保留 item 标记。
- **Summary 与 Compact 分离**：Compact 只服务下一个 epoch 的 live prompt 交接，可以有损（丢弃已完成过程细节，但必须保留约束、决策和完成态影响）；Summary 是历史工作日志，**不得从 compact summary 派生**，必须读原始 items。
- **异步与覆盖**：当前 `current_epoch` 不入 L3；`coverage` 暴露 `current_epoch`、`last_summarized_epoch`、`last_indexed_epoch` 与 `pending_epochs`。最近尚未关闭或仍 pending 的 epoch 用 `timeline_read` 回看。
- **两阶段工具**：
  - `memory_summary_search(query, time_from?, time_to?, limit?)`：检索已关闭 epoch 的 summary；返回 `summary_id`、`epoch`、`time_range`、summary 预览、命中 chunks 与 `coverage`；结果按 token 截断并标记 `truncated`。
  - `memory_detail_search(epoch, query, limit?, expand?)`：**必须带 epoch**，只搜该 epoch 的原始 items；不允许全局 detail 搜索或跨 epoch 搜索。detail 的调用次数不设上限；`expand=true` 回 PG 取更完整文本，单次结果仍按 token 截断。
- **索引内容（第二层 denylist）**：只排除 `reasoning`；其余 item 全部进入 `yuki_context_items_v1`，包括 `user_message` 和 `system_reminder`。`reasoning` 只进入 summary 输入，永不进入搜索索引。
- **切分**：summary 用 Markdown 结构切片并记录 `heading_path`；工具参数/结果按通用结构感知文本切分；`system_reminder` / `user_message` 用纯文本切分。
- **索引与存储**：PG 存 `context_summaries`、`context_summary_chunks`、`context_items`；ES 存 `yuki_summary_chunks_v1`（第一层，BM25 + kNN）与 `yuki_context_items_v1`（第二层，chunk 级关键词/结构化检索）。两者都按 `user_id` routing 并强制 `user_id + assistant_id` 过滤。

### 4.4 L3 两阶段检索流程

```mermaid
flowchart LR
    SEARCH["memory_summary_search(query)"] --> SUMMARY["summary chunks (ES)\n返回 summary_id / epoch / coverage"]
    SUMMARY -->|"选定 epoch"| DETAIL["memory_detail_search(epoch, query)"]
    DETAIL --> ITEMS["该 epoch 的 context items (ES)"]
    ITEMS -->|"item_id"| EXPAND["expand=true 时回 PG 取完整 search_text"]
```

- 第一层只负责「定位到哪个 epoch」，返回 summary 和高层摘要，不返回原始 item。
- 第二层只在该 epoch 的 `context_items` 内做关键词/结构化检索，返回命中片段与 item 元数据；`expand=true` 时回 PG 取完整 `search_text`。
- 没有 summary 结果的 epoch 不进入 detail；当前 epoch 一律拒绝。
- `system_reminder` 也参与第二层检索；排序按 `item_type` 加权（user/assistant 高、tool 中、reminder 低），但不排除。

### 4.5 Compact 与 L3 Summary 的边界

| 维度 | Compact | L3 Summary |
| :--- | :--- | :--- |
| 目的 | 下一个 epoch 的交接单 | 这个 epoch 干了什么 |
| 触发 | 同步，80% 阈值 / 手动 compact | 异步，epoch 关闭（compact/reset）后由 Temporal workflow 执行 |
| 输入 | 当前 epoch 上下文 | 该 epoch 原始 `context_items` |
| 输出 | 活跃目标、未完成任务、约束、决策、下一步 | 工作日志、工具/产出、错误、结果、锚点 |
| 有损性 | 可以丢过程细节；必须保留约束/决策/完成态影响 | 尽量完整；不继承 compact 的省略 |
| 存储 | `context_checkpoints` | `context_summaries` + `context_summary_chunks` |
| 模型 | compact model | 独立 summary model（低 reasoning） |

- 两者独立 prompt、独立表、独立触发；Summary Worker 不读 compact summary。
- 大 epoch（如 1M tokens）用 map-reduce：先按 token 切段生成 partial work log，再合并成一条 epoch summary。
- Summary 使用对话主语言并记录 `lang`；ES 的 `content` 同时提供 IK 主字段与 standard 英文子字段。
- 不引入 segment：epoch 是唯一记忆边界；`context_summary_chunks` 只是 summary 的切片，不是独立记忆单元。

---

## 五、核心数据库 Schema（PostgreSQL 17 · V1）

> 以下 Schema 为当前目标结构；`context_summaries`、`context_summary_chunks`、`context_items.search_text` 由 `00015_epoch_summary_l3.sql` 落地，旧 `archive_*` 表已删除。

```sql
-- 1. 账户、邀请码与多端会话 (core/account)
CREATE TABLE users (
    id              UUID PRIMARY KEY,
    email           TEXT NOT NULL UNIQUE,
    username        TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,
    display_name    TEXT NOT NULL DEFAULT '',
    avatar_asset_id UUID,
    role            TEXT NOT NULL DEFAULT 'user',    -- user | admin
    status          TEXT NOT NULL DEFAULT 'active',  -- active | suspended
    invited_by_code TEXT,
    settings        JSONB NOT NULL DEFAULT '{}',     -- timezone, locale
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invite_codes (
    id          UUID PRIMARY KEY,
    code        TEXT NOT NULL UNIQUE,
    created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    note        TEXT NOT NULL DEFAULT '',
    max_uses    INT,                                 -- NULL 表示不限次数
    used_count  INT NOT NULL DEFAULT 0,
    disabled    BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invite_redemptions (
    id             BIGSERIAL PRIMARY KEY,
    invite_code_id UUID NOT NULL REFERENCES invite_codes(id) ON DELETE CASCADE,
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    redeemed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (invite_code_id, user_id)
);

CREATE TABLE user_sessions (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id          TEXT NOT NULL,
    device_name        TEXT NOT NULL DEFAULT '',
    platform           TEXT NOT NULL,                -- ios | android | web | admin_web
    push_token         TEXT,                         -- Expo Push Token
    refresh_token_hash TEXT NOT NULL UNIQUE,
    expires_at         TIMESTAMPTZ NOT NULL,
    revoked_at         TIMESTAMPTZ,
    last_seen_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 2. 助手实体与用户可见时间线 (core/chat)
CREATE TABLE assistants (
    id                  UUID PRIMARY KEY,
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name                TEXT NOT NULL,
    avatar_asset_id     UUID,
    bio                 TEXT NOT NULL DEFAULT '',
    system_prompt       TEXT NOT NULL,
    model_name          TEXT NOT NULL DEFAULT 'gpt-6.2-astra',
    model_config        JSONB NOT NULL DEFAULT '{
        "max_input_tokens": 1000000,
        "max_output_tokens": 128000,
        "compact_ratio": 0.8,
        "reasoning_effort": "medium",
        "soft_step_warn": 500,
        "hard_step_grace": 50,
        "coalesce_ms": 800
    }',                                              -- reasoning_effort: none|low|medium|high|xhigh|max
    tool_config         JSONB NOT NULL DEFAULT '{}', -- tavily_enabled, mcp_ids, review_policy
    last_seq            BIGINT NOT NULL DEFAULT 0,
    last_read_seq       BIGINT NOT NULL DEFAULT 0,
    current_epoch       INT NOT NULL DEFAULT 1,
    core_memory_rev  BIGINT NOT NULL DEFAULT 0,
    pinned              BOOLEAN NOT NULL DEFAULT FALSE,
    archived            BOOLEAN NOT NULL DEFAULT FALSE,
    last_message_at     TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_assistants_user_order ON assistants (user_id, pinned DESC, last_message_at DESC NULLS LAST);

CREATE TABLE messages (
    id              UUID PRIMARY KEY,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id    UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    seq             BIGINT NOT NULL,
    client_msg_id   TEXT,
    role            TEXT NOT NULL,                   -- user | assistant | system_event
    sender_type     TEXT NOT NULL,                   -- user | send_message_tool | system
    run_id          UUID,
    tool_call_id    UUID,                            -- send_message 工具产出时关联 tool_calls.id
    content_text    TEXT NOT NULL DEFAULT '',        -- 所有入库消息均为原子完整消息（无 streaming 草稿态）
    parts           JSONB NOT NULL DEFAULT '[]',     -- text / media_asset 引用 / web_sources / context_boundary
    reply_to_seq    BIGINT,
    metadata        JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assistant_id, seq),
    UNIQUE (assistant_id, client_msg_id)
);
CREATE INDEX idx_messages_timeline ON messages (user_id, assistant_id, seq DESC);

-- 3. Agent 运行记录、system_reminders 与 tool_calls 全量入库 (core/agent)
CREATE TABLE agent_runs (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id       UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    workflow_id        TEXT NOT NULL,
    trigger_type       TEXT NOT NULL,                -- user_message | schedule
    status             TEXT NOT NULL,                -- running | completed | force_stopped | failed | cancelled
    total_steps        INT NOT NULL DEFAULT 0,
    soft_warned_at     INT,
    last_input_tokens  INT NOT NULL DEFAULT 0,
    last_cached_tokens INT NOT NULL DEFAULT 0,
    last_output_tokens INT NOT NULL DEFAULT 0,
    error_info         JSONB,
    started_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at        TIMESTAMPTZ
);

CREATE TABLE system_reminders (
    id               UUID PRIMARY KEY,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id     UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    run_id           UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    epoch            INT NOT NULL,
    step_no          INT NOT NULL,
    trigger_kinds    TEXT[] NOT NULL DEFAULT '{}',   -- time | schedule | new_user_msg | core_memory_delta | step_warning
    core_rev_from BIGINT,
    core_rev_to   BIGINT,
    schedule_ids     UUID[] NOT NULL DEFAULT '{}',
    user_msg_seqs    BIGINT[] NOT NULL DEFAULT '{}',
    rendered_content TEXT NOT NULL,                  -- 实际送入模型的 <system-reminder> 完整原文
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_reminders_run ON system_reminders (assistant_id, run_id, step_no);

CREATE TABLE tool_calls (
    id               UUID PRIMARY KEY,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id     UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    run_id           UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    epoch            INT NOT NULL,
    step_no          INT NOT NULL,
    provider_call_id TEXT NOT NULL,                  -- 上游 call_id，PTC 子调用为空字符串
    parent_tool_call_id UUID REFERENCES tool_calls(id),
    program_call_index INT,                          -- 脚本内从 1 开始的调用序号
    tool_name        TEXT NOT NULL,
    arguments        JSONB NOT NULL DEFAULT '{}',
    status           TEXT NOT NULL,                  -- running | succeeded | failed | blocked_by_reviewer | outcome_unknown
    review_decision  TEXT NOT NULL DEFAULT 'skipped',-- skipped | allow | deny
    review_reason    TEXT NOT NULL DEFAULT '',
    output_content   TEXT NOT NULL DEFAULT '',
    sent_message_id  UUID REFERENCES messages(id) ON DELETE SET NULL,
    duration_ms      INT NOT NULL DEFAULT 0,
    started_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at      TIMESTAMPTZ
);
CREATE INDEX idx_tool_calls_run ON tool_calls (assistant_id, run_id, step_no);
CREATE INDEX idx_tool_calls_review ON tool_calls (user_id, review_decision, started_at DESC) WHERE review_decision <> 'skipped';

-- 4. 发给模型的上下文消息列表与 Compact 检查点 (core/agent)
CREATE TABLE context_items (
    id                   BIGSERIAL PRIMARY KEY,
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id         UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    run_id               UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    epoch                INT NOT NULL,
    step_no              INT NOT NULL DEFAULT 0,
    item_type            TEXT NOT NULL,              -- user_message | system_reminder | reasoning | assistant_message | function_call | function_call_output
    model_name           TEXT NOT NULL DEFAULT '',   -- 切换模型时 reasoning 仍无条件回传
    ref_message_id       UUID REFERENCES messages(id) ON DELETE SET NULL,
    ref_reminder_id      UUID REFERENCES system_reminders(id) ON DELETE SET NULL,
    ref_tool_call_id     UUID REFERENCES tool_calls(id) ON DELETE SET NULL,
    payload              JSONB NOT NULL,             -- 含 reasoning.encrypted_content；媒体仅存 asset_id 引用
    search_text          TEXT NOT NULL DEFAULT '',   -- 纯文本渲染（Markdown/工具输出），供 L3 索引器读取
    core_rev_injected  BIGINT,
    token_count          INT NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_context_items_epoch ON context_items (assistant_id, epoch, id);

CREATE TABLE context_checkpoints (
    id                       BIGSERIAL PRIMARY KEY,
    user_id                  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id             UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    epoch                    INT NOT NULL,
    summary_text             TEXT NOT NULL,
    core_baseline_snapshot  TEXT NOT NULL DEFAULT '',
    baseline_core_rev       BIGINT NOT NULL DEFAULT 0,
    covers_until_item_id     BIGINT NOT NULL,
    covers_until_seq         BIGINT NOT NULL,
    token_count              INT NOT NULL DEFAULT 0,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assistant_id, epoch)
);

-- 4b. L3：epoch 摘要与 Markdown 切片 (core/memory/summary)
CREATE TABLE context_summaries (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id       UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    epoch              INT NOT NULL,                 -- 已关闭的 epoch
    from_item_id       BIGINT NOT NULL,
    to_item_id         BIGINT NOT NULL,
    from_seq           BIGINT,
    to_seq             BIGINT,
    time_from          TIMESTAMPTZ NOT NULL,         -- epoch 首尾 item 时间
    time_to            TIMESTAMPTZ NOT NULL,
    status             TEXT NOT NULL DEFAULT 'pending', -- pending | processing | ready | failed | cancelled
    attempts           INT NOT NULL DEFAULT 0,
    summary_md         TEXT NOT NULL DEFAULT '',     -- 对话主语言的 Markdown 工作日志
    summary_text       TEXT NOT NULL DEFAULT '',
    lang               TEXT NOT NULL DEFAULT 'mixed',
    source_tokens      INT NOT NULL DEFAULT 0,
    summary_tokens     INT NOT NULL DEFAULT 0,
    model              TEXT NOT NULL DEFAULT '',
    error_message      TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at         TIMESTAMPTZ,
    finished_at        TIMESTAMPTZ,
    indexed_at         TIMESTAMPTZ,                  -- outbox 已写入
    UNIQUE (assistant_id, epoch)
);
CREATE INDEX idx_context_summaries_owner ON context_summaries (user_id, assistant_id, epoch DESC);
CREATE INDEX idx_context_summaries_status ON context_summaries (status, updated_at);

CREATE TABLE context_summary_chunks (
    id            UUID PRIMARY KEY,
    summary_id    UUID NOT NULL REFERENCES context_summaries(id) ON DELETE CASCADE,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id  UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    chunk_index   INT NOT NULL,
    heading_path  TEXT[] NOT NULL DEFAULT '{}',
    content_md    TEXT NOT NULL,
    content_text  TEXT NOT NULL,
    token_count   INT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (summary_id, chunk_index)
);

-- 5. 核心记忆：分段 + 条目 + 增量变更日志 (core/memory/core)
CREATE TABLE core_memory_sections (
    id           UUID PRIMARY KEY,
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    slug         TEXT NOT NULL,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    sort_order   INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assistant_id, slug)
);

CREATE TABLE core_memory_entries (
    id           UUID PRIMARY KEY,
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    section_id   UUID NOT NULL REFERENCES core_memory_sections(id) ON DELETE CASCADE,
    entry_key    TEXT NOT NULL,
    content      TEXT NOT NULL,
    current_rev  BIGINT NOT NULL,
    is_deleted   BOOLEAN NOT NULL DEFAULT FALSE,
    updated_by   TEXT NOT NULL,                      -- main_agent | memory_curator | user
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (section_id, entry_key)
);
CREATE INDEX idx_core_entries_active ON core_memory_entries (assistant_id, section_id) WHERE NOT is_deleted;

CREATE TABLE core_memory_changelog (
    assistant_id  UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    rev           BIGINT NOT NULL,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    section_slug  TEXT NOT NULL,
    section_title TEXT NOT NULL,
    entry_id      UUID,
    entry_key     TEXT NOT NULL DEFAULT '',
    op            TEXT NOT NULL,                     -- SECTION_CREATED | ENTRY_ADDED | ENTRY_UPDATED | ENTRY_DELETED
    new_content   TEXT NOT NULL DEFAULT '',
    origin_run_id UUID,
    updated_by    TEXT NOT NULL,                     -- main_agent | memory_curator | user
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (assistant_id, rev)
);

-- 6. RustFS 媒体资产与定时任务 (core/media & core/chat)
CREATE TABLE media_assets (
    id            UUID PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sha256        TEXT NOT NULL,
    mime_type     TEXT NOT NULL,
    filename      TEXT NOT NULL,
    size_bytes    BIGINT NOT NULL,
    bucket        TEXT NOT NULL,
    storage_key   TEXT NOT NULL,                     -- users/{user_id}/media/{yyyy}/{mm}/{id}/{filename}
    thumbnail_key TEXT,
    meta          JSONB NOT NULL DEFAULT '{}',
    upload_status TEXT NOT NULL DEFAULT 'pending',   -- pending | uploaded | failed
    multipart_id TEXT,
    upload_expires_at TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, sha256)
);

CREATE TABLE assistant_schedules (
    id                   UUID PRIMARY KEY,
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id         UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    temporal_schedule_id TEXT NOT NULL UNIQUE,
    name                 TEXT NOT NULL,
    schedule_type        TEXT NOT NULL,              -- cron | once | interval
    interval_minutes     INTEGER,                    -- every N minutes when schedule_type = interval
    cron_expr            TEXT,
    run_at               TIMESTAMPTZ,
    timezone             TEXT NOT NULL DEFAULT 'Asia/Shanghai',
    prompt_payload       TEXT NOT NULL,
    enabled              BOOLEAN NOT NULL DEFAULT TRUE,
    last_triggered_at    TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- mcp_servers(id, user_id, name, transport, endpoint_or_cmd, auth_encrypted, enabled, created_at)
-- assistant_templates(id, name, avatar_url, bio, system_prompt, default_model_config, default_tool_config, sort_order)
-- system_settings(key PRIMARY KEY, value JSONB, updated_by UUID, updated_at TIMESTAMPTZ)
```

---

### 业务删除与外部资源停用

- 业务删除仅写入删除标记。活跃列表、详情、编辑、搜索及助手运行路径过滤这些记录。删除助手会隐藏其聊天与运行历史，并标记其记忆、摘要和调度。核心记忆条目沿用 `is_deleted`，同名重建创建新 ID。
- 助手与定时任务的待停用状态与删除标记在同一事务提交。调度触发和助手运行先检查有效记录。Worker 重试取消助手工作流、暂停 Temporal 调度，并销毁关联的 E2B 桌面（先做最终加密备份）。显式销毁会保留备份与 wrapped DEK，供审计或后续 crypto-shred。
- L2/L3 的数据库正文保留；L3 的 `context_summaries` / `context_summary_chunks` / `context_items` 按 `assistant_id` / `epoch` / `summary_id` 写删除标记或 `delete_by_query`，旧索引事件只合并业务字段，删除标记继续生效。删除助手时同时取消 pending summary job。RustFS 原件保持用户资产归属。未完成上传的分片、过期沙箱租约和临时文件按各自生命周期回收。

## 六、API 与实时协议设计方案

### 6.1 用户端 REST API（`/api/v1`，面向 `frontend/app`）

注册开放；平台使用 append-only credit 账本计量模型、搜索与沙箱用量，管理员只能追加正负 delta，不能直接修改余额。

| 领域 | Method & Path | 说明 |
| :--- | :--- | :--- |
| **认证与设备** | `POST /auth/register` · `/auth/login` · `/auth/refresh` · `/auth/logout` | 开放注册，新账号初始 0 credits；JWT + Refresh 轮换 |
| **WS 票据与推送** | `POST /auth/ws-ticket` · `PUT /devices/{device_id}/push-token` | 30 秒一次性 WS 握手票据；绑定 Expo Push Token |
| **多端同步** | `GET /sync/bootstrap` · `GET /sync/delta` | 首屏全助手加载与按 `seq` 增量补齐 |
| **助手管理** | `GET/POST /assistants` · `GET/PATCH/DELETE /assistants/{id}` · `GET /assistant-templates` | 助手配置（6 档 `reasoning_effort`、1M/80% 阈值、Tavily/MCP 开关） |
| **上下文窗口** | `GET /assistants/{id}/context` · `POST .../context/compact` · `POST .../context/reset` | 查看当前 Token 占比（对照 800k 阈值）与 Cache 命中率 / 手动 Compact / 上下文分割线 |
| **消息时间线** | `GET/POST /assistants/{id}/messages` · `POST /assistants/{id}/read` | 双向游标分页；发送多模态消息（幂等）；上报已读水位 |
| **运行与调试** | `GET /assistants/{id}/runs` · `GET /runs/{run_id}` · `GET /runs/{run_id}/trace` · `POST /runs/{run_id}/cancel` | 查看步数、完整 `tool_calls` 与 `system_reminders` 明细、审核记录；取消运行 |
| **核心记忆** | `GET /assistants/{id}/core-memory` · `POST/PATCH/DELETE .../sections/{sid}` · `POST/PATCH/DELETE .../entries/{eid}` · `GET .../changelog` | 分段+条目树形读写与增量变更审计 |
| **RustFS 媒体** | `POST /media/uploads/init` · `POST /media/uploads/{id}/parts/{number}` · `POST /media/uploads/{id}/complete` · `DELETE /media/uploads/{id}` · `GET /media/{id}/url` | 分片直传会话、短效签名与原件下载 |
| **定时与工具** | `GET/POST/PATCH/DELETE /assistants/{id}/schedules` · `GET /tools` · `GET/POST/DELETE /mcp-servers` | 定时任务管理、工具目录与个人 MCP 配置 |

> L3 记忆检索只暴露给 Agent 工具（`memory_summary_search` / `memory_detail_search`），不提供 App/Admin REST；旧的 `/assistants/{id}/archive/*` 接口已删除。

### 6.2 管理后台 REST API（`/api/v1/admin`，面向 `frontend/admin`）

| Method | Path | 说明 |
| :--- | :--- | :--- |
| `GET` | `/admin/overview` | 平台概览：用户数、平台 credit 总量、冻结账户数、活跃助手与运行中 Loop 数、平均 Prompt Cache 命中率 |
| `GET / POST` | `/admin/credits/accounts` · `/admin/credits/accounts/{user_id}/entries` | 查看 credit 余额/流水，追加发放或扣减 |
| `GET / PATCH` | `/admin/users` · `/admin/users/{id}` | 用户查询、启停封禁、角色管理 |
| `GET / POST / PATCH / DELETE` | `/admin/assistant-templates` | 预置助手模板管理 |
| `GET` | `/admin/runs` · `/admin/runs/{id}/trace` · `/admin/tool-calls` | 运行诊断（含超步数/硬停筛选）、工具调用与审核 Agent 审计、`system_reminders` 检视 |
| `GET / PATCH` | `/admin/settings` | 全局配置（模型、6 档推理强度、1M/128k 与 80% 压缩比例、500+50 步数策略、Compact/Summary/Review/Curator 模型） |

### 6.3 客户端 WebSocket 协议（`GET /api/v1/ws?ticket=...`）

- **Client → Server**：`ping`、`ack_read{assistant_id, last_read_seq}`（所有聊天消息均为原子完整落库，断线重连直接 `GET /sync/delta` 按 `seq` 补齐）
- **Server → Client**（信封 `{ id, type, ts, assistant_id, data }`）：
  - **聊天消息流**：`message.created`（仅完整原子消息）
  - **执行态流**：`run.started`、`run.step_started`、`run.compacted`、`run.completed`、`run.force_stopped`、`run.failed`、`run.cancelled`
  - **工具流**：`run.tool.started`、`run.tool.reviewed`、`run.tool.finished`
  - **记忆与状态**：`core_memory.changed`、`assistant.status`（`idle`/`typing`/`running_tool`/`compacting`）、`assistant.unread_updated`
