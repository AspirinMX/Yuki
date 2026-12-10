# Yuki 客户端产品定位、视觉规范与开发规则（`frontend/app`）

> **适用范围**：仅适用于 Expo 移动端客户端 [`frontend/app/`](../../frontend/app/)（管理后台 [`frontend/admin/`](../../frontend/admin/) 继续遵循 Arco Design 体系，二者严禁混用）。  
> **平台策略**：**现阶段以 Android 为第一优先级打磨体验（重点面向 Android 12+），所有底层渲染、图标与交互原语均做跨平台抽象，后续无痛扩展并维护 iOS（含 iOS 26+ 原生 Liquid Glass 与 SF Symbols）**。  
> **技术基线**：Expo SDK 58 · Expo Router · React Native 0.88 · React 19 · Reanimated 4 · Gesture Handler 3 · TypeScript 6  
> **接口契约**：[`docs/api/openapi.yaml`](../api/openapi.yaml) · [`docs/api/ws-events.yaml`](../api/ws-events.yaml)

---

## 一、产品定位：纯粹的「Telegram + 自定义 MCP + 定时任务」

面向普通终端用户，Yuki 客户端**绝不能做成开发者调试工具或极客参数面板**。对外呈现必须极其纯粹：

- **核心心智 = Telegram 无限单流聊天**：每个助手就是通讯录里的一位联系人，双方只有一条永续无限延伸的聊天时间线（上下文自动整理与核心记忆全部在后端静默完成，**严禁**出现「新建话题 / 开启新话题 / 重置对话」按钮或话题分割线）；像真人一样发短气泡消息、发图片与文件、置顶聊天、未读提醒、实时显示「正在输入…」。
- **两项用户可自主掌控的增强能力**：
  1. **自定义 MCP**：在「我的 → MCP 扩展」中接入个人外部工具服务，并按需为指定助手勾选开启。
  2. **定时任务**：像苹果「闹钟 / 提醒事项」一样可视化设定单次或周期提醒，让助手到点主动发消息或汇报信息。
- **幕后能力完全隐身（【强制】）**：上下文自动整理（Compact）、三层记忆检索、云端沙箱、多步 Agent Loop、高危审核 Agent 均在后端静默运转，**严禁**在客户端暴露以下“开发者界面”：
  - 严禁出现「运行追踪（Runs / Trace）」「步数统计」「系统提醒调试视图」；
  - 严禁出现「上下文 Token 容量仪表盘」「80% 压缩比例」「1M / 128k / 500 步 / 800ms」等模型底层参数配置；
  - 严禁出现「L1 / L2 / L3 三层记忆后台」「混合检索参数」「标签权重」；
  - 严禁出现「云端沙箱状态面板（冷启 / 休眠 / 重置 microVM）」；
  - 严禁出现登录页「手动填写后端服务器地址」调试框、任何 UUID、`seq`、`epoch`、`rev`、HTTP 状态码或原始 Cron 表达式直出。

---

## 二、四大苹果风视觉体系与工程实现规则（【强制】）

### 2.1 液态玻璃（Liquid Glass — Android 优先真模糊 + iOS 无缝升级）

> `expo-glass-effect` 仅在 iOS 26+ 渲染原生 `UIGlassEffect`，在 Android 上会自动退化为普通 `View`。严禁裸用 `<GlassView>` 导致 Android 沦为不透明纯色块。

必须统一封装 **`<GlassStage>`** 与 **`<LiquidGlassSurface>`**：

1. **纯净系统画布，严禁 AI-slop 背景图（【强制】）**：
   - 每个页面外层由 `<GlassStage>` 包裹：画布必须是**极简克制的苹果系统纯色底**（浅色 `#F2F2F7` / 深色 `#000000` OLED 纯黑），**严禁**铺设彩色渐变壁纸、弥散光球（Orb/Blob）、装饰纹理或假高光背景图；
   - 悬浮液态玻璃（顶部导航岛、灵动岛、底部悬浮导航岛、聊天输入岛、弹窗）通过共享 `<BlurTargetView ref={stageRef}>` 折射其下方真实滑过的卡片、头像与气泡内容，绝不靠画假背景制造玻璃感；
   - 非悬浮的页面内容 Bento 卡片使用纯净实体卡片层（浅色 `#FFFFFF` / 深色 `#1C1C1E`），依靠与画布的色阶对比建立层级；避免给卡片/胶囊/气泡泛滥套边框、叠加灰蒙透明雾面或夸张渐变按钮。
2. **去 AI-slop 描边的光学浮岛结构（【强制】）**：
   - **避免 AI-slop 式泛滥描边与生硬分割线**：大量给组件套边框或在列表/弹窗/表单中画灰白水平分割线显得割裂不自然——岛屿（`island` / `chip` / `sheet`）、卡片、气泡与动作按钮均不画描边，且分组列表、表单行与操作菜单内部**不放生硬分割线**，改以舒适留白、清晰字号/字重层级与图标色块建立自然呼吸感。
   - **iOS 26+ 分支**：检测 `isLiquidGlassAvailable()`，自动渲染原生 `expo-glass-effect` `<GlassView glassEffectStyle="regular" isInteractive>`。
   - **Android（及旧版降级）分支**：
     - **外层阴影容器**：应用无边框柔和 `boxShadow`（不设 `borderWidth` 与 `overflow: 'hidden'`，避免裁剪外弥散阴影与 Android `elevation` 灰底透出）；
     - **内层裁切容器（`overflow: 'hidden'`）**：承载 `expo-blur` `<BlurView blurTarget={stageRef} blurMethod="dimezisBlurViewSdk31Plus" intensity={36~52} />` 与通透染色层（浅色 `rgba(255,255,255,0.84)` / 深色 `rgba(36,36,40,0.86)`）。
3. **四档标准变体**：`island`（悬浮胶囊岛）、`bento`（Bento 磁贴卡）、`chip`（状态/来源小胶囊）、`sheet`（底部面板与长按悬浮菜单）。

### 2.2 岛屿风（Floating Island Architecture）

1. **Android Edge-to-Edge 全屏沉浸**：透明状态栏与底部手势导航条，内容从顶/底部悬浮岛屿下方自然滑过，透出实时毛玻璃折射。
2. **底部悬浮导航岛（`FloatingIslandDock`）**：
   - 弃用 Android 贴底 Material `NavigationBar`，自定义居中悬浮的液态玻璃胶囊岛（距 SafeArea 底部再留 `10–12px` 呼吸间隙）；
   - 仅保留 **3 个高价值主 Tab**：**消息** / **定时** / **我的**；选中项支持点击与水平拖拽滑选（`Gesture.Pan`），通过 UI 线程物理弹簧在岛内滑动并伴随果冻弹性拉伸与跨栏触觉刻度。
3. **顶部灵动状态岛（`LiveIsland`）**：
   - 聊天页顶部居中悬浮导航与状态岛：平时精简呈现助手头像与名称；当助手正在思考、查资料或调用 MCP 时，柔和果冻弹开展示自然中文状态（如「正在输入…」「正在联网查资料…」「正在使用日历…」），轻点可一键「停止回答」；回复完成自动收回。
4. **聊天底部悬浮输入岛（`GlassComposer`）**：
   - 悬浮于键盘上方，左置附件按钮（选图/拍照/发文件），中置自适应多行输入区，右置果冻发送按钮；点击附件以液态玻璃气泡菜单弹出（仅含「相册」「拍照」「文件」「定提醒」，严禁放「新话题」）。

### 2.3 果冻效果（Jelly Spring Physics）

- **全面禁用 Android Material 水波纹**（严禁使用 `android_ripple`）。
- 基于 Reanimated 4 UI 线程 Worklet 封装 **`<JellyPressable>`**，统一三套物理弹簧参数（集中于 `src/theme/motion.ts`）：
  - `SPRING_JELLY_PRESS`（`damping: 12, stiffness: 320, mass: 0.75`）：按下瞬间非等比轻微压扁（`scaleX: 1.025, scaleY: 0.945`）并触发线性马达触感，松手 Q 弹过冲回弹；
  - `SPRING_ISLAND_MORPH`（`damping: 16, stiffness: 260, mass: 0.9`）：灵动岛展开/收起、底部悬浮菜单与弹窗形变；
  - `SPRING_BUBBLE_POP`（`damping: 14, stiffness: 280, mass: 0.7`）：新到达的短气泡果冻弹入。
- **硬件线性马达触感铁律（【强制】）**：统一通过 `src/lib/haptics.ts` 触发触觉反馈；Android 端**严禁**调用 `Haptics.impactAsync` / `selectionAsync` / `notificationAsync`（其底层走 `Vibrator.vibrate` 产生嗡嗡振动），必须全部改走 `Haptics.performAndroidHapticsAsync(AndroidHaptics.*)`（底层走 `View.performHapticFeedback` 硬件 LRA 线性马达，含 API 34/30 分级回退）；iOS 端自动走 Taptic Engine。
- **尊重系统无障碍设置** `useReducedMotion()`，开启减弱动效时平滑降级为轻柔淡入淡出。

### 2.4 Bento 布局、同心圆角铁律与零嵌套卡片禁令（【强制】）

- **严格同心圆角定律（`R_inner = R_outer - inset`）**：
  - 凡是被圆角容器包裹的任何内嵌元素（图标底块、分段控件、输入区、弹窗按钮、图片、胶囊指示条），其圆角**必须严格通过 `concentric(R_outer, padding)` 计算等于 `R_outer - padding`**，严禁在圆角卡片内随意放不匹配圆角或硬塞 `pill` 圆角。
  - 标准基准：`BentoCard` 统一 `R = 24`（`padding = 14` → 内嵌圆角 `10`；`padding = 12` → 内嵌圆角 `12`）；`GlassModal` 统一 `R = 28`（`padding = 16` → 内嵌按钮/输入圆角 `12`）；`GlassComposer` 内嵌 36px 圆形按钮（`R = 18`）+ 6px 内边距（无边框）→ 外框严格 `R = 24`；`FloatingIslandDock` 无边框外框 `R = 30` → 5px 内边距 → 50px 选中胶囊 `R = 25`。
- **多层嵌套卡片禁令（Max 1 Surface Layer）**：
  - 整个画面自画布往上**最多允许一层卡片**（`画布 → 单层卡片 → 扁平留白行 / 无框控件`），**严禁出现“卡片套卡片”**（如表单卡内再套带白底/边框的输入框卡片、联系人主卡内再套 3 个小按钮卡片、弹窗卡片内再套灰色大块卡片或带底色的行卡片）。
  - 表单页采用 Apple Inset Grouped 风格：单张圆角白卡内直接排布扁平无框输入行，依靠标签与输入内容的排版层级与呼吸留白自然分隔（不画生硬分割线），主操作按钮独立置于卡片外部的画布上；联系人资料页头像与昵称直接置于纯净画布上，下方操作磁贴作为平级一层 Bento 卡片排布。
- **页面排布原则（禁止滥用 Bento）**：仅在总览型或助手详情页按需使用 Bento 磁贴拼排（页面边距 `16px`，间距 `12px`）；个人中心「我的」及表单/设置页采用苹果原生 **Inset Grouped 分组列表**（居中纯画布头图 + 无分割线留白分组行），避免把设置项硬塞进方格子 Bento 磁贴。
- **配色克制**：纯正苹果中性底色（Light `#F2F2F7` + `#FFFFFF` 卡 / Dark `#000000` + `#1C1C1E` 卡）+ 实心苹果蓝主色（`#007AFF` / Dark `#0A84FF`，不堆砌廉价渐变按钮）+ 极克制语义色（绿/琥珀/红），数字与时间一律启用 `tabular-nums`。

---

## 三、终端用户文案与界面自表达铁律（【强制】）

### 3.1 友好中文映射（零技术术语）

| 场景 | 严禁直出 | 标准用户表达 |
| :--- | :--- | :--- |
| 助手实时状态 | `idle` / `typing` / `running_tool` / `compacting` | 在线 / 正在输入… / 正在处理… / 整理中… |
| 工具运行提示（灵动岛） | `web_search` / `sandbox_shell_exec` / `mcp_notion_query` | 正在查资料… / 正在处理任务… / 正在使用外部扩展… |
| 定时任务周期 | `0 30 8 * * *`、`cron` / `once` | 每天 08:30 / 每周一 09:00 / 单次提醒 |
| 思考风格（可选轻调） | `reasoning_effort: low/medium/high`、`xhigh` | 简洁快速 / 均衡（默认）/ 深度思考 |
| 上下文边界（历史记录兼容） | `context_boundary`、`New Epoch`、「新话题」分割线 | 静默不展示（维持无限单流聊天体验） |
| 网络与权限错误 | `401 Unauthorized`、`502`、`invalid_input` | 登录已过期，请重新登录 / 网络开小差了，请稍后重试 |

### 3.2 界面自表达

- 标签、图标、状态胶囊、开关本身已表达清楚时，**严禁**额外堆砌说明文案；
- **唯一例外**：不可逆或高影响操作（删除助手、删除定时任务、删除 MCP 扩展、退出登录），弹出液态玻璃确认框并用 1 句简短中文告知直接后果。

---

## 四、跨平台工程规范（Android 优先，iOS 零成本衔接）

- **统一图标层 `<AppIcon>`**：Android/Web 统一使用 `@expo/vector-icons`（`MaterialCommunityIcons`），iOS 自动映射 `expo-symbols`（SF Symbols），严禁直接裸写 `<SymbolView>` 或混用 `Ionicons`。
- **统一文本与输入框原语 `<AppText>` / `<AppTextInput>`（防 Android 15+ 与小米 HyperOS 字体度量偏移，【强制】）**：严禁直接裸用 React Native `<Text>` 或 `<TextInput>`，全站统一经由 `src/components/ui/app-text.tsx` 渲染；Android 端除显式映射 `sans-serif` / `sans-serif-medium`、`includeFontPadding: false`、`textBreakStrategy="simple"` 与 `maxFontSizeMultiplier={1.2}` 外，`<AppTextInput>` 强制显式归零四向 padding（阻止 Fabric `AndroidTextInputComponentDescriptor` 注入默认主题 9-patch 内边距）、剥离 Android 端会与 `hint`/中文 IME 组合态冲突的 `lineHeight`、为单行输入指定贴合容器的显式高度与 `textAlignVertical="center"`，并配合 Expo Config Plugin `plugins/with-android-text-metrics.js`（写入 `values/styles.xml` 与 `values-v35/styles.xml`）在 `Widget.Yuki.TextView` 与 `Widget.Yuki.EditText` 上关闭 Android 15+ 默认开启的 `elegantTextHeight`、`useLocalePreferredLineHeightForMinimum`、`useBoundsForWidth` 与 `fallbackLineSpacing`。
- **原生依赖与本地存储规范**：所有 Expo 包必须通过 `npx expo install` 安装；不手改生成的 `android/` 与 `ios/` 目录，自定义原生模块统一置于 `modules/`（如 `modules/yuki-vnc` 原生 RFB 客户端）；聊天记录使用 `expo-sqlite`（`useSQLCipher: true`）按用户永久加密持久化，密钥随登录/刷新由服务端派发并存于 `SecureStore`，退出登录时销毁密钥但保留密文库文件，重新联网登录后秒解。
- **精简路由总览（13 个界面）**：

```text
frontend/app/src/app/
├── _layout.tsx                  # GestureHandler + SafeArea + 主题 + 认证状态 + WS 实时同步
├── (auth)/
│   ├── login.tsx                # 登录
│   ├── register.tsx             # 开放注册
│   └── onboarding.tsx           # 首次登录兴趣与主动对话引导
├── (tabs)/
│   ├── _layout.tsx              # 底部悬浮液态玻璃岛屿导航（消息 / 定时 / 我的，支持点击与拖拽滑选）
│   ├── index.tsx                # 消息（置顶头像条 + 左/右滑手势 Telegram 聊天列表 + `+` 新建入口）
│   ├── schedules.tsx            # 定时（跨助手全局定时任务中心：列表/日历双视图 / 筛选 / 滑动操作）
│   └── profile.tsx              # 我的（纯画布个人头图 + Apple Inset Grouped 分组设置列表）
├── schedule/
│   └── editor.tsx               # 全屏新建/编辑定时任务页（日历选择器 + 滚轮时间选择器，严禁塞进底部 Sheet）
├── chat/
│   └── [id].tsx                 # Telegram 对话页（灵动状态岛 + 空对话快捷提问 + 滑动引用回复 + 回到底部）
├── assistant/
│   ├── new.tsx                  # 创建助手（精选模板一键启用 + 人设灵感快填 + 自定义设定）
│   └── [id]/
│       ├── index.tsx            # 助手资料 Bento 页（名片 / 定时任务 / MCP / 联网 / 记忆 / 云桌面入口）
│       ├── desktop.tsx          # 原生全屏云桌面（非 WebView RFB + 双指缩放 + 触控板/直触 + Termux 粘滞键条）
│       ├── edit.tsx             # 编辑助手设定（头像 / 名称 / 简介 / 性格 / 思考风格）
│       ├── schedules.tsx        # 定时任务管理（可视化时间选择器，零 Cron 语法）
│       └── memory.tsx           # 助手记住的事（轻列表查看与删除）
└── mcp/
    └── index.tsx                # 我的自定义 MCP 扩展（增删改查 / 开关 / 可用能力查看）
```
