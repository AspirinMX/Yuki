# Yuki 管理后台前端开发规范（`frontend/admin`）

> **适用范围**：仅适用于管理后台项目 [`frontend/admin/`](../../frontend/admin/)。移动端/跨端客户端 [`frontend/app/`](../../frontend/app/) 遵循 Expo / React Native 体系，**严禁**引入 Arco Design。  
> **技术基线**：Next.js 16（App Router · Turbopack）· React 19 · TypeScript 5 · **Arco Design (`@arco-design/web-react`)** · Tailwind CSS v4（仅用于局部排版辅助）  
> **接口契约**：[`docs/api/openapi.yaml`](../api/openapi.yaml)（`/api/v1/auth/*` 与 `/api/v1/admin/*`）

---

## 一、设计总纲与三条不可违背铁律

1. **组件体系单一化（【强制】）**：管理后台全部 UI 必须基于 **Arco Design（`@arco-design/web-react`）** 构建，严禁混用其他组件库或手写造轮子替代已有基础组件。
2. **用户界面禁止“念代码”（【强制】）**：运营管理员关心的是**账号与邀请准入、助手模板、对话运行状态、工具审核、风控策略与安全审计**，不是后端数据库表、Go 结构体、UUID、消息队列或底层引擎。任何技术实现细节不得泄漏到默认 UI。
3. **界面自表达，禁止冗余说教（【强制】）**：**只要组件自身的 UI（标签、控件形态、单位、占位示例、状态色）已经能够清楚表达含义，就严禁在旁边或顶部再堆砌解释性文字说明**；仅**危险操作**必须明确提示直接业务后果。

---

## 二、Arco Design 与 Next.js 16 / React 19 工程规范

### 2.1 组件库选型与边界

- **唯一组件库**：`@arco-design/web-react`（要求 `>= 2.66.0` 以原生支持 React 19）及其图标包 `@arco-design/web-react/icon`。
- **禁止混用**：严禁引入 `antd`、`@mui/*`、`shadcn/ui`、`radix-ui`、`lucide-react` 等第三方 UI/图标库，保持视觉与交互完全统一。
- **Tailwind CSS v4 使用边界**：
  - 仅允许用于**容器布局与微调**（`flex`、`grid`、`gap-*`、`p-*`、`w-*`、响应式断点）；
  - 严禁使用 Tailwind 覆写 `.arco-*` 内部样式，严禁用原生 `<button>` / `<input>` / `<table>` 替代 Arco 的 `Button`、`Input`、`Table`、`Modal`、`Drawer`、`Form`、`Select`、`Tag`、`Badge`、`Descriptions`、`Statistic`、`Popconfirm`、`Tabs` 等组件。

### 2.2 React 19 + Next.js 16（App Router + Turbopack）接入约束（【强制】）

1. **必须加载 React 19 适配补丁**：
   - React 19 移除了旧渲染接口，会导致 Arco 的命令式 API（`Message`、`Notification`、`Modal.confirm`）异常。
   - 必须在全局客户端入口（`src/components/providers/arco-provider.tsx`）顶部显式引入：
     ```tsx
     'use client';

     import '@arco-design/web-react/es/_util/react-19-adapter';
     import '@arco-design/web-react/dist/css/arco.css';
     import { ConfigProvider } from '@arco-design/web-react';
     import zhCN from '@arco-design/web-react/es/locale/zh-CN';
     ```
2. **样式导入与 Tailwind v4 共存**：
   - `frontend/admin/next.config.ts` 使用 Turbopack 与 `@tailwindcss/turbopack`，**不要**接入旧版 `@arco-plugins/webpack-react`。
   - 统一使用 `@arco-design/web-react/dist/css/arco.css`，并确保 Tailwind v4 的 `@import "tailwindcss";` 不会以 Preflight 重置破坏 Arco 按钮/表单默认边框与背景；自定义全局主题变量（如 `--arcoblue-6` 等 Arco Design Token）集中在 `src/app/globals.css` 管理。
3. **RSC 与 `'use client'` 边界**：
   - Arco Design 组件依赖浏览器事件与上下文，所有直接引用 `@arco-design/web-react` 的页面组件或业务组件必须标记 `'use client'`；
   - 路由级 `layout.tsx` / `page.tsx` 可保持轻量 Server Component 壳层，将交互主体下沉至对应客户端视图组件。
4. **Next.js 16 特性对齐**：
   - 遵循 `frontend/admin/AGENTS.md`：路由拦截使用 Next.js 16 的 `src/proxy.ts`（而非已更名的 `middleware.ts`）；
   - `next.config.ts` 已开启 `cacheComponents: true`，任何服务端读取请求级动态状态（如 Cookie）都必须置于 `<Suspense>` 边界内或交由客户端/Route Handler 处理，不要盲目关闭配置或使用过时 API。

### 2.3 后台标准布局与交互范式

- **框架布局**：`Layout` + 固定可折叠 `Layout.Sider`（深色或清爽浅色统一主题）+ `Layout.Header`（当前页面面包屑 `Breadcrumb` + 管理员账号菜单与退出）+ `Layout.Content`。
- **列表页标准结构**：单行紧凑筛选栏（搜索 / 下拉筛选 + 主操作按钮右对齐）→ `Table`（固定表头、合理列宽、状态 `Tag`、操作列最多 2–3 个直出动作，其余收进 `Dropdown`）→ `Drawer` / `Modal` 承载详情与编辑。
- **反馈规范**：
  - 轻量操作成功/失败：`Message.success` / `Message.error`；
  - 表单提交中：按钮 `loading` 锁定防重复提交；
  - 加载与空状态：统一使用 Arco `Skeleton` / `Spin` / `Empty` / `Result`，禁止白屏或裸文字 `"loading..."` / `"暂无数据"`。

---

## 三、用户界面禁止“念代码”（【强制】）

### 3.1 前端禁用暴露黑名单

| 禁止类别 | 严禁出现在默认 UI 文案 / 标签 / 列头 / 控件中 | 合规替代表达 |
| :--- | :--- | :--- |
| **内部版本号与 HTTP 状态码** | `v1`、`v12`、`rev`、`epoch`、`core_memory_rev`、`401`、`403`、`404`、`409`、`5xx`、`invalid_input`、`forbidden` | 主界面仅展示「当前生效」「已更新」「登录已过期，请重新登录」「当前账号无管理权限」；风控策略版本号仅收敛于次级「历史版本」抽屉/列表 |
| **内部实体编号与 UUID** | `user_id`、`assistant_id`、`run_id`、`tool_call_id`、`actor_id`、`target_user_id`、`resource_id`、`workflow_id`、`provider_call_id`、`sandbox_id`、`request_id`、`trace_id` 作为主标题、首列或手输查询框 | 用户展示「昵称（账号/邮箱）」，模板与邀请码展示可读名称/邀请码本体；**删除所有手输 UUID 的调试框**（如「输入用户 ID」「输入 Run ID 查询」）；诊断编号统一折叠于详情抽屉底部「技术诊断信息」中按需展开复制 |
| **Schema / DTO 字段名与括号** | `(reasoning_effort)`、`(max_input_tokens)`、`(compact_ratio)`、`(soft_step_warn)`、`(hard_step_grace)`、`(tool_avc)`、`(sandbox_egress)`、`PolicySpec`、`ModelConfig`、`ToolConfig`、`Metadata` | 一律使用自然中文标签：思考深度、单次最大输入长度、自动压缩阈值、步数提醒阈值、宽限步数、工具调用管控、沙箱网络限制 |
| **底层引擎与中间件术语** | `Temporal Workflow`、`Agent Loop`、`Codex 6-Step`、`Kafka`、`yuki.risk.policy.v1`、`Debezium`、`Outbox`、`ClickHouse`、`PostgreSQL`、`Redis`、`RustFS`、`Elasticsearch`、`Xray RoutingService`、`SSE`、`Prompt Cache Key`、`Claim-Check`、`Base64` | 改用运营语义：`running_loops` →「进行中任务」，`avg_cache_hit_ratio` →「缓存命中率」，`dispatched_via: outbox->kafka:...` →「策略已发布并实时生效」，`Xray` 规则 →「沙箱出网拦截」，`Base64` 剥离 →「媒体内容自动脱敏」 |
| **未翻译后端枚举直出** | `active`、`suspended`、`user_message`、`schedule`、`force_stopped`、`blocked_by_reviewer`、`skipped`、`allow`、`deny`、`review_required`、`control_plane`、`critical`、`admin.risk_policy.dispatched`、`sandbox_shell_exec` | **100% 映射为中文业务标签**（见 3.2 全量对照表）；英文枚举值仅允许作为内部状态值和接口请求参数 |
| **源码视图与原始 JSON 外露** | 在系统参数、风控策略、助手模板配置页放原始 JSON `<TextArea>` 供管理员手写或直出 `JSONB` 文本 | 一律使用结构化 Arco 表单（开关、下拉、标签输入、数字框、规则列表）；仅在运行追踪工具入参/出参或审计详情中，通过次级折叠面板按需查看格式化内容 |
| **后端解释型啰嗦文案** | `"通过 Outbox -> Kafka 广播至各服务节点并同步更新 Xray 路由规则"`、`"为保证数据隔离系统对非管理员返回 403"`、`"该记录已写入防篡改哈希链表 audit_events"` | 直接陈述业务事实，不暴露内部链路与存储表名（见 3.3 文案重写对照表） |

### 3.2 Yuki 后端枚举与工具名中文映射总表（【强制】）

前端必须在 `src/lib/formatters/labels.ts` 中集中维护以下映射，任何页面严禁硬编码散落翻译或直出原始值。

#### 1. 账号与角色

| 领域 | 后端原始值 | 标准中文显示 | 推荐 Arco 状态色 |
| :--- | :--- | :--- | :--- |
| 角色 (`role`) | `admin` / `user` | 管理员 / 普通用户 | `arcoblue` / `gray` |
| 状态 (`status`) | `active` / `suspended` | 正常 / 已停用 | `green` / `red` |
| 邀请码状态（由 `disabled`、`expires_at`、`used_count/max_uses` 推导） | 可用 / 已禁用 / 已过期 / 已用完 | 生效中 / 已禁用 / 已过期 / 已用尽 | `green` / `gray` / `orange` / `arcoblue` |

#### 2. 模型、对话运行与工具审核

| 领域 | 后端原始值 | 标准中文显示 | 推荐 Arco 状态色 |
| :--- | :--- | :--- | :--- |
| 推理强度 (`reasoning_effort`) | `none` / `low` / `medium` / `high` / `xhigh` / `max` | 关闭 / 轻度 / 标准 / 深度 / 极深 / 最高 | — |
| 审核策略 (`review_policy`) | `default` / `strict` | 标准审核 / 严格审核 | — |
| 运行触发源 (`trigger_type`) | `user_message` / `schedule` | 用户消息 / 定时触发 | `arcoblue` / `purple` |
| 运行状态 (`run.status`) | `running` / `completed` / `force_stopped` / `failed` / `cancelled` | 运行中 / 已完成 / 超步强停 / 执行失败 / 已取消 | `arcoblue` / `green` / `orange` / `red` / `gray` |
| 工具执行态 (`tool_call.status`) | `running` / `succeeded` / `failed` / `blocked_by_reviewer` | 执行中 / 成功 / 失败 / 已拦截 | `arcoblue` / `green` / `red` / `orange` |
| 审核决策 (`review_decision`) | `skipped` / `allow` / `deny` | 免审放行 / 审核通过 / 审核拒绝 | `gray` / `green` / `red` |
| 工具风险级别 (`risk`) | `safe` / `review_required` | 常规 / 需审核 | `green` / `orange` |
| 工具来源 (`source`) | `builtin` / `tavily` / `mcp` | 系统内置 / 联网检索 / 外部扩展 | — |

#### 3. 安全审计与操作主体

| 领域 | 后端原始值 | 标准中文显示 | 推荐 Arco 状态色 |
| :--- | :--- | :--- | :--- |
| 审计级别 (`severity`) | `info` / `warn` / `high` / `critical` | 常规 / 提醒 / 高危 / 严重 | `arcoblue` / `gold` / `orange` / `red` |
| 执行结果 (`outcome`) | `success` / `denied` / `failure` | 成功 / 已拒绝 / 失败 | `green` / `orange` / `red` |
| 操作主体 (`actor_type`) | `admin` / `user` / `agent` / `sandbox` / `system` | 管理员 / 用户 / 助手 / 沙箱 / 系统 | — |
| 控制面动作 (`action`) | `admin.invite.created` | 生成邀请码 | — |
| | `admin.user.updated` | 变更用户权限或状态 | — |
| | `admin.run_trace.viewed` | 查阅对话运行追踪 | — |
| | `admin.settings.updated` | 修改系统参数配置 | — |
| | `admin.risk_policy.dispatched` | 发布风控策略 | — |
| | （其他未枚举动作兜底） | 映射失败时降级展示「其他管理操作」，原动作名收纳于「技术诊断信息」 | — |

#### 4. 内置工具与扩展工具可读名称

| 工具标识 (`tool_name`) | 标准中文显示 |
| :--- | :--- |
| `send_message` | 发送回复消息 |
| `timeline_read` | 回看历史对话 |
| `core_memory_create_section` / `core_memory_add_entry` / `core_memory_update_entry` / `core_memory_delete_entry` / `core_memory_read_all` | 创建核心记忆分组 / 新增核心记忆 / 更新核心记忆 / 删除核心记忆 / 读取核心记忆 |
| `episodic_memory_search` / `episodic_memory_record` / `episodic_memory_invalidate` | 检索长期记忆 / 记录长期记忆 / 作废长期记忆 |
| `memory_summary_search` / `memory_detail_search` / `media_inspect` | 检索历史阶段摘要 / 检索阶段明细 / 查看图片或文档 |
| `web_search` / `web_extract` | 联网搜索 / 抓取网页内容 |
| `schedule_create` / `schedule_list` / `schedule_delete` | 创建定时任务 / 查看定时任务 / 删除定时任务 |
| `sandbox_shell_open` / `sandbox_shell_exec` / `sandbox_shell_poll` / `sandbox_shell_interact` | 启动沙箱终端 / 执行终端命令 / 读取终端输出 / 终端交互输入 |
| `sandbox_file_read` / `sandbox_file_list` / `sandbox_file_write` / `sandbox_file_edit` / `sandbox_file_import` / `sandbox_file_export` | 读取沙箱文件 / 浏览沙箱目录 / 写入沙箱文件 / 编辑沙箱文件 / 导入文件到沙箱 / 导出沙箱文件 |
| `mcp_<server>_<tool>` | 解析展示为 `外部工具 · <tool>`（原始完整名仅在详情技术诊断中可见） |

### 3.3 典型页面文案重写对照表

| 页面 / 弹窗 | 禁止写法（念代码 / 啰嗦） | 标准写法（自然中文 / 简洁） |
| :--- | :--- | :--- |
| **用户停用确认** | 标题：`PATCH /users/:id status=suspended`<br>文案：`将用户 019a... 的 status 字段置为 suspended，并记录 admin.user.updated 审计事件。` | 标题：`停用账号 · 张三`<br>文案：`停用后该用户将被强制下线且无法继续使用助手，可随时恢复。` |
| **发布风控策略确认** | 标题：`Dispatch PolicySpec v4`<br>文案：`将新版本 PolicySpec 写入 risk_policies 并通过 Debezium Outbox 广播至 Kafka topic yuki.risk.policy.v1。` | 标题：`确认发布新风控策略`<br>文案：`发布后将立即应用于全站助手的工具调用与沙箱网络访问。` |
| **安全审计列表** | 主列表直出 `actor_id`（UUID）、`action`（`admin.settings.updated`）、`prev_hash`、`trace_id` | 主列表展示：**时间、操作人、操作内容、安全级别、执行结果、来源 IP**；`request_id` / `trace_id` / `event_hash` / 原始 `metadata` 收纳至详情抽屉底部默认折叠的「技术诊断信息」 |
| **运行追踪抽屉** | 标题：`Agent Run 019a... (workflow_id: loop-...)`<br>Tab：`system_reminders (3)` / `tool_calls (12)` | 标题：`运行详情 · 已完成（12 步）`<br>Tab：`工具调用（12）` / `系统上下文提醒（3）`；原始 `workflow_id`、`run_id`、`provider_call_id` 折叠至底部「技术诊断信息」 |
| **无权限 / 403 页面** | `HTTP 403 Forbidden: RequireAdmin middleware rejected role="user".` | `当前账号无管理后台访问权限，请使用管理员账号登录。` |
| **通用错误提示** | `invalid json body: tool_avc.max_calls_per_run must be >= 0` | 将后端错误 `code` 与校验错误映射为中文提示，例如：`单轮调用上限不能小于 0` |

---

## 四、界面自表达与极简文案准则（【强制】）

### 4.1 判定原则

> **如果用户看一眼标题、标签、控件、单位、状态色就能明白这是什么以及怎么用，就不要再写任何额外说明文字。**

| 场景 | 严禁出现的冗余说明 | 正确的 UI 自表达方式 |
| :--- | :--- | :--- |
| **页面顶部** | 每个页面顶部都放一个 `Alert` / 副标题解释本页功能（例如在「邀请码管理」页写“本页面用于生成、禁用和查看平台注册邀请码的使用情况”） | 仅保留清晰的页面标题 + 右侧主操作按钮；导航栏名称与表格列头本身已足够说明 |
| **统计指标卡** | 在「活跃用户」「缓存命中率」下方再配一行定义解释（如“统计当前状态为 active 的用户数量”） | 直接展示 `Statistic`（标题 + 数值 + 单位 `%` / `人` / `次`） |
| **表单输入项** | 标签已写「最大使用次数」，下方 `extra` 再写“设置此邀请码最多可以被核销的次数，留空表示不限制” | 标签写「最大使用次数」，输入框 `placeholder="不限"`、后缀 `次`，语义一步到位 |
| **开关控件** | 标签已写「屏蔽 BT 下载」，旁边再配一段说明“开启后将在沙箱网络出口拦截 BitTorrent 协议流量” | 清晰的动宾短语标签 + `Switch` 本身即完整表达 |
| **常规弹窗/抽屉** | 弹窗标题已是「新建助手模板」，表单上方还写“请填写以下信息创建一个新的预置助手模板供用户选择” | 标题直入主题，下方直接呈现表单字段 |
| **空状态** | 写三行长段落教用户怎么点击按钮 | `Empty` 简短提示（如「暂无助手模板」）+ 必要时放一个直接操作按钮 |

### 4.2 唯一允许使用额外说明文字的两种情形

1. **危险操作确认（【强制】必须说明后果）**：
   - 包括但不限于：**停用/封禁用户、变更用户为管理员、删除或禁用邀请码、删除助手模板、发布全局风控策略、修改全局模型与运行保护红线**。
   - 必须通过 Arco `Modal.confirm` 或 `Popconfirm`（确认按钮 `status="danger"`）明确告知**直接影响范围与是否可逆**，控制在 **1–2 句业务语言**内，严禁堆砌代码术语。
2. **高专业度阈值的按需悬浮提示（【可选】）**：
   - 仅当字段本身无法通过标签与单位自解释（如「自动压缩触发比例」「宽限步数」「异常告警阈值」）时，允许在标签右侧放一个 `Tooltip` + `IconQuestionCircle`，悬浮内容限 **1 句简短中文**，严禁平铺在页面正文中占用版面。

---

## 五、核心配置模块表单化重塑规范（【强制】）

### 5.1 系统参数配置页（`/settings`，对接 `GET / PATCH /api/v1/admin/settings`）

- **【禁止】** 在侧栏、总览页或设置页出现 `system_settings`、`JSONB`、Key-Value 通用键值表、原始 JSON 文本框、外部配置中心字样、配置来源或环境变量名称。
- **【强制】** 以「系统参数配置」为唯一标题，按业务域划分为清晰卡片表单：
  1. **默认模型与思考深度**：
     - 默认对话模型（输入框/预设选择，默认 `gpt-6.2-astra`）；
     - 默认思考深度（Arco `Select`，严格限定 6 档：`关闭` / `轻度` / `标准` / `深度` / `极深` / `最高`，对应 `none` ~ `max`）；
     - 审核模型 / 记忆整理模型（结构化下拉或输入，不暴露内部环境变量名）。
  2. **上下文容量与自动压缩**：
     - 单次最大输入长度（`InputNumber`，后缀 `tokens`，范围 `1 ~ 1,000,000`，默认 `1,000,000`）；
     - 单次最大输出长度（`InputNumber`，后缀 `tokens`，范围 `1 ~ 128,000`，默认 `128,000`）；
     - 自动压缩触发比例（`InputNumber` 或 `Slider`，按百分比 `1% ~ 95%` 展示与编辑，提交时转换为小数 `0.01 ~ 0.95`，默认 `80%`）。
  3. **长对话运行保护**：
     - 步数提醒阈值（`InputNumber`，后缀 `步`，默认 `500`）；
     - 超步宽限上限（`InputNumber`，后缀 `步`，默认 `50`）；
     - 连续消息合并窗口（`InputNumber`，后缀 `毫秒`，默认 `800`）。
- **变更保护**：表单有未保存更改时才启用「保存配置」按钮，保存前弹出简洁危险操作确认框。

### 5.2 风控策略中心（`/risk-policies`，对接 `GET /api/v1/admin/risk-policies` & `POST /api/v1/admin/risk-policies/dispatch`）

- **【禁止】** 暴露 `PolicySpec` 原始 JSON 编辑器；严禁出现 `yuki.risk.policy.v1`、`Outbox`、`Debezium`、`Xray` 底层类名或 Topic 名。
- **【强制】** 以 Arco `Tabs` 组织 4 个结构化配置面板，头部仅展示当前状态标签（`生效中`）、「历史版本」抽屉入口与「发布策略」主按钮：
  1. **工具调用管控**（映射 `tool_avc`）：
     - 禁用工具（多选/标签选择，选项展示中文名 + 兼容自定义模式）；
     - 强制审核工具（多选/标签选择）；
     - 单轮调用上限（`InputNumber`，`0` 展示占位「不限」）；
     - 高危参数拦截规则（规则列表，可增删行，前端实时校验正则表达式合法性）。
  2. **沙箱网络限制**（映射 `sandbox_egress`）：
     - 拦截域名、拦截 IP / 网段、拦截端口（Arco `InputTag` 标签输入框，回车添加、点击删除）；
     - 屏蔽 BT 下载（`Switch`）；
     - 允许访问的内部存储地址（`InputTag`）。
  3. **模型调用留痕**（映射 `llm_audit`）：
     - 记录模型调用脱敏快照（`Switch`）；
     - 图片与文件自动脱敏（`Switch`）。
  4. **单用户专项限制**（映射 `user_overrides`）：
     - **严禁手输用户 UUID**；通过远程搜索用户选择器（对接 `GET /api/v1/admin/users?q=`）按昵称/邮箱选定用户，再以卡片/行表格配置该用户的「禁用沙箱」「禁用工具」「强制审核工具」「单轮调用上限」。
- **发布流程**：点击「发布策略」弹出确认框，要求填写简短「变更备注」（`note`），确认后果后下发并刷新当前生效策略；「历史版本」抽屉允许对比或一键“以此版本为基础编辑”。

---

## 六、信息架构与 API 对齐清单

管理后台导航控制在 **11 个业务入口**，与后端 `/api/v1/admin/*` 接口一一对应：

| 侧栏分组 | 菜单名称 | 路由 | 对应后端接口 | 核心视图形态 |
| :--- | :--- | :--- | :--- | :--- |
| — | 登录 | `/login` | `POST /api/v1/auth/login` | 居中极简登录卡片；校验 `user.role === 'admin'` |
| 概览 | 运营总览 | `/` | `GET /api/v1/admin/overview` | 指标卡片网格（注册用户/活跃账号、平台额度/冻结账户、用户助手总数、进行中任务、超步强停、工具拦截、缓存命中率）+ 快捷入口 |
| 账号准入 | 用户管理 | `/users` | `GET /api/v1/admin/users`<br>`PATCH /api/v1/admin/users/:id` | 搜索 + 表格 + 角色/停用启停操作 |
| 账号准入 | 额度管理 | `/credits` | `GET /api/v1/admin/credits/accounts`<br>`GET /api/v1/admin/credits/accounts/:user_id/ledger`<br>`POST /api/v1/admin/credits/accounts/:user_id/entries` | 账户列表 + 状态筛选 + 发放/扣减弹窗 + 流水明细抽屉 |
| 助手与运行 | 助手模板 | `/templates` | `GET / POST / PATCH / DELETE /api/v1/admin/assistant-templates` | 模板列表 + 结构化编辑抽屉（名称、简介、系统提示词、默认模型与思考深度、联网开关、审核策略、排序） |
| 助手与运行 | 运行记录 | `/runs` | `GET /api/v1/admin/runs`<br>`GET /api/v1/admin/runs/:id/trace` | 状态/最小步数筛选 + 运行列表 + 时间线追踪抽屉（含折叠诊断信息） |
| 助手与运行 | 工具审核 | `/tool-calls` | `GET /api/v1/admin/tool-calls` | 审核决策筛选 + 调用记录表 + 审核原因与参数详情抽屉 |
| 助手与运行 | 桌面实例 | `/desktops` | `GET /api/v1/admin/desktops` | 实例列表 + 搜索/状态筛选 + 详情与折叠诊断信息抽屉 |
| 安全与配置 | 风控策略 | `/risk-policies` | `GET /api/v1/admin/risk-policies`<br>`POST /api/v1/admin/risk-policies/dispatch` | 4 标签结构化表单 + 历史版本抽屉 + 危险发布确认 |
| 安全与配置 | 安全审计 | `/audit-logs` | `GET /api/v1/admin/audit-logs` | 动作/级别/结果/时间范围筛选 + 审计表 + 详情与折叠诊断信息 |
| 安全与配置 | 模型与服务商 | `/providers` | `GET / POST / PATCH / DELETE /api/v1/admin/providers`<br>`GET / POST / PATCH / DELETE /api/v1/admin/models` | 服务商与模型分层配置、连接测试、停用与删除二次确认 |
| 安全与配置 | 系统参数 | `/settings` | `GET / PATCH /api/v1/admin/settings` | 分组结构化业务参数表单（对话/审核/记忆整理/上下文摘要/阶段摘要/向量模型与运行保护阈值） |

---

## 七、目录结构、请求层与鉴权规范

### 7.1 推荐目录结构（`frontend/admin/src/`）

```text
src/
├── app/
│   ├── layout.tsx                   # 根布局（挂载 ArcoProvider、中文 lang="zh-CN"）
│   ├── globals.css                  # 全局样式与 Arco 主题变量微调
│   ├── login/page.tsx               # 管理员登录页
│   ├── (console)/                   # 需管理员登录态的后台路由组
│   │   ├── layout.tsx               # AdminShell（Arco Layout + 侧栏导航 + 鉴权守卫）
│   │   ├── page.tsx                 # 运营总览
│   │   ├── users/page.tsx
│   │   ├── invites/page.tsx
│   │   ├── templates/page.tsx
│   │   ├── runs/page.tsx
│   │   ├── tool-calls/page.tsx
│   │   ├── risk-policies/page.tsx
│   │   ├── audit-logs/page.tsx
│   │   └── settings/page.tsx
│   └── api/                         # BFF Route Handlers（可选，用于 HttpOnly Cookie 转发后端）
├── components/
│   ├── providers/arco-provider.tsx  # React 19 adapter + arco.css + ConfigProvider(zhCN)
│   ├── layout/admin-shell.tsx       # 侧栏、顶栏、面包屑、管理员菜单
│   └── common/                      # 公共业务封装（诊断信息折叠面板、用户远程选择器等）
├── features/                        # 按业务域拆分的页面客户端组件与表单弹窗
│   ├── overview/
│   ├── users/
│   ├── invites/
│   ├── templates/
│   ├── runs/
│   ├── tool-calls/
│   ├── risk-policies/
│   ├── audit-logs/
│   └── settings/
├── lib/
│   ├── api/                         # 统一 HTTP Client、Token 刷新、错误码映射、各域 API 函数
│   ├── formatters/                  # 3.2 全部枚举/工具名中文映射、时间/数字/百分比格式化
│   └── types/                       # 与 docs/api/openapi.yaml 对齐的 TypeScript 类型定义
└── proxy.ts                         # Next.js 16 请求级路由拦截（未登录跳转 /login）
```

### 7.2 认证、代理与错误处理约束

1. **会话安全**：
   - 登录调用 `POST /api/v1/auth/login`（`platform: "admin_web"`）；收到响应后若 `user.role !== 'admin'`，立即拒绝进入后台并调用登出或清理会话。
   - **优先推荐 BFF HttpOnly Cookie 模式**（通过 `src/app/api/auth/*` 与 `src/app/api/backend/[...path]` 转发至 `BACKEND_API_URL`，由服务端持有并轮换 `access_token` / `refresh_token`，避免 Token 落入 `localStorage`）；遇到 `401` 时自动静默调用 `/api/v1/auth/refresh` 轮换一次，刷新失败则跳转 `/login`。
2. **统一错误翻译层**：
   - 后端统一返回 `{ "code": "...", "error": "..." }`；前端在 `src/lib/api/error-map.ts` 中统一把 `code`（`invalid_input`、`unauthorized`、`forbidden`、`not_found`、`conflict`、`internal_error`）和常见校验错误翻译为面向管理员的中文提示，**禁止**把原始英文 `err.Error()` 直接弹窗给用户。
3. **只读诊断组件规范**：
   - 所有详情抽屉（运行追踪、工具审核、安全审计）统一复用 `<DiagnosticSection />` 组件：默认折叠（Arco `Collapse`），展开后以 `Descriptions` 展示追踪编号、请求编号、哈希校验或格式化原始数据并提供一键复制。

---

## 八、开发与提交前自检清单（【强制】）

每完成一个页面或功能模块，提交代码前必须逐项确认：

- [ ] **组件纯粹性**：全部基础组件与图标均来自 `@arco-design/web-react`，无第三方 UI 库混用，React 19 适配补丁正常工作（`Message` / `Modal.confirm` 无控制台报错）。
- [ ] **零“念代码”扫描**：页面截图及代码中不存在裸露 UUID 主标题/输入框、英文枚举直出、Schema 字段括号、JSON 原始编辑框、`Temporal`/`Kafka`/`Outbox`/`PostgreSQL`/`Xray` 等后端实现术语。
- [ ] **极简文案检查**：页面顶部无科普大段横幅，常规表单项/指标卡/开关下方无废话解释；所有危险操作均具备清晰简短的二次确认后果提示。
- [ ] **配置页合规**：`/settings` 与 `/risk-policies` 均为结构化业务表单，模型容量/推理强度/正则规则均有前端校验。
- [ ] **契约与质量检查**：在 `frontend/admin/` 下执行 `pnpm lint`、`pnpm exec tsc --noEmit` 与 `pnpm build` 全部通过，无 TypeScript `any` 泛滥或 ESLint 报错。
