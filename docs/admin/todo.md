# Yuki 管理后台（`frontend/admin`）开发 Todo

> **前端开发规范**：[docs/admin/frontend-guidelines.md](frontend-guidelines.md) · **接口契约**：[docs/api/openapi.yaml](../api/openapi.yaml) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **状态**：**Round 1 全部页面与 BFF 底座开发完成**（`tsc --noEmit`、`eslint`、`next build` 全绿，零错误零警告）。

---

## 一、任务总清单

### A. 底座、Arco Design 与 BFF 鉴权
- [x] 安装 `@arco-design/web-react`（`^2.66.19`）并配置 React 19 兼容补丁（`@arco-design/web-react/es/_util/react-19-adapter`）与中文 `ConfigProvider`
- [x] 整理 `globals.css`、`layout.tsx` 与环境变量模板 `frontend/admin/.env.example`，兼容 Next.js 16 + Turbopack + Tailwind v4
- [x] 实现 BFF 鉴权与后端代理（`src/app/api/auth/{login,logout,me}/route.ts`、`src/app/api/backend/[...path]/route.ts`、`src/proxy.ts`），支持 HttpOnly Cookie 会话与 401 自动轮换刷新 Token
- [x] 实现统一类型契约（`src/lib/types/admin.ts`）、API 客户端与中文错误映射（`src/lib/api/`）、全量后端枚举/工具名中文映射（`src/lib/formatters/labels.ts`）
- [x] 实现公共组件：后台导航框架 `AdminShell`、折叠「技术诊断信息」组件 `DiagnosticSection`、用户远程搜索选择器 `UserSelect` 及用户目录解析 Hook `useUserDirectory`

### B. 业务页面（全部遵循 Arco Design、零“念代码”与界面自表达规范）
- [x] 登录页 `/login`（含非管理员角色拦截提示与会话自动吊销）
- [x] 运营总览 `/`（核心指标卡片 + 缓存命中进度 + 快捷入口）
- [x] 用户管理 `/users`（搜索、角色变更、账号停用/启用危险二次确认、禁止自锁）
- [x] 邀请码管理 `/invites`（列表、批量生成与批量复制、启停/编辑、核销明细抽屉、删除确认）
- [x] 助手模板 `/templates`（模板列表、结构化新增/编辑抽屉、删除确认）
- [x] 运行记录 `/runs`（状态/最小步数筛选、运行列表、含工具调用与系统提醒的运行追踪抽屉）
- [x] 工具审核 `/tool-calls`（审核决策筛选、调用记录表、审核原因与参数详情抽屉）
- [x] 风控策略 `/risk-policies`（5 大业务 Tab 结构化表单、正则实时校验、单用户专项限制使用 `UserSelect`、历史版本抽屉与一键载入草稿、发布危险二次确认）
- [x] 安全审计 `/audit-logs`（操作人远程搜索/动作/级别/结果/时间范围筛选、控制面审计表与详情抽屉）
- [x] 系统参数配置 `/settings`（默认模型与思考深度、上下文容量与自动压缩、长对话运行保护结构化分组表单与保存确认）

### C. 验证与交付
- [x] 在 `frontend/admin/` 下通过 `pnpm exec tsc --noEmit`、`pnpm lint`、`pnpm build`
- [x] 逐页核查黑名单禁用词、冗余说明文案与危险操作确认，按功能原子化提交

---

## 二、开发轮次记录（Round Logs）

### Round 1 — 2026-12-02

#### 本轮计划（Plan）
从零落地完整可用的 `frontend/admin`（Next.js 16 + React 19 + Arco Design），100% 对接后端现有 `/api/v1/auth/*` 与 `/api/v1/admin/*` 接口并严格遵守 [docs/admin/frontend-guidelines.md](frontend-guidelines.md)：

1. **依赖与基础配置**：
   - 安装 `@arco-design/web-react`；
   - 新增 `frontend/admin/.env.example`（配置 `BACKEND_API_URL`）；
   - 更新 `frontend/admin/src/app/layout.tsx`、`frontend/admin/src/app/globals.css`，删除默认 Next.js 模板主页。
2. **BFF 鉴权、代理与核心基础层**：
   - 新增 `src/lib/server/backend.ts`、`src/app/api/auth/{login,logout,me}/route.ts`、`src/app/api/backend/[...path]/route.ts`、`src/proxy.ts`；
   - 新增 `src/lib/types/admin.ts`、`src/lib/api/{client,error-map,admin}.ts`、`src/lib/formatters/labels.ts`；
   - 新增 `src/components/providers/arco-provider.tsx`、`src/components/layout/admin-shell.tsx`、`src/components/common/{diagnostic-section,user-select}.tsx`、`src/hooks/use-user-directory.ts`。
3. **10 个页面（登录 + 9 个管理后台业务路由）**：
   - `/login`、`/`、`/users`、`/invites`、`/templates`、`/runs`、`/tool-calls`、`/risk-policies`、`/audit-logs`、`/settings` 及 `/not-found`。
4. **质量检查与提交**：
   - 运行 `pnpm exec tsc --noEmit`、`pnpm lint`、`pnpm build` 验证零报错并按模块原子提交。

#### 本轮改动
1. **Arco Design 底座、BFF 鉴权与共享基础设施**：
   - 安装 `@arco-design/web-react` `^2.66.19`，在 `src/components/providers/arco-provider.tsx` 挂载 React 19 兼容补丁（`react-19-adapter`）、全局 `arco.css` 与中文 `ConfigProvider`；
   - 新增 `frontend/admin/.env.example`，重构 `src/app/layout.tsx`（去 Google Fonts 远程拉取，使用原生中文系统字体栈）、`src/app/globals.css`、`src/app/not-found.tsx`，移除旧模板 `src/app/page.tsx`；
   - 实现 Next.js 16 BFF 代理与会话层：`src/lib/server/backend.ts`、`src/app/api/auth/{login,logout,me}/route.ts`（非管理员角色自动吊销会话并拒绝写 Cookie）、`src/app/api/backend/[...path]/route.ts`（路径白名单 + 401 自动静默轮换 Refresh Token 并重试）、`src/proxy.ts`（未登录请求重定向至 `/login`）；
   - 实现强类型定义 `src/lib/types/admin.ts`、统一客户端与错误翻译 `src/lib/api/{client,error-map,admin}.ts`、全量中文业务枚举与 27 个内置/MCP 工具名映射 `src/lib/formatters/labels.ts`；
   - 实现后台导航框架 `src/components/layout/admin-shell.tsx`、默认折叠「技术诊断信息」面板 `src/components/common/diagnostic-section.tsx`、远程用户搜索选择器 `src/components/common/user-select.tsx` 与用户可读名解析 Hook `src/hooks/use-user-directory.ts`。
2. **账号准入与运营总览（`/login`、`/`、`/users`、`/invites`）**：
   - `src/features/auth/login-view.tsx` + `src/app/login/page.tsx`（`<Suspense>` 包裹兼容 `cacheComponents`）；
   - `src/features/overview/overview-view.tsx` + `src/app/(console)/page.tsx`；
   - `src/features/users/users-view.tsx` + `src/app/(console)/users/page.tsx`（角色切换与启停均带危险二次确认且禁止误操作当前自身账号）；
   - `src/features/invites/invites-view.tsx` + `src/app/(console)/invites/page.tsx`（支持单码自定义/批量生成、批量复制结果弹窗、启停/编辑、核销记录抽屉、删除确认）。
3. **助手模板、运行追踪与工具审核（`/templates`、`/runs`、`/tool-calls`）**：
   - `src/features/templates/templates-view.tsx` + `src/app/(console)/templates/page.tsx`（全结构化模型与工具策略表单抽屉，无原始 JSON）；
   - `src/features/runs/runs-view.tsx` + `src/app/(console)/runs/page.tsx`（运行状态/最小步数筛选、用户可读名展示、工具调用与系统上下文提醒双标签追踪抽屉 + 折叠诊断信息）；
   - `src/features/tool-calls/tool-calls-view.tsx` + `src/app/(console)/tool-calls/page.tsx`（审核决策筛选、中文工具名展示与详情抽屉）。
4. **风控策略、安全审计与系统参数（`/risk-policies`、`/audit-logs`、`/settings`）**：
   - `src/features/risk-policies/risk-policies-view.tsx` + `src/app/(console)/risk-policies/page.tsx`（工具调用管控、沙箱网络限制、沙箱隔离防护、模型调用留痕、单用户专项限制 5 面板结构化表单；支持正则语法实时校验、远程搜索选用户、历史快照抽屉载入草稿与发布危险确认）；
   - `src/features/audit-logs/audit-logs-view.tsx` + `src/app/(console)/audit-logs/page.tsx`（操作人远程搜索、动作/级别/结果/时间范围多维筛选、可读审计摘要与折叠哈希/追踪诊断面板）；
   - `src/features/settings/settings-view.tsx` + `src/app/(console)/settings/page.tsx`（默认模型与 6 档思考深度、272k/128k/80% 上下文压缩与 500+50 步数保护结构化卡片表单与保存确认）。
5. **验证结果**：
   - `pnpm --dir frontend/admin exec tsc --noEmit`：PASS（0 errors）
   - `pnpm --dir frontend/admin lint`：PASS（0 errors, 0 warnings，全部通过 React 19 `react-hooks/set-state-in-effect` 与 Next.js 规则检查）
   - `pnpm --dir frontend/admin build`：PASS（Next.js 16.4.6 Turbopack + `cacheComponents` + `partialPrefetching` 编译 2.7s，16/16 页面及 `proxy.ts` 全部构建通过）

#### 距离架构设计提案与规范的差距
1. **真实联调与浏览器视觉验收待执行**：当前尚未启动后端 `cmd/api` 与 Docker 中间件栈执行真实账号登录、各业务 CRUD、Token 401 静默刷新与界面视觉截图验收。
2. **部分列表接口的分页总数能力依赖后端增量补齐**：后端 `/admin/invite-codes`、`/admin/runs`、`/admin/tool-calls`、`/admin/audit-logs` 目前仅返回 `{ items }` 未返回 `total`，前端暂采用 Arco `simple` 分页（上/下一页）兜底，后续后端补充 `total` 后可无痛切回完整页码跳转。
3. **大规模用户场景下的关联显示优化**：当前通过 `useUserDirectory` 缓存前 200 位用户将运行记录、工具审核、安全审计和单用户风控中的内部用户标识转为可读昵称/用户名；当平台用户规模超过 200 人时，建议后端在对应列表接口直接返回关联的用户展示信息或补充按 ID 批量查询接口。
4. **前端自动化组件/E2E 测试待补充**：当前完成了 TypeScript、ESLint 与生产构建验证，尚未引入 Vitest/Playwright 对关键表单校验与 BFF 鉴权刷新链路做自动化测试。

---

### Round 2（真实后端联调与 Next.js 16 配置修复）— 2026-12-02

#### 本轮改动
1. **修复 Next.js 16 开发模式两个真实集成问题（`frontend/admin/next.config.ts`）**：
   - 关闭 `experimental.agentFeedback`，避免 `next dev` 自动改写受控的 `frontend/admin/AGENTS.md`；
   - 移除 `cacheComponents: true` 与 `partialPrefetching: true`：由于管理后台全部受保护页面均为基于 HttpOnly Cookie 的动态鉴权界面且 `AdminShell` 在鉴权检查期间返回加载态，启用实验性 `partialPrefetching` 会触发 Next.js 16 `instant-unrendered-segment` 报错；移除后全部 10 个路由开发与生产模式均零错误零告警。
2. **真实前后端 BFF 全链路联调通过**：
   - 启动 `frontend/admin`（`http://localhost:3001`）对接真实 `cmd/api`（`http://localhost:8080`）：验证未登录重定向 `/ -> /login`、管理员登录签发 `dot_admin_access` / `dot_admin_refresh` HttpOnly Cookie、非管理员账号登录返回 403 并自动吊销临时会话；
   - 全部 9 个受保护页面（`/`、`/users`、`/invites`、`/templates`、`/runs`、`/tool-calls`、`/settings`、`/risk-policies`、`/audit-logs`）SSR 返回 200 且 dev 日志零错误；
   - 全部 `/api/backend/admin/*` BFF 代理读写与 CRUD（邀请码生成、助手模板增改删、风控策略下发联动 Xray、审计日志回显）实测通过；
   - `pnpm --dir frontend/admin exec tsc --noEmit`、`pnpm --dir frontend/admin lint`、`pnpm --dir frontend/admin build` 全部通过。

#### 距离架构设计提案与规范的差距
1. **浏览器端交互视觉与自动化 E2E 回归待补齐**：服务端 SSR 与 BFF 接口全链路已真机实测通过，后续可引入 Playwright 完成浏览器可视化交互与 Token 401 静默刷新自动化回归。
2. **列表分页 `total` 与大规模用户目录优化**：同 Round 1，待后端补充 `total` 与关联展示信息后升级。

---

### Round 3（模型与服务商配置页 `/providers` 与动态模型选择联动）— 2026-12-02

#### 本轮计划（Plan）
1. 在 `frontend/admin/src/lib/types/admin.ts`、`src/lib/api/admin.ts`、`src/lib/formatters/labels.ts` 补齐 Provider（大模型 / 联网搜索 Tavily）、模型目录及连接测试的类型契约、API 封装与中文标签（含对应审计动作翻译）。
2. 在侧栏 `src/components/layout/admin-shell.tsx` 的「安全与配置」分组新增「模型与服务商」（`/providers`）入口。
3. 新增 `src/features/providers/providers-view.tsx` 与 `src/app/(console)/providers/page.tsx`：全 Arco Design、零代码术语，通过 Tabs 分区管理「大模型服务商」「模型目录」「联网搜索服务（Tavily）」，支持新增/编辑（密钥掩码、留空保留原密钥）、在线测试连接、设为默认与删除危险二次确认。
4. 升级 `src/features/settings/settings-view.tsx`（增加向量检索模型配置并将各角色模型升级为实时拉取的模型下拉，兼容手动输入）与 `src/features/templates/templates-view.tsx`（默认模型联动实时模型列表）。
5. 完成 `tsc --noEmit`、`eslint`、`next build` 与真实前后端 BFF 联调验证。

#### 本轮改动
1. **类型、接口、错误映射与导航更新**：
   - `frontend/admin/src/lib/types/admin.ts`、`src/lib/api/admin.ts`、`src/lib/formatters/labels.ts`、`src/lib/api/error-map.ts`、`src/app/api/backend/[...path]/route.ts`：补齐服务商（大模型 + 联网搜索 Tavily）、模型目录、在线测试连接与控制面审计动作翻译；
   - `frontend/admin/src/components/layout/admin-shell.tsx` & `src/features/overview/overview-view.tsx`：新增「模型与服务商」（`/providers`）侧栏入口与总览快捷入口。
2. **新增「模型与服务商」配置页（`/providers`）**：
   - `frontend/admin/src/features/providers/providers-view.tsx` & `src/app/(console)/providers/page.tsx`：全 Arco Design 三标签结构（「大模型服务商」「模型目录」「联网搜索服务」），支持新增/编辑（密钥脱敏提示、留空保留原密钥、勾选清除密钥）、在线「测试」连接并显示延迟与发现模型数、设为默认、启停开关与删除危险二次确认。
3. **升级 `/settings` 与 `/templates` 模型选择联动**：
   - `frontend/admin/src/features/settings/settings-view.tsx`：将默认对话/审核/记忆整理/摘要模型升级为实时拉取的模型下拉（支持搜索与自定义输入），并新增「记忆向量检索模型」配置；
   - `frontend/admin/src/features/templates/templates-view.tsx`：模板默认模型同步升级为实时模型下拉。
4. **验证结果**：
   - `pnpm --dir frontend/admin exec tsc --noEmit`：PASS（0 errors）
   - `pnpm --dir frontend/admin lint`：PASS（0 errors, 0 warnings）
   - `pnpm --dir frontend/admin build`：PASS（17/17 路由构建通过）
   - 真机联调：`/providers`、`/settings`、`/templates` SSR 200 且 dev 日志零错误，全量 BFF CRUD 与实时连接测试 16/16 PASS。

#### 距离架构设计提案与规范的差距
1. **一键从上游导入模型目录**：当前支持手动添加模型与测试连接时展示发现模型数，后续可增加“从上游 `/models` 列表勾选批量导入”快捷弹窗以进一步减少手工录入。
2. **浏览器自动化 E2E 测试**：同 Round 2，待后续引入 Playwright 覆盖交互回归。

---

### Round 4（全量替换管理后台品牌 Logo 与 Favicon）— 2026-12-03

#### 本轮计划（Plan）
统一基于仓库 `assets/logo.svg` 替换管理后台全部品牌标识与浏览器图标：
1. **静态品牌与图标资源**：
   - 复制 `assets/logo.svg` 至 `frontend/admin/public/logo.svg` 与 `frontend/admin/src/app/icon.svg`；
   - 由 `assets/logo.svg` 生成多分辨率（16×16、32×32、48×48）`frontend/admin/src/app/favicon.ico` 替换默认 Next.js 图标。
2. **控制台与登录页 Logo 替换**：
   - 更新 `frontend/admin/src/components/layout/admin-shell.tsx`（侧栏折叠/展开顶部品牌标志）与 `frontend/admin/src/features/auth/login-view.tsx`（登录卡片顶部品牌标志），将原字母 `Y` 占位块替换为 `/logo.svg`。
3. **验证**：执行 `tsc --noEmit`、`eslint` 与 `next build` 全量通过。

#### 本轮改动
1. **静态品牌与图标资源替换**：
   - 同步 `assets/logo.svg` 至 [public/logo.svg](../../frontend/admin/public/logo.svg) 与 [src/app/icon.svg](../../frontend/admin/src/app/icon.svg)；
   - 基于 `assets/logo.svg` 重新生成多分辨率（16×16、32×32、48×48）圆角 [src/app/favicon.ico](../../frontend/admin/src/app/favicon.ico) 替换默认 Next.js 图标。
2. **界面品牌 Logo 替换**：
   - 更新 [admin-shell.tsx](../../frontend/admin/src/components/layout/admin-shell.tsx) 侧栏顶部与 [login-view.tsx](../../frontend/admin/src/features/auth/login-view.tsx) 登录卡片顶部，将字母 `Y` 占位块替换为 `next/image` 渲染的 `/logo.svg`（`unoptimized` 保持 SVG 矢量清晰）。
3. **验证结果**：
   - `pnpm --dir frontend/admin exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/admin lint`：**PASS**（0 errors, 0 warnings）
   - `pnpm --dir frontend/admin build`：**PASS**（18/18 路由构建通过，含 `/icon.svg`）。

#### 距离架构设计提案与规范的差距
1. **一键从上游导入模型目录**：同 Round 3。
2. **浏览器自动化 E2E 测试**：同 Round 2/3，待后续引入 Playwright 覆盖交互回归。

---

### Round 5（邀请码删除提示）— 2026-12-05

#### 本轮计划

- 在 `src/features/invites/invites-view.tsx` 说明删除后邀请码立即失效，使用记录继续留存。

#### 本轮改动

- 更新邀请码删除确认，说明失效及核销历史保留。管理端 TypeScript 检查和 ESLint 通过。

#### 距离架构设计提案与规范的差距

- 浏览器操作确认流程尚未重跑端到端测试。
