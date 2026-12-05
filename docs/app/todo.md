# Yuki 客户端（`frontend/app`）分阶段开发计划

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

---

### Round 2（Android 真机验收视觉重构：去 AI-slop 背景 + 严格同心圆角 + 零嵌套卡片）— 2026-12-02

#### 本轮计划（Plan）
针对 Android 真机验收指出的三项核心视觉问题，全面重构 `frontend/app` 视觉底座与全部 14 个页面：
1. **彻底移除 AI-slop 背景图与伪渐变**：删除 `GlassStage` 中的彩色渐变与紫/蓝氛围圆球，回归纯正苹果系统画布（Light `#F2F2F7` / Dark `#000000`）；实体 Bento 卡改用纯净 `#FFFFFF` / `#1C1C1E`，仅真实悬浮岛屿启用毛玻璃折射，取消廉价渐变按钮改用纯色苹果蓝。
2. **全量强制同心圆角几何（`concentric(outer, inset)`）**：在 `src/theme/tokens.ts` 引入严格计算函数，逐一修正 `BentoCard`、`GlassModal`、`FloatingIslandDock`、`LiveIsland`、`GlassComposer`、`MessageBubble`、`SegmentedPills` 及全量页面的每一处内外圆角关系。
3. **彻底消除多层嵌套卡片**：将登录/注册/新建编辑助手改为单层 iOS Inset Grouped 扁平分割线表单卡 + 画布外置主按钮；助手资料页头像直接落画布、快捷操作升为平级一层 Bento 磁贴；弹窗内列表、时间步进与输入行全部拍平为单层无框布局；消息页置顶区与空状态直接落画布、对话列表收口为单层 Inset Grouped 列表卡。

#### 本轮改动
1. **规范文档固化**：
   - 更新 `frontend/app/AGENTS.md` 与 `docs/app/design-and-guidelines.md`，将「纯净苹果系统画布（禁止 AI-slop 背景图/渐变光球）」、「严格同心圆角公式 `concentric(R_outer, inset)`」、「零嵌套卡片铁律（Max 1 Surface Layer）」写入强制红线。
2. **主题令牌与基础原语重构（`src/theme/` & `src/components/`）**：
   - `src/theme/tokens.ts`：移除 `ambientGradient`、`ambientOrb*`、`accentGradient`、`bubbleMineBgEnd`、`glassBentoTint`、`glassChipTint`、`glassBorderTop/Mid/Bottom`、`glassInnerHighlight`、`inputBg`、`inputBorder` 及散乱圆角字段；新增纯净苹果实体卡令牌（`cardSurface`、`cardBorder`、`fillSubtle`、`fillSecondary`、`glassBorder`）、规范 `Radii` 与 `concentric(outerRadius, inset)` 辅助函数。
   - `src/components/glass/glass-stage.tsx`：移除 `LinearGradient` 与 `orbPrimary`/`orbSecondary`，改为纯平 `palette.canvasBase`。
   - `src/components/glass/liquid-glass-surface.tsx`：非悬浮 `variant="bento"` 直接输出单层实体苹果卡片（零背景模糊与伪镜面高光线）；仅真实悬浮岛屿/弹窗保留实时 `BlurView` / iOS 26 `GlassView` 折射。
   - `src/components/glass/bento-card.tsx`：默认 `radius = Radii.card (24)`、`padding = 14`，开放 `radius` 属性。
   - `src/components/glass/floating-island-dock.tsx`：严格同心几何（`TAB_HEIGHT = 50 -> R = 25`，`DOCK_PAD = 5`，`1px` 玻璃描边 -> `DOCK_OUTER_RADIUS = 31`、`ACTIVE_PILL_RADIUS = 25`）。
   - `src/components/glass/glass-modal.tsx`：统一 `radius = Radii.modal (28)`、`MODAL_PADDING = 16`，导出 `MODAL_INNER_RADIUS = concentric(28, 16) = 12` 供全部弹窗内部按钮与输入框复用；确认弹窗按钮由胶囊改为同心 `12px`。
   - `src/components/glass/live-island.tsx`：展开态 `R = 24`、`pad = 10` -> 内部停止按钮满宽且 `R = concentric(24, 10) = 14`。
   - `src/components/ui/glass-input.tsx`：新增 iOS Inset Grouped 扁平无框输入行 `GroupedInputRow`（发丝线分隔、零内嵌边框盒）；`GlassInput` 移除边框改为无描边 `fillSecondary`（默认同心圆角 `12`）；`SegmentedPills` 支持外部传入 `outerRadius` 并按 `concentric(outerRadius, 3)` 严格推导内胶囊圆角（实现 `24 → 10 → 7` 三重同心）。
   - `src/components/chat/glass-composer.tsx`：移除发送按钮渐变；输入岛改为均匀 `padding: 6` + `36px` 圆按钮 -> `R_outer = 25`（精确同心）；快捷功能盘 `R = 25, pad = 12 -> 12`；附件缩略图 `R = 16, pad = 5 -> 10`。
   - `src/components/chat/message-bubble.tsx`：移除我方气泡渐变改用纯色苹果蓝；图片气泡采用 `MEDIA_INSET = 4` -> `R = concentric(20, 4) = 16`，文件块 `R = concentric(20, 10) = 10`。
3. **全量 12 个页面去嵌套与同心收口（`src/app/`）**：
   - `src/app/(auth)/{login,register}.tsx`：移除 Logo/按钮渐变，改为单层 `BentoCard(padding={0})` + `GroupedInputRow` 扁平表单卡 + 画布外置纯色苹果蓝主按钮。
   - `src/app/(tabs)/index.tsx`：搜索框与 `+` 按钮直接落画布；置顶助手移除外层卡片壳改为纯净头像横向条；聊天列表收口为单层 iOS Inset Grouped 发丝线分组列表；空状态直接落画布；长按操作弹窗改为无灰盒扁平发丝线行。
   - `src/app/(tabs)/explore.tsx`：移除弹窗渐变按钮与非悬浮伪玻璃胶囊；精选标签（`24-16=8`）、自定义助手图标（`24-14=10`）、弹窗按钮（`28-16=12`）全部同心化。
   - `src/app/(tabs)/profile.tsx`：移除渐变按钮；所有 `BentoCard(padding={14})` 内部图标块统一 `10px` 同心圆角，外观切换 `SegmentedPills` 采用 `24 → 10 → 7` 三重同心，编辑昵称弹窗按钮同心 `12px`。
   - `src/app/chat/[id].tsx`：修正顶部悬浮头像胶囊内边距为 `paddingLeft: 5, paddingVertical: 5`（高度 `44px` 含 `1px` 边框 -> 内圆弧 `21 - 5 = 16`，与 `32px` 圆形头像精确同心）。
   - `src/app/assistant/{new,[id]/edit}.tsx`：改用单层 `BentoCard(padding={0})` + `GroupedInputRow` 扁平表单、扁平发丝线 MCP 勾选行、三重同心 `SegmentedPills` 与画布外置纯色按钮。
   - `src/app/assistant/[id]/index.tsx`：彻底拍平旧版「主卡内套 3 个灰色按钮卡」结构——头像与简介直接落画布，3 个快捷操作升级为平级一层 `BentoCard(radius={18})` 磁贴；2×2 Bento 图标块同心 `10px`；底部操作组与 MCP 弹窗列表全部拍平为发丝线扁平行。
   - `src/app/assistant/[id]/{memory,schedules}.tsx` & `src/app/mcp/index.tsx`：空状态全部脱离卡片直接落画布；记忆页改为标准 iOS 分组标题 + 发丝线列表卡；定时任务弹窗彻底移除嵌套灰色时间盒改用发丝线分隔步进器，`SegmentedPills` 与保存按钮严格同心 `12px`；MCP 卡图标同心 `10px`。
4. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 全量代码扫描确认：`LinearGradient` 仅保留在默认首字母头像圆标（`avatar-badge.tsx`），全站零背景图、零光球渐变、零渐变按钮、零嵌套卡片；Metro（`:8081`）已触发热重载并在 `41ms` 完成零报错打包推送至已连接的 Android 真机。

#### 距离完整交付的差距
1. **待用户 Android 真机人工视觉验收**：已按约定不执行自动截图，等待用户在已连接的 `app.pagefault.dot` 设备上逐页验收纯色画布质感、同心圆角细节与单层卡片层级，再按反馈微调。
2. **大文件 3 步预签名上传与离线本地持久化**：沿用 Round 1 规划，大文件（>20 MB）分片/预签名上传、SQLite 本地消息缓存、气泡内 Markdown 富文本与 iOS 原生 `GlassView` 实机调优留待后续迭代按需补齐。

---

### Round 3（消除 AI-slop 组件描边：去框化浮岛与纯色阶实体卡）— 2026-12-02

#### 本轮计划（Plan）
消除大面积给组件套边框的典型 AI-slop 视觉习惯——不靠生硬描边硬凑层级，而是让悬浮岛屿依托毛玻璃折射与柔和阴影、实体卡片与气泡依托画布色阶差自然分离：
1. **清除令牌与渲染层默认外框描边**：在 `src/theme/tokens.ts` 删除 `cardBorder`、`glassBorder`、`bubblePeerBorder`，改用 `islandShadow` / `sheetShadow`（RN 0.88 原生 `boxShadow`）；在 `src/components/glass/liquid-glass-surface.tsx` 移除非悬浮卡片与悬浮岛屿/弹窗的 `borderWidth` / `borderColor`，悬浮层拆分为外层阴影容器 + 内层圆角毛玻璃裁切容器。
2. **清理页面及组件残留描边**：移除 `(tabs)/index.tsx` 新建按钮、`(tabs)/explore.tsx` 自定义胶囊、`message-bubble.tsx` 对手气泡与网页来源胶囊、`schedules.tsx` 时间步进器的 `borderWidth`；将 `avatar-badge.tsx` 在线圆点切口改用主题 `cardSurface`。
3. **无描边后的同心圆角再校准**：去掉此前为 `1px` 玻璃描边预留的 `+1` 补偿（`FloatingIslandDock` `30 -> 25`、`GlassComposer` `24 -> 18` / `24 -> 12` / `15 -> 10`、`chat/[id].tsx` 顶部胶囊 `padding: 6` 对齐 `32px` 头像）。

#### 本轮改动
1. **规范文档更新**：更新 `frontend/app/AGENTS.md` 与 `docs/app/design-and-guidelines.md`，明确“大面积给组件套边框属于 AI-slop”，统一通过色阶对比、毛玻璃折射与柔和阴影建立层级。
2. **核心渲染与主题去边框**：
   - `src/theme/tokens.ts`：删除 `cardBorder`、`glassBorder`、`bubblePeerBorder`、`glassShadow`；新增 `islandShadow` / `sheetShadow`（RN 0.88 原生 `boxShadow`），微调暗色浮岛染色为 `rgba(36, 36, 40, 0.86)`。
   - `src/components/glass/liquid-glass-surface.tsx`：移除非悬浮 `BentoCard` 的 `hairlineWidth` 描边；移除悬浮岛屿/弹窗的 `1px` 描边与 `elevation`，拆分为外层 `boxShadow` 容器 + 内层 `overflow: 'hidden'` 毛玻璃裁切容器。
   - `src/components/chat/message-bubble.tsx`、`src/app/(tabs)/{index,explore}.tsx`、`src/app/assistant/[id]/schedules.tsx`：彻底移除对手气泡、网页来源胶囊、顶部新建按钮、自定义助手胶囊、时间步进器的 `borderWidth`/`borderColor`。
   - `src/components/ui/avatar-badge.tsx`：在线状态点防粘连切口改用 `palette.cardSurface` 适配深浅色。
3. **无边框同心圆角精确再对齐**：
   - `src/components/glass/floating-island-dock.tsx`：`DOCK_OUTER_RADIUS = 30`、`ACTIVE_PILL_RADIUS = 25`（`30 - 5 = 25`）。
   - `src/components/chat/glass-composer.tsx`：`COMPOSER_OUTER_RADIUS = 24`（`24 - 6 = 18`）、`TRAY_OUTER_RADIUS = 24`（`24 - 12 = 12`）、`ATTACH_OUTER_RADIUS = 15`（`15 - 5 = 10`）。
   - `src/app/chat/[id].tsx`：顶部悬浮头像胶囊 `paddingLeft: 6, paddingVertical: 6`（总高 `44 -> R = 22`，`22 - 6 = 16` 精确对齐 `32px` 头像）。
4. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 全量边框扫描确认：除 `avatar-badge.tsx` 在线圆点切口外，全站零 `borderWidth` / `borderColor`。
   - Metro（`:8081`）已触发热重载推送至已连接的 Android 真机。

#### 距离完整交付的差距
1. **待用户 Android 真机人工验收**：重点由用户在真机上确认无边框悬浮岛屿（`boxShadow` + `BlurView` 组合）在浅色与深色模式下的层次与通透度。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 4（重构一级导航架构与全面提升移动端交互性）— 2026-12-02

#### 本轮计划（Plan）
针对用户真机体验反馈（“交互性几乎为 0；发现页只显示一个新建助手太浪费位置，消息页本身就展示全部助手；定时任务应独立成一级页面”），全链路升级后端接口与移动端交互：
1. **后端新增全局定时任务查询接口（`GET /api/v1/schedules`）**：
   - 在 `backend/internal/core/chat/{ports,service,service_test}.go`、`backend/internal/adapter/postgres/chat_repo.go`、`backend/internal/delivery/httpapi/{schedule,routes}.go` 与 `docs/api/openapi.yaml` 增加按当前用户查询跨助手全部定时任务的单次接口，并重编重启运行中的 `api` 进程。
2. **重构底部三级导航为「消息 · 定时 · 我的」**：
   - 删除冗余低效的 `src/app/(tabs)/explore.tsx` 一级 Tab，将其预置助手模板与一键人设灵感合并至 `src/app/assistant/new.tsx`（由消息页 `+` 进入）；
   - 新增独立一级 Tab `src/app/(tabs)/schedules.tsx`（全局定时任务中心：按助手筛选、活跃计数、一键预设模板、实时开关、右滑启停、左滑删除、点击头像直达对话、跨助手选人新建）；抽离复用 `src/components/schedules/schedule-editor-modal.tsx` 供全局与单助手共用。
3. **大幅增强全局手势与微交互**：
   - `FloatingIslandDock` 增加水平拖拽滑选（`Gesture.Pan()` + 液态拉伸 + 跨越 Tab 触觉刻度 `Haptics.selectionAsync`）；
   - 消息列表（`(tabs)/index.tsx`）、定时任务（`(tabs)/schedules.tsx`、`assistant/[id]/schedules.tsx`）、自定义 MCP（`mcp/index.tsx`）、助手记忆（`assistant/[id]/memory.tsx`）全面接入 `ReanimatedSwipeable` 左/右滑快捷手势与下拉刷新；
   - 聊天页（`chat/[id].tsx`、`message-bubble.tsx`、`glass-composer.tsx`、`chat-store.tsx`）新增：空对话快捷开场提问胶囊、左滑快速引用回复与长按操作菜单（回复/复制/重发，透传 `reply_to_seq` 并展示引用条）、上滑浏览历史时浮现一键回到底部悬浮胶囊。

#### 本轮改动
1. **后端与接口契约**：
   - 新增 `GET /api/v1/schedules`（`ListUserSchedules`），在 `backend/internal/core/chat/{ports,service,service_test}.go`、`backend/internal/adapter/postgres/chat_repo.go`、`backend/internal/delivery/httpapi/{schedule,routes}.go` 实现并同步至 `docs/api/openapi.yaml`，新增多用户隔离与跨助手单测 `TestListUserSchedulesAcrossAssistantsAndIsolation`；重编 `/tmp/dot-bin/api` 并重启 `:8080` 生效。
2. **一级导航重构（「消息 · 定时 · 我的」）**：
   - 删除冗余的 `src/app/(tabs)/explore.tsx`，更新 `src/app/(tabs)/_layout.tsx` 与 `src/app/(tabs)/profile.tsx` 路由衔接；
   - 新增独立一级页面 `src/app/(tabs)/schedules.tsx` 与共享编辑器 `src/components/schedules/schedule-editor-modal.tsx`，重构 `src/app/assistant/[id]/schedules.tsx` 共用组件；
   - 升级 `src/app/assistant/new.tsx` 承接精选模板一键添加与 4 组快捷人设灵感快填。
3. **全站原生手势与聊天交互升级**：
   - `src/components/glass/floating-island-dock.tsx`：新增水平拖拽滑选（`Gesture.Pan` + Reanimated 4 `.get()`/`.set()` 液态弹性缩放 + `Haptics.selectionAsync` 跨栏触觉反馈）。
   - `src/app/(tabs)/index.tsx`、`src/app/(tabs)/schedules.tsx`、`src/app/assistant/[id]/{schedules,memory}.tsx`、`src/app/mcp/index.tsx`：全面接入 `ReanimatedSwipeable` 左/右滑快捷动作与 `RefreshControl` 下拉刷新。
   - `src/app/chat/[id].tsx`、`src/components/chat/{message-bubble,glass-composer}.tsx`、`src/stores/chat-store.tsx`、`src/components/ui/app-icon.tsx`、`src/lib/api/dot.ts`：新增空对话快捷提问胶囊、Telegram 风格左滑引用回复、长按操作菜单（回复/复制/重发）、气泡内引用条展示与悬浮回底胶囊。
4. **验证结果**：
   - `go -C backend test ./internal/core/chat/... ./internal/delivery/httpapi/...`：**PASS**
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 后端 `:8080` 已重启上线 `GET /api/v1/schedules`，Metro（`:8081`）已热重载推送至真机。

#### 距离完整交付的差距
1. **待用户 Android 真机实测验收**：重点验证底部浮岛拖拽滑选、聊天/定时/MCP/记忆滑动手势、全局定时 Tab 跨助手筛选与聊天滑动引用回复的手感。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 5（精确日历组件 + 滚轮时间选择器 + 定时任务编辑全屏页重构）— 2026-12-02

#### 本轮计划（Plan）
响应用户真机反馈（“定时任务管理应更精确，需提供日历组件 + 时间滑动选择器；新增/编辑定时任务塞在底部 Sheet 里太长且需要反复滚动，极不合理”）：
1. **核心精确时间与日历组件（`src/components/schedules/` & `src/lib/formatters/chat.ts`）**：
   - 新增 `WheelTimePicker`（`wheel-time-picker.tsx`）：基于 RNGH `Gesture.Pan` + Reanimated 4 物理惯性吸附的 24 小时（`00–23`）× 60 分钟（`00–59`）精确到分钟的滚轮时间选择器，逐格跨越触发 `Haptics.selectionAsync()` 机械刻度震动，彻底规避 Android 嵌套 ScrollView 手势冲突，同时提供常用整点快捷跳转。
   - 新增 `CalendarPicker`（`calendar-picker.tsx`）：包含完整跨月交互日历 `CalendarMonthPicker`（支持切月、回今天、禁用过去日期、任务圆点标记）与 `MonthDayGridPicker`（`1–31` 日月度网格点选）。
   - 在 `src/lib/formatters/chat.ts` 开放 `1–31` 日 Cron 支持并补充 `doesScheduleFireOnDate` / 日期键解析与共享 `SCHEDULE_PRESETS`。
2. **废弃底部 Sheet，升级为独立全屏路由 `src/app/schedule/editor.tsx`**：
   - 删除 `schedule-editor-modal.tsx`，在 `_layout.tsx` 注册独立全屏页 `schedule/editor`；
   - 顶栏悬浮操作岛（取消 / 标题 / 保存）+ 单层 Bento 布局（无嵌套卡片、无 AI-slop 边框、严格同心圆角）：顶部精确滚轮时间选择器、频率分段器、动态日历/星期/月日选择器、扁平 `GroupedInputRow` 任务名称与内容表单、底部纯色保存按钮。
3. **全局「定时」Tab 集成日历视图**：
   - 在 `(tabs)/schedules.tsx` 新增 `列表 / 日历` 切换：日历模式展示当月每日任务圆点，点击任意日期立即筛选该日触发的任务，点 `+` 自动携带当前选中日期进入全屏 `/schedule/editor`；
   - 更新 `assistant/[id]/schedules.tsx` 同样跳转全屏 `/schedule/editor` 并在聚焦返回时自动刷新。

#### 本轮改动
1. **精确时间与日历组件**：
   - 新增 `frontend/app/src/components/schedules/wheel-time-picker.tsx`（`WheelTimePicker`）：`00–23` 时 × `00–59` 分双滚轮（RNGH `Gesture.Pan` + Reanimated 4 惯性吸附 + 逐格 `Haptics.selectionAsync()` 机械震动 + 点击直达 + 常用整点快选），外层包裹 `<View collapsable={false}>` 杜绝 Android 视图展平告警与外层滚动冲突。
   - 新增 `frontend/app/src/components/schedules/calendar-picker.tsx`（`CalendarMonthPicker` & `MonthDayGridPicker`）：支持跨月翻页、回今天、禁用过去日期、按月动态绘制定时任务圆点以及 `1–31` 日月度网格点选。
   - 更新 `frontend/app/src/lib/formatters/chat.ts`：月度 Cron 开放 `1–31` 日范围，新增 `toDateKey`、`parseDateKey`、`formatChineseDate`、`doesScheduleFireOnDate` 与共享 `SCHEDULE_PRESETS`。
2. **全屏定时任务编辑页与日历视图落地**：
   - 删除底部 Sheet 版 `src/components/schedules/schedule-editor-modal.tsx`，新增独立全屏页面 `src/app/schedule/editor.tsx` 并在 `src/app/_layout.tsx` 注册。
   - 更新 `src/app/(tabs)/schedules.tsx` 新增 `日历 / 全部列表` 双视图（默认进入直观的日历视图，点选任意日期实时过滤当日任务、点 `+` 携带日期进入全屏编辑页），更新 `src/app/assistant/[id]/schedules.tsx` 跳转全屏页并在返回时自动刷新。
3. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 边框与旧引用扫描：**CLEAN**
   - Metro（`:8081`）热重载零报错推送至真机。

#### 距离完整交付的差距
1. **待用户 Android 真机实测验收**：重点验证滚轮时间选择器滑动惯性与刻度震动、跨月日历切换/点选以及全屏定时编辑页的操作流畅度。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 6（Android 真机 5 项专项修复，分五次原子提交）— 2026-12-02

#### 本轮计划（Plan）
按用户真机验收提出的 5 项问题，拆分为 5 次独立实现与提交：
1. **修复 1（圆角切换后变方形）**：解决 Android Fabric 下圆角 `View` 从无背景动态切换 `backgroundColor` 导致圆角失效变方形的问题；`SegmentedPills` 升级为单持久滑动圆角指示条，`CalendarMonthPicker`/`MonthDayGridPicker` 改用独立圆角背景层，`FloatingIslandDock` 与全站可切换胶囊统一补齐显式尺寸/非空背景/`overflow: 'hidden'`。
2. **修复 2（输入时不跟随 IME）**：引入 Reanimated 4 `useAnimatedKeyboard`（启用 Android Edge-to-Edge 状态栏/导航栏透明选项），修复对话页 `GlassComposer` 悬浮输入岛与倒序消息列表、底部弹窗 `GlassModal` 以及全部表单页实时跟随 Android 软键盘升降。
3. **修复 3（移除对话消息右侧左滑图标）**：从 `MessageBubble` 中移除透出在消息右侧的 `ReanimatedSwipeable` 图标，保留气泡内引用条与长按操作菜单（回复 / 复制 / 重发）。
4. **修复 4（「我的」页面大幅重构，去除 Bento）**：将 `src/app/(tabs)/profile.tsx` 重构为纯正 Apple iOS Inset Grouped 设置页（画布居中大头像资料头 + 功能与扩展 / 偏好设置 / 退出登录三组扁平发丝线列表），彻底放弃不适配该场景的 Bento 方格磁贴。
5. **修复 5（使用线性马达触感替代直接振动）**：封装 `src/lib/haptics.ts`，在 Android 全面改用 `Haptics.performAndroidHapticsAsync(AndroidHaptics.*)`（底层走 `View.performHapticFeedback` 硬件线性马达，彻底消除 `Vibrator.vibrate` 嗡嗡振动），并全量替换旧 `impactAsync`/`selectionAsync`/`notificationAsync` 调用。

#### 本轮改动
分 5 次独立原子提交完成全部修复：
1. **Commit 1（`c558c79`）— Android 圆角切换保形修复**：
   - `src/components/ui/glass-input.tsx`：`SegmentedPills` 改用单持久 Reanimated 弹性滑块（始终持稳 `backgroundColor` + `borderRadius` + `overflow: 'hidden'`），消除动态切换背景色触发 Android Fabric 圆角丢失变方形的问题。
   - `src/components/schedules/calendar-picker.tsx`：`CalendarMonthPicker` / `MonthDayGridPicker` 的日期选中态与今日底圆改用带 `key` 的独立绝对定位圆角填充层。
   - `src/components/glass/floating-island-dock.tsx`、`src/app/(tabs)/schedules.tsx`、`src/app/schedule/editor.tsx`、`src/app/assistant/new.tsx`、`src/components/schedules/wheel-time-picker.tsx`、`src/components/chat/glass-composer.tsx`：全站可切换圆角胶囊统一补齐显式尺寸、非空背景切换 `key` 与 `overflow: 'hidden'`。
2. **Commit 2（`e3eb4b0`）— Android Edge-to-Edge IME 实时跟随**：
   - 新增 `src/components/ui/ime-provider.tsx`（根级 `ImeProvider` 基于 Reanimated `useAnimatedKeyboard({ isStatusBarTranslucentAndroid: true, isNavigationBarTranslucentAndroid: true })` 逐帧跟踪原生 `WindowInsetsAnimationCompat`，并附 RN `Keyboard` 事件兜底，提供表单通用容器 `ImeAwareView`）。
   - 新增 `src/components/glass/modal-portal.tsx` 并在 `src/app/_layout.tsx` 挂载 `ImeProvider` 与 `ModalPortalProvider`，使 `src/components/glass/glass-modal.tsx` 渲染于主 Activity 同一 Window 内共享 IME 高度回调与 Android 返回键监听。
   - 更新 `src/app/chat/[id].tsx`、`src/components/chat/glass-composer.tsx`（悬浮输入岛与倒序消息列表 1:1 跟随 IME 升降，点引用自动聚焦、点 `+` 收起键盘、聚焦输入收起功能盘）及全部表单页（`login.tsx`、`register.tsx`、`assistant/new.tsx`、`assistant/[id]/edit.tsx`、`schedule/editor.tsx`、`mcp/index.tsx`）。
3. **Commit 3（`ce7c70b`）— 移除对话消息右侧左滑回复图标**：
   - 更新 `src/components/chat/message-bubble.tsx` 与 `src/app/chat/[id].tsx`，彻底移除包裹透明消息行的 `ReanimatedSwipeable` 与右侧 `swipeReplyCircle` 标志，保留气泡内引用条与长按操作菜单（回复 / 复制 / 重发）。
4. **Commit 4（`11da897`）— 「我的」页面重构为 Apple Inset Grouped 设置列表**：
   - 重写 `src/app/(tabs)/profile.tsx`：去除全部 Bento 方格磁贴，改为纯画布居中大头像资料头（含编辑资料胶囊）+ 三组无边框发丝线 Inset Grouped 列表（功能与扩展：MCP 扩展 / 定时任务实时统计 / 我的助手；偏好设置：消息通知开关 / 外观内嵌分段滑块；退出登录独立操作行）。
   - 同步更新 `docs/app/design-and-guidelines.md` 明确个人中心与设置页遵循 Apple Inset Grouped 规范。
5. **Commit 5 — Android 硬件线性马达（LRA）触感替换原始振动**：
   - 新增 `src/lib/haptics.ts`：Android 全量改走 `Haptics.performAndroidHapticsAsync(AndroidHaptics.*)`（`Context_Click` / `Confirm` / `Reject` / `Long_Press` / `Toggle_On` / `Toggle_Off` / `Segment_Tick` / `Segment_Frequent_Tick` + Android API 34/30 分级回退到 `Clock_Tick`/`Context_Click`），彻底消除 `Vibrator.vibrate`；iOS 保持 Taptic Engine。
   - 全量替换 `jelly-pressable.tsx`、`floating-island-dock.tsx`、`wheel-time-picker.tsx`、`calendar-picker.tsx`、`glass-input.tsx`、`(tabs)/index.tsx`、`(tabs)/schedules.tsx`、`(tabs)/profile.tsx`、`chat/[id].tsx`、`assistant/[id]/schedules.tsx`、`assistant/[id]/index.tsx`、`assistant/new.tsx`、`mcp/index.tsx` 中的触觉调用并补齐分段与开关线性马达反馈。
   - 同步更新 `docs/app/design-and-guidelines.md` 与 `frontend/app/AGENTS.md` 记录线性马达触感铁律。
6. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 全仓扫描 `expo-haptics` 仅在 `src/lib/haptics.ts` 单点引入；全仓扫描零残留 `KeyboardAvoidingView`。
   - Metro（`:8081`）持续在线零报错，待真机连接刷新拉取最新 bundle。

#### 距离完整交付的差距
1. **待用户 Android 真机逐项验收**：请真机验证 5 项修复（分段/日历圆角保形、聊天/弹窗/表单跟随 IME 升降、消息无右侧图标、新「我的」页面排版与线性马达触感手感）。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 7（贯彻无限单流聊天形态，彻底移除「新建话题」交互）— 2026-12-03

#### 本轮计划（Plan）
遵循产品「无限聊天（每位助手一条永续时间线，由后端静默压缩与工作记忆承接）」核心定位，彻底移除移动端一切「新建话题 / 开启新话题」交互与展示：
1. `frontend/app/src/components/chat/glass-composer.tsx`：从 `+` 快捷功能盘移除「新话题」按钮及 `onNewTopic` 属性（保留相册、拍照、文件、定提醒 4 项）。
2. `frontend/app/src/app/chat/[id].tsx`：移除 `handleNewTopic` 与 `resetConversation` 绑定。
3. `frontend/app/src/app/assistant/[id]/index.tsx`：从助手资料页底部操作组移除「开启新话题」行及冗余分割线，仅保留「删除助手」。
4. `frontend/app/src/components/chat/message-bubble.tsx` & `src/lib/formatters/chat.ts`：彻底隐藏历史遗留的 `context_boundary` 分割线（不再渲染「新话题」或预览「开启了新话题」），真实系统提示按中性提示展示。
5. `frontend/app/src/stores/chat-store.tsx` & `src/lib/api/dot.ts`：清理未使用的 `resetConversation` / `resetContext` 调用。
6. `docs/app/design-and-guidelines.md` & `frontend/app/AGENTS.md`：明文写入「无限单流聊天」禁令（严禁出现新建话题/重置上下文入口或分割线）。

#### 本轮改动
1. **彻底移除「新建话题 / 开启新话题」交互与展示**：
   - `frontend/app/src/components/chat/glass-composer.tsx`：移除 `onNewTopic` 属性及 `+` 快捷功能盘中的「新话题」按钮，仅保留「相册 / 拍照 / 文件 / 定提醒」4 项。
   - `frontend/app/src/app/chat/[id].tsx`：移除 `handleNewTopic` 与 `resetConversation` 绑定。
   - `frontend/app/src/app/assistant/[id]/index.tsx`：移除助手资料页的「开启新话题」行及冗余分割线，底部危险操作卡仅保留「删除助手」。
   - `frontend/app/src/components/chat/message-bubble.tsx` & `src/lib/formatters/chat.ts`：静默隐藏历史遗留的 `context_boundary` 边界记录（不渲染「新话题」分割线，也不在会话预览展示「开启了新话题」），真实系统提示文本居中中性展示。
   - `frontend/app/src/stores/chat-store.tsx` & `src/lib/api/dot.ts`：清理未使用的 `resetConversation` / `resetContext` 调用。
   - `docs/app/design-and-guidelines.md` & `frontend/app/AGENTS.md`：补充「Telegram 无限单流聊天」核心心智约束，严禁任何新建话题或上下文重置交互。
2. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 全仓扫描 `新话题` / `resetConversation` / `onNewTopic` / `resetContext`：**CLEAN**（0 命中）。

#### 距离完整交付的差距
1. **待用户 Android 真机实测验收**：确认 `+` 快捷功能盘、助手资料页与对话时间线均无「新话题」入口或分割线。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 8（附件上传根因修复、小米 HyperOS 字体测量适配与全站去分割线，分 3 次提交）— 2026-12-03

#### 本轮计划（Plan）
1. **Commit 1（修复附件上传失败 + 补齐 RustFS 预览隧道）**：
   - 根因：Expo SDK 58 全局 WinterCG `fetch` 在 `convertFormDataAsync` 中显式拒绝 RN 旧式 `{ uri, name, type }` `FormData` 对象（本地直接抛 `Unsupported FormDataPart implementation`，导致 `/api/v1/media/upload` 从未发出）。
   - 修复：`frontend/app/src/lib/api/client.ts` 改用 `expo-file-system` 原生 `File.upload(url, { uploadType: UploadType.MULTIPART, fieldName: 'file', ... })`（支持 Android `file://` 与 `content://` 原生流式上传 + 401 Token 刷新重试，Web 保留 Blob+FormData）；`glass-composer.tsx` 透出具体 `ApiError` 友好文案；补齐 `adb reverse tcp:9000 tcp:9000` 以支持真机加载 RustFS 签名图片。
2. **Commit 2（小米 HyperOS / MIUI 等国产 ROM 字体测量异常系统性修复）**：
   - 根因：RN 0.88 Fabric `TextLayoutManager` 在 `fontFamily` 缺省时以 `Typeface.DEFAULT` 测量，而 HyperOS 渲染走 MiSans 可变字体/系统字重，配合默认 `includeFontPadding: true`、`textBreakStrategy="highQuality"` 及无上限 `fontScale` 引发尾部截断、意外换行与垂直偏移。
   - 修复：新增 `frontend/app/src/components/ui/app-text.tsx`（`<AppText>` 在 Android 统一声明 `fontFamily: 'sans-serif'`、`includeFontPadding: false`、`textBreakStrategy="simple"`、`maxFontSizeMultiplier={1.2}`），全量替换 `frontend/app/src/` 下原生 `<Text>` 并同步加固 `TextInput` 字体属性；同步写入 `docs/app/design-and-guidelines.md` 与 `frontend/app/AGENTS.md`。
3. **Commit 3（全站移除生硬分割线，改以留白与排版层级自然分隔）**：
   - 移除 `(tabs)/index.tsx`、`(tabs)/profile.tsx`、`chat/[id].tsx`、`assistant/new.tsx`、`assistant/[id]/index.tsx`、`assistant/[id]/memory.tsx`、`schedule/editor.tsx`、`components/ui/glass-input.tsx` 中全部 `palette.divider` / `StyleSheet.hairlineWidth` 水平分割线，优化卡片内行距与呼吸留白，并从 `src/theme/tokens.ts` 移除 `divider` Token；同步更新 `docs/app/design-and-guidelines.md`。

#### 本轮改动
1. **Commit 1（`dcaa2ef`）— 附件上传根因修复 + RustFS `:9000` 端口转发**：
   - `frontend/app/src/lib/api/client.ts`：`apiUploadMultipart` 在原生端全面切换至 `expo-file-system` 的 `File.upload(url, { uploadType: UploadType.MULTIPART, fieldName: 'file' })`，根治 Expo SDK 58 WinterCG `fetch` 拒绝旧式 `{ uri, name, type }` `FormData` 抛出 `Unsupported FormDataPart implementation` 导致请求从未发出的 Bug；保留 401 刷新重试与 Web Blob 分支。
   - `frontend/app/src/components/chat/glass-composer.tsx`：透出服务端具体 `ApiError` 友好提示文案；同时为无线 ADB 补齐 `adb reverse tcp:9000 tcp:9000` 保证 RustFS 图片预览直通。
2. **Commit 2（`c19acec`）— 小米 HyperOS / MIUI 字体测量异常系统性修复**：
   - 新增 `frontend/app/src/components/ui/app-text.tsx`：Android 显式将字重映射至 `ReactFontManager` 缓存的 `sans-serif` / `sans-serif-medium`（消除 `Typeface.DEFAULT` 测量与 MiSans 可变字形绘制不一致引发的尾部截断与意外换行），统一 `includeFontPadding: false`、`textBreakStrategy="simple"`、`maxFontSizeMultiplier={1.2}`，并提供 `ANDROID_INPUT_FONT_STYLE` 给 `TextInput`。
   - 全站 21 个屏幕与组件全部迁移至 `<AppText>` 与 `ANDROID_INPUT_FONT_STYLE`，同步更新 `docs/app/design-and-guidelines.md` 与 `frontend/app/AGENTS.md`。
3. **Commit 3 — 全站移除生硬水平分割线**：
   - 移除 `(tabs)/index.tsx`、`(tabs)/profile.tsx`、`chat/[id].tsx`、`assistant/new.tsx`、`assistant/[id]/index.tsx`、`assistant/[id]/memory.tsx`、`schedule/editor.tsx`、`components/ui/glass-input.tsx` 中全部 `palette.divider` 与 `StyleSheet.hairlineWidth` 分割线，优化分组卡内留白与行距；从 `src/theme/tokens.ts` 删除 `divider` Token 并同步更新 `docs/app/design-and-guidelines.md`。
4. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 静态扫描全仓零裸 RN `<Text>` 导入、零 `palette.divider` / `hairlineWidth` 残留。
   - `adb reverse` 已确认 `8081` / `8080` / `9000` 三端口全部转发就绪，Metro 热重载零报错。

#### 距离完整交付的差距
1. **待用户小米 HyperOS 真机实测验收**：请真机验证相册/拍照/文件附件上传与图片展示、文字无尾部截断与异常换行、以及去分割线后的全站页面呼吸感。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 9（全仓品牌与移动端包名更名为 Yuki / `app.pagefault.yuki`）— 2026-12-03

#### 本轮计划（Plan）
配合全仓更名为 Yuki，将 `frontend/app/` 品牌、原生 Android 包名、URL Scheme、代码符号与本地持久化键彻底迁移至 Yuki：
1. `package.json`（`yuki-app`）、`app.json`（`name: "Yuki"`、`slug: "yuki-app"`、`scheme: "yuki"`、`bundleIdentifier` & `android.package`: `"app.pagefault.yuki"`）及 `.env.example` / `.env.local`。
2. 原生 Android 工程：`android/app/src/main/java/app/pagefault/dot/{MainActivity,MainApplication}.kt` 迁移至 `app/pagefault/yuki/` 并更新 `package app.pagefault.yuki`，同步更新 `android/app/build.gradle`、`android/settings.gradle`、`android/app/src/main/res/values/strings.xml` 与 `android/app/src/main/AndroidManifest.xml`（`yuki`、`exp+yuki-app`）。
3. TypeScript 代码与品牌文案：`src/lib/api/dot.ts` → `src/lib/api/yuki.ts`（`yukiApi`、`Yuki App`），`DotWsClient` → `YukiWsClient`，存储键 `yuki_*`，登录/注册/个人页 `Y` / `Yuki` 文案；保留界面圆点样式名（`dotColor` / `markDot` / `pulseDot`）。
4. 更新 `frontend/app/AGENTS.md` 与 `docs/app/design-and-guidelines.md`，并执行 `tsc --noEmit` 与 `eslint src` 验证。

#### 本轮改动
1. **应用配置与包名**：更新 `frontend/app/package.json`（`yuki-app`）、`frontend/app/app.json`（`name: "Yuki"`、`slug: "yuki-app"`、`scheme: "yuki"`、`ios.bundleIdentifier` & `android.package`: `"app.pagefault.yuki"`）及 `.env.{example,local}`。
2. **原生 Android 工程**：将 `android/app/src/main/java/app/pagefault/dot/{MainActivity,MainApplication}.kt` 迁移至 `app/pagefault/yuki/` 并更新 `package app.pagefault.yuki`；同步更新 `android/app/build.gradle`、`android/settings.gradle`、`android/app/src/main/res/values/strings.xml` 与 `android/app/src/main/AndroidManifest.xml`（`yuki` 与 `exp+yuki-app`）。
3. **代码符号、持久化键与品牌文案**：将 `src/lib/api/dot.ts` 重命名为 `src/lib/api/yuki.ts`（`yukiApi`、`Yuki App`）并同步更新全部调用方；`DotWsClient` → `YukiWsClient`；存储键全面切换为 `yuki_client_*` / `yuki_app_*`；登录/注册/个人页品牌更新为 `Y`、`Yuki`、`创建 Yuki 账号`、`加入 Yuki`、`Yuki 用户`（完整保留 `dotColor`/`statusDot`/`pulseDot`/`markDot` 等视觉圆点样式）。
4. **验证结果**：`tsc --noEmit` 与 `eslint src` 均 **PASS**（0 errors, 0 warnings），静态扫描零遗留旧品牌/包名/Scheme 引用。

#### 距离完整交付的差距
1. **重新编译安装 `app.pagefault.yuki` 开发版 APK**：下次联调时在 `frontend/app/` 执行 `npx expo run:android` 安装新包名客户端并可卸载旧版 `app.pagefault.dot`（所有服务目前按要求保持停机）。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 10（根治 Android 15/16 & HyperOS 输入框字体高度错误与文字垂直偏移）— 2026-12-03

#### 本轮计划（Plan）
依据对 React Native 0.88 Fabric 源码（`ReactEditText.kt`、`ReactTextInputManager.kt`、`TextLayoutManager.kt`、`AndroidTextInputComponentDescriptor.h`、`CustomLineHeightSpan.kt`）与 Android 15/16 文本度量机制（`facebook/react-native#52775` / `#53286`）的逐行排查，从 **Native 主题层 + JS 布局层** 双管齐下根治输入框字体高度与垂直偏移问题：
1. **Native 层（Android 15/16 `targetSdk >= 35` 默认文本度量退回与零隐藏内边距）**：
   - 新增 Expo Config Plugin `frontend/app/plugins/with-android-text-metrics.js` 并注册到 `frontend/app/app.json`，同时直接同步写入 `frontend/app/android/app/src/main/res/values/styles.xml` 与 `values-v35/styles.xml`：
   - 定义 `Widget.Yuki.TextView` 与 `Widget.Yuki.EditText`，同时挂接到 `AppTheme` 的 `android:textViewStyle`、`android:editTextStyle` 与 AppCompat 的 `editTextStyle`（确保 `AppCompatEditText` 子类 `ReactEditText` 与 `UIManagerHelper.getDefaultTextInputPadding` 均生效）；
   - 关闭 `android:elegantTextHeight`、`android:fallbackLineSpacing`、`android:includeFontPadding`，并在 `values-v35` 中关闭 Android 15+ 默认启用的 `android:useLocalePreferredLineHeightForMinimum` 与 `android:useBoundsForWidth`，统一 `TextLayoutManager`（`isElegantTextHeight=false`）与 `ReactEditText` 的真实行高度量；
   - 将 `android:editTextBackground` / `EditText` 背景改为 `@android:color/transparent` 并归零 `padding` 与 `minHeight`，消除 `rn_edit_text_material` 9-patch 隐形内边距注入。
2. **JS 层（统一 `<AppTextInput>` 原语与全站 3 处输入框重构）**：
   - `frontend/app/src/components/ui/app-text.tsx`：新增统一 `<AppTextInput>`（React 19 直接透传 `ref`），在 Android 端自动归零四向 padding（阻止 Fabric `AndroidTextInputComponentDescriptor` 注入默认主题 padding）、剥离会导致 `CustomLineHeightSpan` 与 `hint`/中文 IME 组合态高度冲突的 `lineHeight`、显式绑定 `textAlignVertical`（单行 `center` / 多行 `top`）、`includeFontPadding: false`、`textBreakStrategy="simple"`、`maxFontSizeMultiplier={1.2}` 与 `underlineColorAndroid="transparent"`。
   - `frontend/app/src/components/ui/glass-input.tsx`：`GroupedInputRow` 与 `GlassInput` 切换至 `<AppTextInput>`，为单行输入框显式绑定贴合容器的完整高度（`32` / `46`）避免被紧凑测量框压扁偏移。
   - `frontend/app/src/components/chat/glass-composer.tsx`：聊天输入框切换至 `<AppTextInput>`，设置 `minHeight: 36`、`paddingTop: 4, paddingBottom: 4` 与 `textAlignVertical="center"`（iOS 保留 `lineHeight: 21` 与 `paddingTop/Bottom: 7.5`），确保单行严格与左右 36px 圆形按钮垂直居中、多行自然向上扩展。
   - `frontend/app/src/app/(tabs)/index.tsx`：首页搜索框切换至 `<AppTextInput>` 并绑定 `height: 40` 与 `textAlignVertical="center"`。
3. **文档同步**：更新 `docs/app/design-and-guidelines.md`、`frontend/app/AGENTS.md` 与本轮 `docs/app/todo.md` 改动记录。

#### 本轮改动
1. **Native Android 15/16 字体度量修复与持久化插件**：
   - 新增 [with-android-text-metrics.js](../../frontend/app/plugins/with-android-text-metrics.js) 并注册至 [app.json](../../frontend/app/app.json)，同时写入 [values/styles.xml](../../frontend/app/android/app/src/main/res/values/styles.xml) 与 [values-v35/styles.xml](../../frontend/app/android/app/src/main/res/values-v35/styles.xml)。
   - 在 `Widget.Yuki.TextView` 与 `Widget.Yuki.EditText` 上关闭 `android:elegantTextHeight`、`android:fallbackLineSpacing`、`android:includeFontPadding`，并在 `values-v35` 中关闭 Android 15+ 默认开启的 `android:useLocalePreferredLineHeightForMinimum` 与 `android:useBoundsForWidth`，同时挂接 `AppTheme` 的 `android:textViewStyle`、`android:editTextStyle` 与 AppCompat 的 `editTextStyle`，并将 `EditText` 背景置为 `@android:color/transparent` + `padding: 0dp` + `minHeight: 0dp`，消除 `ReactEditText` 与 Fabric `TextLayoutManager` 的高度度量分歧及 `rn_edit_text_material` 隐形 9-patch 内边距。
2. **JS 统一 `<AppTextInput>` 与全站 3 处输入框重构**：
   - [app-text.tsx](../../frontend/app/src/components/ui/app-text.tsx)：新增 `<AppTextInput>`（`buildAndroidInputStyle` 显式归零四向 padding、剥离 Android `TextInput` 会触发 `CustomLineHeightSpan` 负 leading 基线挤压的 `lineHeight`，统一 `textAlignVertical`、`textBreakStrategy="simple"`、`maxFontSizeMultiplier={1.2}`、`underlineColorAndroid="transparent"` 与 `includeFontPadding: false`）。
   - [glass-input.tsx](../../frontend/app/src/components/ui/glass-input.tsx)：`GroupedInputRow` 与 `GlassInput` 切换至 `<AppTextInput>`，为单行输入指定贴合容器的显式高度（`32` / `46`）。
   - [glass-composer.tsx](../../frontend/app/src/components/chat/glass-composer.tsx)：聊天输入框切换至 `<AppTextInput>`，设置 `minHeight: 36`、Android `paddingTop/Bottom: 4` 与 `textAlignVertical="center"`，单行与左右 36px 按钮严格居中且多行自然向上扩展。
   - [(tabs)/index.tsx](../../frontend/app/src/app/(tabs)/index.tsx)：搜索框切换至 `<AppTextInput>` 并绑定 `height: 40` 与 `textAlignVertical="center"`。
3. **规范同步**：同步更新 [docs/app/design-and-guidelines.md](design-and-guidelines.md) 与 [frontend/app/AGENTS.md](../../frontend/app/AGENTS.md)。

#### 距离完整交付的差距
1. **需重新编译安装 Android 开发版 APK 并实机验证**：由于本会话工作目录在仓库重命名（`dot -> yuki`）后命令行环境尚未重建，本轮修改尚未在终端执行 `tsc --noEmit` / `eslint src` 与 `npx expo run:android`；请在新终端执行类型/Lint 校验并重编安装 `app.pagefault.yuki` APK（`styles.xml` 原生改动需重编 APK 才能完全生效，JS 侧 `<AppTextInput>` 与显式高度修改在 Metro 热重载后即可先见效）。
2. **大文件 3 步预签名上传与离线本地持久化**：延续前序规划，后续按需迭代。

---

### Round 11（移动端上线准备第一批：Markdown / 附件闭环 / 推送链路 / WS 健壮性与离线缓存 / 异常边界与权限收口）— 2026-12-03

#### 本轮计划（Plan）
先修复基线排查发现的 Round 10 `app-text.tsx` TypeScript 6 `TS2704` 只读属性 `delete` 编译错误，随后按 5 次原子提交完成上线准备第一批核心能力（每次提交前均执行 `tsc --noEmit` 与 `eslint src`）：

0. **前置修复（`fix(app)`）**：
   - `frontend/app/src/components/ui/app-text.tsx`：`buildAndroidInputStyle` 移除对只读 `TextStyle` 属性的 `delete` 操作，改为浅拷贝过滤键集合，确保 TypeScript 6 `tsc --noEmit` 零报错。
1. **Commit 1（`feat(app)`）：助手消息 Markdown 与代码块渲染**
   - 新增 `frontend/app/src/components/chat/markdown-text.tsx`，接入 `frontend/app/src/components/chat/message-bubble.tsx` 与 `frontend/app/src/app/chat/[id].tsx`。
   - 全量基于 `<AppText>`（零裸 `<Text>`），支持标题、加粗/斜体/删除线、行内代码、多行围栏代码块（带语言标签、横向滚动、一键复制按钮 + 硬件线性马达触觉反馈）、无序/有序列表、引用块、可点击链接与裸 URL（`WebBrowser.openBrowserAsync`）；我方气泡保持清爽纯文本 + 轻量链接点击，助手气泡完整渲染 Markdown，无描边、同心圆角、浅/深色高对比度。
2. **Commit 2（`feat(app)`）：文件附件下载/打开/分享 + 图片预签名 URL 自动刷新 + 上传大小校验**
   - 安装 SDK 58 兼容的 `expo-sharing` 兜底分享能力，更新 `frontend/app/src/components/chat/message-bubble.tsx`、`frontend/app/src/components/chat/glass-composer.tsx`、`frontend/app/src/lib/api/client.ts` 与 `frontend/app/src/app/chat/[id].tsx`。
   - `fileChip` 改为可点击交互：拉取签名地址，原生端用 `expo-file-system`（`File.downloadFileAsync`）下载至缓存子目录后优先调用 `file.preview()` 打开并支持 `expo-sharing` 系统分享兜底（含加载中态、URL 过期重签重试与失败中文提示），Web 端打开下载链接。
   - `mediaUrlCache` 升级为带 10 分钟（且不超过后端 `expires_at - 60s`）TTL 缓存与并发去重，`<Image onError>` 自动失效缓存并重签刷新一次，并提供失败轻点重试兜底。
   - `glass-composer.tsx` 与 `client.ts` 上传前校验空文件与 20 MB 大小上限（对齐后端 `media.MaxDirectUploadBytes`），给出清晰中文提示。
3. **Commit 3（`feat(app)`）：推送通知全链路闭环（前台展示 + 冷/热启动跳转 + Token 静默刷新）**
   - 新增 `frontend/app/src/lib/notifications.ts`，接入 `frontend/app/src/app/_layout.tsx`、`frontend/app/src/app/(tabs)/profile.tsx` 与 `frontend/app/src/stores/chat-store.tsx`。
   - 核对后端 `backend/internal/core/agent/tools/send_message.go` 下发 payload 键名确认为 `assistant_id`；注册全局 `Notifications.setNotificationHandler`（当前正处于目标助手会话页时静默不打扰，否则展示横幅/通知列表并播放声音）。
   - 在根布局处理冷启动 `getLastNotificationResponse()` 与运行期 `addNotificationResponseReceivedListener`，待鉴权与路由就绪后自动跳转 `/chat/[id]` 并去重防重复跳转。
   - 已开启通知的用户在启动/登录后静默校验权限并刷新上报 Push Token（绝不重复弹窗打扰）。
4. **Commit 4（`feat(app)`）：WebSocket 健壮性（`pong` 超时重连 + 前台探活）与离线本地持久化缓存**
   - 更新 `frontend/app/src/lib/ws/client.ts`、新增 `frontend/app/src/lib/storage/chat-cache.ts`、更新 `frontend/app/src/stores/chat-store.tsx` 与 `frontend/app/src/stores/auth-store.tsx`。
   - `YukiWsClient` 发送 `ping` 后启动 10 秒 `pong` 超时定时器，超时无任何帧到达即判定僵尸连接并主动关闭触发退避重连；暴露 `ensureAlive()` 供 `AppState` 切回前台时立即探活或零等待重连。
   - 按 `user.id` 命名空间在 `AsyncStorage` 分键持久化助手列表与每位助手最近 60 条已确认消息；启动秒开渲染本地缓存，再静默 `syncBootstrap` + `syncDelta` 补齐合并；退出登录与会话过期时清理对应用户缓存。
5. **Commit 5（`feat(app)`）：全局错误边界（Error Boundary）+ 清理 Android 多余敏感权限**
   - 新增 `frontend/app/src/components/ui/error-boundary.tsx` 包裹 `frontend/app/src/app/_layout.tsx` 根节点：捕获未处理渲染异常，呈现极简苹果风恢复页面与「重新加载」按钮（绝不暴露堆栈或技术术语）。
   - 新增 Expo Config Plugin `frontend/app/plugins/with-android-permissions.js` 并注册至 `frontend/app/app.json`，同步更新 `frontend/app/android/app/src/main/AndroidManifest.xml`，使用 `tools:node="remove"` 移除未使用的 `android.permission.RECORD_AUDIO` 与 `android.permission.SYSTEM_ALERT_WINDOW`。

#### 本轮改动
分 1 次基线修复 + 5 次功能原子提交完成上线准备第一批：
0. **前置修复（`9a1ad67`）— 修复 Round 10 TypeScript 6 只读属性 `delete` 报错**：
   - [app-text.tsx](../../frontend/app/src/components/ui/app-text.tsx)：`buildAndroidInputStyle` 改用 `OMITTED_ANDROID_INPUT_KEYS` 过滤构造浅拷贝对象，消除 TS2704 只读 `TextStyle` 属性 `delete` 报错。
1. **Commit 1（`f823c7f`）— 助手消息 Markdown 与代码块渲染**：
   - 新增 [markdown-text.tsx](../../frontend/app/src/components/chat/markdown-text.tsx)（`MarkdownText` & `PlainLinkText`），全量基于 `<AppText>`（零裸 `<Text>`、零描边、严格同心圆角 `concentric(Radii.bubble, 10)`），支持标题、加粗/斜体/删除线、行内代码、可横向滚动的多行围栏代码块（带语言标签与一键复制按钮 + 线性马达触感）、引用块、有序/无序列表、分割胶囊与可点击外链（`WebBrowser.openBrowserAsync`）。
   - 接入 [message-bubble.tsx](../../frontend/app/src/components/chat/message-bubble.tsx) 与 [chat/[id].tsx](../../frontend/app/src/app/chat/[id].tsx)：助手气泡完整渲染 Markdown 并在复制代码后展示轻提示；用户气泡保持字面纯文本 + 轻量链接点击。
2. **Commit 2（`91d9b45`）— 文件附件下载/打开/分享 + 图片预签名 URL 自动刷新 + 上传大小校验**：
   - 通过 `expo install` 安装 SDK 58 兼容依赖 `expo-sharing@~58.0.24` 并自动注册至 [app.json](../../frontend/app/app.json) / [package.json](../../frontend/app/package.json) / [pnpm-lock.yaml](../../frontend/app/pnpm-lock.yaml)。
   - [message-bubble.tsx](../../frontend/app/src/components/chat/message-bubble.tsx)：将 `fileChip` 升级为可点击 `FileAttachmentChip`（拉取签名地址 → 原生端 `expo-file-system` `File.downloadFileAsync` 下载至缓存目录 `yuki-attachments` → 优先 `file.preview()` 打开并支持 `expo-sharing` 系统分享兜底，过期自动重签重试一次，带加载中态与失败提示；Web 端直接打开链接）；将 `mediaUrlCache` 升级为 10 分钟（受后端 `expires_at - 60s` 约束）TTL 缓存 + 并发去重，`<Image onError>` 自动失效缓存并重签刷新一次，并提供失败轻点重试兜底。
   - [client.ts](../../frontend/app/src/lib/api/client.ts) & [glass-composer.tsx](../../frontend/app/src/components/chat/glass-composer.tsx)：对齐后端 `MaxDirectUploadBytes`（20 MB），在选图/选文件阶段与底层 `apiUploadMultipart` 上传前统一校验空文件与 20 MB 上限，超限时触发拒绝触感并提示清晰中文文案。
3. **Commit 3（`15ab24e`）— 推送通知全链路闭环**：
   - 新增 [notifications.ts](../../frontend/app/src/lib/notifications.ts)，核对后端 `backend/internal/core/agent/tools/send_message.go` 下发 payload 确认 `assistant_id` 键名 100% 对齐；注册全局 `setNotificationHandler`（当前处于目标助手对话页时静默不打扰，否则展示横幅/通知列表并播放提醒音）；统一封装权限检查、Android `default` 高优先级通知通道与去重静默 Token 刷新。
   - 接入 [_layout.tsx](../../frontend/app/src/app/_layout.tsx)、[(tabs)/profile.tsx](../../frontend/app/src/app/(tabs)/profile.tsx) 与 [chat-store.tsx](../../frontend/app/src/stores/chat-store.tsx)：根布局处理冷启动 `getLastNotificationResponse()` 与运行期 `addNotificationResponseReceivedListener`，响应去重并等待鉴权与路由就绪后自动跳转 `/chat/[id]`；登录/启动/切回前台静默校验权限并刷新上报 Push Token。
4. **Commit 4（`147b95f`）— WebSocket 健壮性与按用户隔离的离线本地缓存**：
   - [ws/client.ts](../../frontend/app/src/lib/ws/client.ts)：`YukiWsClient` 发送 `ping` 后启动 10 秒 `pong` 超时定时器（任意下行帧重置计时），超时主动剥离并关闭僵尸连接触发退避重连；新增 `ensureAlive()` 供前台恢复时立即发 `ping` 探活或零等待重连。
   - 新增 [chat-cache.ts](../../frontend/app/src/lib/storage/chat-cache.ts)，按 `user.id` 命名空间在 `AsyncStorage` 分键持久化助手列表（重置瞬时输入态为 `idle`）与每位助手最近 60 条已确认消息；接入 [chat-store.tsx](../../frontend/app/src/stores/chat-store.tsx) 实现启动秒开渲染本地缓存 + 并发 `syncBootstrap` / `syncDelta` 缺口拉齐 + 防抖落盘，并在 [auth-store.tsx](../../frontend/app/src/stores/auth-store.tsx) 退出登录与会话过期时清理对应用户缓存。
5. **Commit 5（`de18fdf`）— 全局错误边界与清理 Android 未使用敏感权限**：
   - 新增 [error-boundary.tsx](../../frontend/app/src/components/ui/error-boundary.tsx) 并包裹 [_layout.tsx](../../frontend/app/src/app/_layout.tsx) 根节点：不依赖上层 Provider，自动适配深浅色纯画布，捕获未处理渲染异常并展示极简恢复页与「重新加载」按钮（绝不暴露堆栈或技术术语）。
   - 新增 [with-android-permissions.js](../../frontend/app/plugins/with-android-permissions.js) 并注册至 [app.json](../../frontend/app/app.json)，同时更新本地 [AndroidManifest.xml](../../frontend/app/android/app/src/main/AndroidManifest.xml)（`.gitignore` 忽略），使用 `tools:node="remove"` 移除未使用的 `android.permission.RECORD_AUDIO` 与 `android.permission.SYSTEM_ALERT_WINDOW`。
6. **验证结果**：
   - 每次提交前均执行 `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - 每次提交前均执行 `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - `node` 冒烟加载 `plugins/with-android-permissions.js`：**PASS**
   - 红线静态扫描（`android_ripple` / `borderWidth` / `expo-haptics`）：**CLEAN**（仅保留 `avatar-badge.tsx` 在线圆点切口与 `src/lib/haptics.ts` 单点触感封装）。

#### 距离架构设计提案与完整交付的差距
1. **需在真机重新编译安装 `app.pagefault.yuki` APK 并端到端验收**：本轮新增了原生模块 `expo-sharing` 以及 Expo Config Plugin `with-android-permissions.js`（叠加 Round 10 的 `with-android-text-metrics.js` 原生样式改动），需在连接 Android 真机后执行 `pnpm --dir frontend/app android` 重新编译安装开发版 APK，实机验证 Markdown/代码块、附件预览与分享、推送通知跳转、后台切回探活/离线秒开及权限清单裁剪效果（服务当前继续按约定保持停机）。
2. **大文件（>20 MB）3 步预签名直传分支待按需补充**：当前直传入口已在前端与后端统一校验 20 MB 上限；若后续需要支持超过 20 MB 的大文档/音视频上传，可在 `GlassComposer` 中按大小分流至 `POST /api/v1/media/uploads/init` → RustFS Presigned PUT → `POST /api/v1/media/uploads/{id}/complete`。
3. **跨平台 iOS 真机验收与上线前第二批打磨**：原生 iOS 26 `GlassView`、Quick Look 文件预览、APNs 推送实机验证、隐私政策/应用商店合规配置及生产环境 EAS Build / 签名配置待后续批次推进。

---

### Round 12（注册兴趣卡片引导 + 好友主动聊天/趣味分享偏好设置）— 2026-12-03

#### 本轮计划（Plan）
配合后端「微信好友式随机主动聊天 + 自建 NewsNow 兴趣新闻分享」能力，打造符合微信/消费级 App 直觉的零配置体验：
1. **兴趣目录与 API 类型同步**：
   - 新增 `frontend/app/src/lib/constants/interests.ts`（9 个消费级兴趣卡片常量，支持服务端 `GET /api/v1/interests` 同步与本地离线兜底）；
   - 更新 `frontend/app/src/lib/types/api.ts`（`UserSettings` 新增 `interests`、`onboarding_completed`、`proactive_enabled`）、`frontend/app/src/lib/api/yuki.ts`（新增 `listInterests`）、`frontend/app/src/components/ui/app-icon.tsx`（补充兴趣卡片所需图标映射）。
2. **注册后一次性兴趣卡片引导页**：
   - 新增 `frontend/app/src/app/(auth)/onboarding.tsx`：纯苹果画布 + 双列单层无描边 `BentoCard` 兴趣卡片（点击果冻弹性 + 硬件线性马达 `hapticSegment` + 同心选中角标），支持「完成，开始聊天」与「先跳过」，保存至 `PATCH /api/v1/me` 后进入 `/(tabs)`；
   - 更新 `frontend/app/src/app/(auth)/register.tsx`（注册成功后跳转 `/(auth)/onboarding`）与 `frontend/app/src/app/_layout.tsx`（已登录用户位于 `/(auth)/onboarding` 时允许停留在引导页直至完成/跳过）。
3. **「我的」页面轻量管理入口**：
   - 更新 `frontend/app/src/app/(tabs)/profile.tsx`：在「偏好设置」Inset Grouped 卡片内新增「兴趣话题」（点击弹出液态玻璃兴趣卡片面板随时调整）与「好友主动聊与分享」开关（默认开启，可随时静音）。
4. **验证**：执行 `tsc --noEmit`、`eslint src` 与红线扫描。

#### 本轮改动
1. **Commit（`fa54de6`）— 注册兴趣卡片引导 + 「我的」兴趣与主动聊天偏好**：
   - 新增 [interests.ts](../../frontend/app/src/lib/constants/interests.ts)（9 个消费级兴趣卡片常量与服务端目录合并），更新 [types/api.ts](../../frontend/app/src/lib/types/api.ts)（`UserSettings` 新增 `interests` / `onboarding_completed` / `proactive_enabled`）、[yuki.ts](../../frontend/app/src/lib/api/yuki.ts)（`listInterests`）与 [app-icon.tsx](../../frontend/app/src/components/ui/app-icon.tsx)（补充 8 个跨平台 Ionicons / SF Symbols 图标）。
   - 新增 [(auth)/onboarding.tsx](../../frontend/app/src/app/(auth)/onboarding.tsx) 并注册至 [(auth)/_layout.tsx](../../frontend/app/src/app/(auth)/_layout.tsx)：纯苹果画布 + 双列单层无描边兴趣卡片（严格同心圆角、果冻弹性与硬件线性马达 `hapticSegment` 刻度），支持多选「选好了，开始聊天」或「先跳过」，自动保存至 `PATCH /api/v1/me` 后进入主页；同步更新 [(auth)/register.tsx](../../frontend/app/src/app/(auth)/register.tsx) 与 [_layout.tsx](../../frontend/app/src/app/_layout.tsx) 路由守卫，避免注册跳转与全局鉴权守卫竞态。
   - 更新 [(tabs)/profile.tsx](../../frontend/app/src/app/(tabs)/profile.tsx)：在「偏好设置」Inset Grouped 分组内新增「兴趣话题」（点击弹出液态玻璃兴趣多选面板随时调整）与「好友主动聊与分享」开关（默认开启，可随时静音）。
2. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 视觉与文案红线扫描（`android_ripple` / `borderWidth` / `expo-haptics` / `NewsNow` / `Tavily`）：**CLEAN**。

#### 距离架构设计提案与完整交付的差距
1. **Android 真机端到端验收与 APK 重编**：与 Round 10/11 一并，下次联调时执行 `pnpm --dir frontend/app android` 重编安装 `app.pagefault.yuki` 并实机验证注册兴趣卡片动效、好友主动发消息 + `web_sources` 链接芯片展示及推送点击跳转。
2. **大文件（>20 MB）3 步预签名直传与 iOS 真机验收**：沿用 Round 11 记录，留待后续批次补齐。

---

### Round 13（全量替换 App 品牌 Logo、启动屏、Android 自适应图标与登录标识）— 2026-12-03

#### 本轮计划（Plan）
统一基于仓库 `assets/logo.svg` 替换客户端全链路图标与界面 Logo：
1. **Expo 通用与双端静态图标资源（`frontend/app/assets/images/` & `app.json`）**：
   - 生成并替换 `icon.png`（1024×1024）、`favicon.png`（48×48）、`splash-icon.png`（512×512 圆角徽标）；
   - 按 Android Adaptive Icon 安全区规范生成 `android-icon-background.png`（512×512 天空蓝渐变底）、`android-icon-foreground.png`（512×512 透明底雪球前景，确保双目完整落在 66% 安全区内）与 `android-icon-monochrome.png`（432×432 Android 13+ 主题单色镂空前景）；
   - 更新 `frontend/app/app.json`：移除默认 Expo 模板 `ios.icon`（`./assets/expo.icon`）以使 iOS 统一复用新 `icon.png`，并将 `android.adaptiveIcon.backgroundColor` 对齐为 `#74C1FF`。
2. **本地 Android 原生资源同步（`frontend/app/android/app/src/main/res/`，gitignore 忽略）**：
   - 同步更新全套 `mipmap-{mdpi,hdpi,xhdpi,xxhdpi,xxxhdpi}/ic_launcher*.webp` 与 `drawable-*/splashscreen_logo.png`，确保无需重新 prebuild 即可在下次构建直接生效。
3. **App 内品牌标识组件**：
   - 更新 `frontend/app/src/app/(auth)/login.tsx`，将原纯色字母 `Y` 占位框替换为 `assets/images/icon.png`（同心圆角、无描边）。
4. **验证**：视觉抽检生成图标、执行 `tsc --noEmit` 与 `eslint src`。

#### 本轮改动
1. **Expo 双端静态图标与配置替换**：
   - 基于 `assets/logo.svg` 生成并替换 [icon.png](../../frontend/app/assets/images/icon.png)（1024×1024）、[favicon.png](../../frontend/app/assets/images/favicon.png)（48×48 圆角）、[splash-icon.png](../../frontend/app/assets/images/splash-icon.png)（512×512 圆角）；
   - 按 Android Adaptive Icon 安全区规范生成并替换 [android-icon-background.png](../../frontend/app/assets/images/android-icon-background.png)（512×512 天空蓝渐变底）、[android-icon-foreground.png](../../frontend/app/assets/images/android-icon-foreground.png)（512×512 透明底雪球前景，双目完整居中于 66% 安全圆）与 [android-icon-monochrome.png](../../frontend/app/assets/images/android-icon-monochrome.png)（432×432 Android 13+ 主题单色镂空前景，并视觉复核无裁剪瑕疵）；
   - 更新 [app.json](../../frontend/app/app.json)：移除默认 `ios.icon: "./assets/expo.icon"` 以使 iOS 统一使用新 `icon.png`，并将 `android.adaptiveIcon.backgroundColor` 对齐 `#74C1FF`、`expo-splash-screen.imageWidth` 调整为 `96`。
2. **本地 Android 原生资源同步（gitignore 目录）**：
   - 同步刷新 `frontend/app/android/app/src/main/res/mipmap-{mdpi,hdpi,xhdpi,xxhdpi,xxxhdpi}/ic_launcher*.webp`、`drawable-*/splashscreen_logo.png` 与 `values/colors.xml`（`iconBackground = #74C1FF`）。
3. **App 内登录页 Logo 替换**：
   - 更新 [(auth)/login.tsx](../../frontend/app/src/app/(auth)/login.tsx)：将原蓝色字母 `Y` 占位框替换为 `assets/images/icon.png`（68×68、18px 圆角、无描边）。
4. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 视觉抽检 `android-icon-foreground.png`、`android-icon-monochrome.png`、`splash-icon.png`、`splashscreen_logo.png`：**PASS**。

#### 距离架构设计提案与完整交付的差距
1. **Android 真机重编安装验收**：需在下次真机联调执行 `pnpm --dir frontend/app android` 重新打包安装 `app.pagefault.yuki`，实机确认桌面圆角/圆形/主题图标与 Android 12+ 启动屏视觉效果（服务按约定保持停机）。
2. **大文件（>20 MB）3 步预签名直传与 iOS 真机验收**：沿用 Round 11/12 记录，留待后续批次补齐。

---

### Round 14（登录页右上角菜单与独立后端服务地址配置页）— 2026-12-04

#### 本轮计划（Plan）
满足自托管用户与官方默认服务灵活切换的需求，在启动登录流中增加独立的后端 URL 配置入口，同时将项目默认后端地址切换为 `https://yuki-api.pagefault.app`：
1. **默认地址与持久化存储（`frontend/app/src/lib/api/client.ts` & `.env.example`）**：
   - 将 `DEFAULT_API_BASE_URL` 统一设为 `https://yuki-api.pagefault.app`（`EXPO_PUBLIC_API_URL` 未显式设置时默认使用该地址）；
   - 新增基于 `AsyncStorage` 的自定义后端地址读写、格式规范化校验（自动去除末尾斜杠与 `/api/v1`）、变更订阅与 `/healthz` 连通性测试方法，并在 `loadStoredSession()` 冷启动阶段优先水合，使 REST、媒体上传、Token 刷新与 WebSocket 自动同步生效；
   - 更新 `frontend/app/.env.example` 注释说明默认地址为 `https://yuki-api.pagefault.app`。
2. **独立后端地址配置页（`frontend/app/src/app/(auth)/server.tsx` & `(auth)/_layout.tsx`）**：
   - 新增 `(auth)/server.tsx` 页面并注册至 `(auth)/_layout.tsx`（`ios_from_right` 转场）：采用纯净苹果系统画布 + 顶部悬浮液态玻璃返回岛 + 单层无描边 Inset Grouped `BentoCard` 输入地址，支持「保存」「测试连接」（展示耗时或清晰中文失败提示）与「恢复默认地址」，全量使用 `<AppText>` / `<AppTextInput>` 与硬件线性马达触觉反馈。
3. **登录页右上角菜单入口（`frontend/app/src/app/(auth)/login.tsx`）**：
   - 在 `GlassStage` 的 `overlay` 右上角放置悬浮液态玻璃菜单按钮（`•••`），轻点弹出液态玻璃菜单（含「服务器地址」菜单项并副标题展示当前地址），点击进入独立页面 `/(auth)/server`。
4. **验证**：执行 `tsc --noEmit`、`eslint src` 与红线扫描。

#### 本轮改动
1. **默认后端地址与持久化配置（[client.ts](../../frontend/app/src/lib/api/client.ts)、[.env.example](../../frontend/app/.env.example)）**：
   - 将 `DEFAULT_API_BASE_URL` 切换为 `https://yuki-api.pagefault.app`（`EXPO_PUBLIC_API_URL` 未配置时默认直连官方服务地址）；
   - 新增 `normalizeApiBaseUrl`、`getDefaultApiBaseUrl`、`getStoredCustomApiBaseUrl`、`saveCustomApiBaseUrl`、`subscribeApiBaseUrl` 与 `testApiConnection`（6 秒超时探测 `/healthz`），并在 `loadStoredSession()` 冷启动时优先从 `AsyncStorage` 水合自定义地址，自动联动 REST、媒体上传、Token 刷新与 WebSocket（`getWsBaseUrl`）。
2. **独立后端地址配置页（[(auth)/server.tsx](../../frontend/app/src/app/(auth)/server.tsx)、[(auth)/_layout.tsx](../../frontend/app/src/app/(auth)/_layout.tsx)）**：
   - 新增独立配置页并注册至认证路由栈（`ios_from_right` 转场）：采用纯净苹果系统画布 + 顶部悬浮液态玻璃返回与标题岛 + 单层无描边 Inset Grouped `BentoCard` 地址输入框，支持「保存」「测试连接」（显示连接耗时或清晰中文失败提示）与「恢复默认地址」，全量基于 `<AppText>` / `<AppTextInput>` 与硬件线性马达触感反馈。
3. **登录页右上角菜单入口（[(auth)/login.tsx](../../frontend/app/src/app/(auth)/login.tsx)）**：
   - 通过 `GlassStage` 的 `overlay` 在右上角挂载悬浮液态玻璃菜单按钮（`•••`），点击弹出液态玻璃菜单（展示「服务器地址」菜单项及当前地址副标题，基于 `useSyncExternalStore` 实时同步），点击进入独立页面 `/(auth)/server`。
4. **验证结果**：
   - `pnpm --dir frontend/app exec tsc --noEmit`：**PASS**（0 errors）
   - `pnpm --dir frontend/app exec eslint src`：**PASS**（0 errors, 0 warnings）
   - 视觉与触感红线扫描（零 `borderWidth`、零 `android_ripple`、零裸 `<Text>` / `<TextInput>`）：**CLEAN**。

#### 距离架构设计提案与完整交付的差距
1. **真机重载验证**：已重启本地 Metro（`CI=1` 模式）以便手机刷新后直接体验登录页右上角菜单与独立服务器地址配置页；若本地 `.env.local` 仍配置了 `EXPO_PUBLIC_API_URL=http://127.0.0.1:8080`，开发期默认回退为本地调试地址，移除该变量或打正式包时即默认指向 `https://yuki-api.pagefault.app`。
2. **大文件（>20 MB）3 步预签名直传与 iOS 真机验收**：沿用 Round 11/12 记录，留待后续批次补齐。

---

### Round 15（Android HTTP 自托管连接与使用前确认）— 2026-12-04

#### 本轮计划（Plan）

1. `frontend/app/plugins/with-android-cleartext.js` 和 `frontend/app/app.json` 通过 Expo 预构建配置生成允许 HTTP 的 Android 网络策略。
2. `frontend/app/src/app/(auth)/server.tsx` 复用既有 `GlassConfirmModal`。使用输入的 HTTP 地址测试或保存前解释明文连接风险，用户可以取消或继续。HTTPS 保持现有流程。
3. 执行 TypeScript、ESLint、预构建和 APK 检查。若签名匹配，在已连接的手机上原地更新并验证。

#### 本轮改动

- `frontend/app/plugins/with-android-cleartext.js` 与 `frontend/app/app.json` 通过 Expo 预构建生成允许任意 HTTP 地址的 Android 网络策略。
- `frontend/app/src/app/(auth)/server.tsx` 使用现有玻璃确认弹窗。输入 HTTP 地址后，测试连接或保存前需确认；取消不执行。当前页面内再次使用同一已确认地址时无需重复确认。
- TypeScript 和 ESLint 通过。Expo 预构建生成的 Android manifest 和 XML 网络策略均已核对。

#### 距离架构设计提案与完整交付的差距

- 按用户要求停止本地 APK 编译，本轮未更新手机上的安装包。

---

### Round 16（Android CI 按 ABI 分包与编译缓存）— 2026-12-04

#### 本轮计划（Plan）

1. 更新 `.github/workflows/android-apk.yml`。默认对四种 ABI 并行构建，每个任务只打包一种 ABI，保持每包签名和发布上传。
2. 启用 Gradle 任务输出缓存。通过按 ABI 和构建类型隔离的 ccache 缓存复用 C/C++ 编译结果，并输出命中统计。
3. 本地验证工作流语法、ABI 矩阵和 APK 架构检查逻辑。

#### 本轮改动

- `.github/workflows/android-apk.yml` 默认并行构建 `armeabi-v7a`、`arm64-v8a`、`x86` 和 `x86_64`。手动触发可选 ABI 子集。类型检查与 ESLint 每次工作流运行一次。
- 每个矩阵任务只传入一个 ABI，检查 APK 中的原生库架构，并将 ABI 编入文件名。签名、Actions 制品上传和 Release 附件上传按 APK 分开执行。
- 使用 Gradle `--build-cache` 复用任务输出，使用 ccache 按 ABI、构建类型和锁文件隔离本地编译缓存。默认分支推送保存 ccache，每次构建输出命中统计。
- `actionlint` 通过。本地执行工作流中的矩阵脚本和打包脚本，验证默认四种 ABI、手动子集、非法输入、两种构建类型的分包命名及混合 ABI 拒绝逻辑。

#### 距离架构设计提案与完整交付的差距

- 四个真实 APK 和跨次构建缓存命中率以 GitHub Actions 实际运行结果为准。

---

### Round 17（原件预签名分片上传）— 2026-12-05

#### 本轮计划

- 在聊天附件选择器和 API 客户端采用 RustFS 预签名分片上传，单文件上限为 2 GiB。图片在原生选择器尽可能保留源文件，按段读取并在失败时重试单个分片。联动后端 Phase 2 Round 16。

#### 本轮改动

- `src/lib/api/{client,yuki,media-upload}.ts` 删除表单中转上传，按会话提供的 16 MiB 分块直传 RustFS，每片可单独重试。原生用 FileHandle 读取，Web 用 Blob 分片。单个非空文件上限 2 GiB，服务端完成组装后才能加入消息。
- `components/chat/glass-composer.tsx` 发送选择器提供的文件字节。相册请求当前表示和最高质量，关闭文档选择器的 Web Base64，并跟踪并发附件上传状态。App TypeScript 检查与 ESLint 通过。

#### 距离架构设计提案与完整交付的差距

- 老版 App 需更新后使用新上传接口。云盘或媒体库提供者可能交付系统生成的表示，原生文档选择器也可能建立本地缓存副本。真实移动端和浏览器上的选择与上传流程尚未实测。

---

### Round 18（删除助手后的多端同步）— 2026-12-05

#### 本轮计划

- 在 `src/stores/chat-store.tsx` 处理助手删除事件并清理本机列表与会话缓存，重连后核对助手列表。同步会话列表、助手详情的删除确认文案。

#### 本轮改动

- `chat-store.tsx` 收到删除事件后移除助手、会话缓存和运行状态，忽略该助手的迟到事件。App 重连或回到前台时从服务端核对助手列表。助手详情以列表中的当前记录为准。两处删除确认说明聊天访问与定时任务的影响。
- App TypeScript 检查及 ESLint 通过。

#### 距离架构设计提案与完整交付的差距

- 多设备同步的真机交互仍待验收。离线客户端会在重新连网获得服务端状态后同步。
