# Dot 客户端（`frontend/app`）分阶段开发计划

> **产品与视觉规范**：[docs/app/design-and-guidelines.md](design-and-guidelines.md)  
> **接口与实时协议**：[docs/api/openapi.yaml](../api/openapi.yaml) · [docs/api/ws-events.yaml](../api/ws-events.yaml)  
> **定位**：面向终端用户的苹果风 **「Telegram + 自定义 MCP + 定时任务」** App；Android 优先打磨，架构天然兼容后续 iOS 维护。  
> **状态**：**Round 1（Stage 1 → Stage 4）全部代码落地完成**（`tsc --noEmit`、`expo lint`、`expo-doctor` 全量通过）。

---

## 阶段总览（Stage 1 → Stage 4）

| 阶段 | 核心目标 | 核心交付物 | 状态 |
| :--- | :--- | :--- | :---: |
| **Stage 1** | **苹果风视觉底座 + 实时通信与认证** | 液态玻璃/岛屿/果冻/Bento 基础组件库、SecureStore 鉴权与自动刷新、WebSocket 实时同步与 `sync/delta` 补齐、登录与邀请码注册 | 已完成 |
| **Stage 2** | **Telegram 核心聊天闭环** | 消息列表（置顶玻璃岛 + 实时状态 + 未读角标 + 长按玻璃菜单）、对话页（灵动状态岛 + 连续短气泡聚合与果冻入场 + 悬浮玻璃输入岛 + 图片/文件上传与预览 + 开启新话题） | 已完成 |
| **Stage 3** | **发现精选、助手资料 Bento 与定时任务** | 发现页预置助手 Bento 精选、新建/编辑助手、助手资料 Bento 页、可视化定时任务管理（单次/每天/每周/每月，零原始 Cron）、极简「助手记忆」查看与删除 | 已完成 |
| **Stage 4** | **自定义 MCP 扩展、我的 Bento 页与 Android 打磨** | 自定义 MCP 管理页（新增/编辑/启停/删除/工具清单 + 助手绑定）、个人中心 Bento 页（资料编辑、Expo Push 通知绑定、浅/深色切换、安全退出）、Android 沉浸配置与全量静态检查 | 已完成 |

---

## 详细拆解清单

### Stage 1：苹果风设计系统底座 + 实时通信与认证

1. **SDK 58 依赖与配置**
   - [x] 通过 `expo install` 安装匹配依赖：`expo-blur`、`expo-linear-gradient`、`expo-haptics`、`@expo/vector-icons`、`expo-secure-store`、`@react-native-async-storage/async-storage`、`expo-clipboard`、`expo-image-picker`、`expo-document-picker`、`expo-file-system`、`expo-notifications` 与 `eslint-config-expo`
   - [x] 更新 `frontend/app/app.json`（名称 `Dot`、Android `softwareKeyboardLayoutMode: resize`、深浅色启动屏）与 `frontend/app/.env.example`（`EXPO_PUBLIC_API_URL`）
2. **苹果风 UI 原语库（`src/theme/` & `src/components/`）**
   - [x] `src/theme/tokens.ts` & `theme-provider.tsx`：浅/深色苹果色板、氛围微光渐变底色、同心圆角阶梯、字阶与 `tabular-nums`
   - [x] `src/theme/motion.ts`：Reanimated 4 弹簧预设（`SPRING_JELLY_PRESS`、`SPRING_ISLAND_MORPH`、`SPRING_BUBBLE_POP`、`SPRING_JELLY_SQUISH`）
   - [x] `src/components/glass/glass-stage.tsx`：单页共享 `BlurTargetView` + 氛围渐变画布 + 同级 `overlay` 叠加架构（防 Android 模糊自引用循环）
   - [x] `src/components/glass/liquid-glass-surface.tsx`：Android `BlurView`（`dimezisBlurViewSdk31Plus`）+ 染色层 + 镜面高光边；iOS 26+ 自动切换原生 `GlassView`
   - [x] `src/components/glass/jelly-pressable.tsx`：Reanimated 4 `.set()` 非等比果冻按压回弹 + 轻触感反馈（禁用 `android_ripple`）+ 减弱动态无障碍降级
   - [x] `src/components/glass/bento-card.tsx`、`glass-modal.tsx`、`live-island.tsx`、`floating-island-dock.tsx`
   - [x] `src/components/ui/{app-icon,avatar-badge,glass-input}.tsx`：Android `Ionicons` / iOS SF Symbols 统一图标层
3. **API、安全会话与 WebSocket 引擎（`src/lib/` & `src/stores/`）**
   - [x] `src/lib/types/api.ts`、`src/lib/api/{client,error-map,dot}.ts`、`src/lib/ws/client.ts`、`src/lib/formatters/chat.ts`
   - [x] `src/stores/{auth-store,chat-store}.tsx`
4. **认证体验（`src/app/(auth)/`）**
   - [x] `/login` 与 `/register`（邀请码注册）：氛围画布 + 悬浮液态玻璃卡片 + 果冻切页（无任何服务器地址调试框）

---

### Stage 2：Telegram 核心聊天闭环

1. **消息列表页（`src/app/(tabs)/index.tsx`）**
   - [x] `sync/bootstrap` 初始化、搜索胶囊、置顶助手横向液态玻璃头像岛、联系人实时状态与果冻未读角标、长按液态玻璃菜单（置顶/资料/删除确认）
2. **核心对话页（`src/app/chat/[id].tsx`）**
   - [x] 顶部悬浮导航岛 + 灵动状态岛 `LiveIsland`（实时工具进展 + 一键停止回答）
   - [x] `src/components/chat/message-bubble.tsx`：连续短气泡聚合圆角、果冻弹入、图片签名加载与全屏灯箱、文件卡片、网页来源芯片、优雅「新话题」分割线、长按复制与失败重发
   - [x] `src/components/chat/glass-composer.tsx`：悬浮液态玻璃输入岛、相册/拍照/文件上传、快捷开启新话题与定时提醒入口

---

### Stage 3：发现精选、助手资料 Bento 与定时任务

1. **发现页（`src/app/(tabs)/explore.tsx`）与新建助手（`src/app/assistant/new.tsx`）**
   - [x] 预置助手模板 Bento 精选大卡与双列网格、液态玻璃预览弹窗一键开始聊天、自定义新建助手（人设、思考风格、联网开关、MCP 绑定）
2. **助手资料 Bento 页（`src/app/assistant/[id]/index.tsx`）与编辑页（`edit.tsx`）**
   - [x] `2×1` 联系人名片主卡 + `1×1` 定时任务/MCP 扩展/联网开关/助手记忆 Bento 磁贴 + MCP 快速勾选 Sheet + 开启新话题/删除确认
3. **定时任务（`schedules.tsx`）与极简助手记忆（`memory.tsx`）**
   - [x] Apple 闹钟风可视化定时任务管理（每天/每周/每月/单次 + 大号时钟步进与快捷时间，零原始 Cron 语法）
   - [x] 极简「助手记忆」查看与删除（零 L1/L2/L3 术语）

---

### Stage 4：自定义 MCP 扩展、个人中心 Bento 与 Android 质感收口

1. **自定义 MCP 扩展管理（`src/app/mcp/index.tsx`）**
   - [x] 新增/编辑/启停/删除自定义 MCP 服务，安全提交访问令牌与自定义请求头（不回显明文），自动匹配展示可用能力标签
2. **我的页（`src/app/(tabs)/profile.tsx`）**
   - [x] Bento 布局个人资料主卡（可编辑昵称）、自定义 MCP 亮点大卡、Expo Push 消息通知开关、助手数磁贴、浅/深色/跟随系统即时切换、安全退出确认
3. **清理与静态验证**
   - [x] 清理旧模板遗留演示文件，配置 `eslint.config.js`，通过 `tsc --noEmit`、`expo lint`、`expo-doctor`（20/20）

---

## 开发轮次记录（Round Logs）

### Round 1 — 2026-12-02

#### 本轮计划（Plan）
按 Stage 1 → Stage 4 完整落地 `frontend/app`（Android 优先苹果风 Telegram + 自定义 MCP + 定时任务客户端），每完成一个 Stage 执行静态检查并原子化提交。

#### 本轮改动
1. **Stage 1（苹果风视觉底座 + API/WS + 认证）**：
   - 安装 11 个 Expo SDK 58 兼容依赖及 `eslint-config-expo`，更新 `app.json` 与 `.env.example`；
   - 实现 `src/theme/{tokens,motion,theme-provider}.tsx`、`src/components/glass/{glass-stage,liquid-glass-surface,jelly-pressable,bento-card,floating-island-dock,glass-modal,live-island}.tsx`、`src/components/ui/{app-icon,avatar-badge,glass-input}.tsx`；
   - 实现 `src/lib/types/api.ts`、`src/lib/api/{client,error-map,dot}.ts`、`src/lib/ws/client.ts`、`src/lib/formatters/chat.ts`、`src/stores/{auth-store,chat-store}.tsx`；
   - 实现 `src/app/_layout.tsx`、`src/app/(auth)/{_layout,login,register}.tsx`、`src/app/(tabs)/_layout.tsx`（`FloatingIslandDock` 置于 `GlassStage` 同级 `overlay` 实现 Android 真背景毛玻璃折射）。
2. **Stage 2（Telegram 核心聊天闭环）**：
   - 实现 `src/app/(tabs)/index.tsx`、`src/app/chat/[id].tsx`、`src/components/chat/{message-bubble,glass-composer}.tsx`。
3. **Stage 3（发现精选 + 助手资料 Bento + 可视化定时任务 + 极简记忆）**：
   - 实现 `src/app/(tabs)/explore.tsx`、`src/app/assistant/new.tsx`、`src/app/assistant/[id]/{index,edit,schedules,memory}.tsx`。
4. **Stage 4（自定义 MCP + 我的 Bento 页 + 清理与验证）**：
   - 实现 `src/app/mcp/index.tsx`、`src/app/(tabs)/profile.tsx`，清理旧模板演示组件与样式文件。
5. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app lint`：**PASS**（0 errors, 0 warnings，全部兼容 React Compiler 与 Reanimated 4 `.set()` 规范）
   - `pnpm --dir frontend/app dlx expo-doctor`：**PASS**（20/20 checks passed）
   - 黑名单技术术语扫描：**CLEAN**

#### 距离完整交付的差距
1. **Android 真机/模拟器实测与视觉调优待执行**：目前已完成全部代码、静态类型、ESLint 与 `expo-doctor` 校验，但尚未在真实 Android 12+ 设备/模拟器上启动 Development Build（`npx expo run:android`）与运行中后端进行实机端到端联调（检验 `BlurView` 模糊强度、键盘弹起过渡手感、推送通知到达与大图加载体验）。
2. **大文件 3 步预签名上传分支待按需补充**：当前 `GlassComposer` 已接入 `POST /api/v1/media/upload`（覆盖 20 MB 以内绝大多数图片与文档）；若后续需支持 >20 MB 大附件，可在 `GlassComposer` 中按 `fileSize > 20MB` 分流至 `uploads/init` → RustFS PUT → `uploads/{id}/complete`。
3. **离线本地消息持久化与 Markdown 富文本渲染**：当前消息缓存位于内存并通过断线 `sync/delta` 实时补齐；后续可按需接入 SQLite 本地缓存与轻量聊天气泡内代码块/加粗 Markdown 排版，以及后续在 iOS 真机上验证原生 `GlassView` 与 `SymbolView` 表现。
