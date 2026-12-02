# Dot 客户端（`frontend/app`）分阶段开发计划

> **产品与视觉规范**：[docs/app/design-and-guidelines.md](design-and-guidelines.md)  
> **接口与实时协议**：[docs/api/openapi.yaml](../api/openapi.yaml) · [docs/api/ws-events.yaml](../api/ws-events.yaml)  
> **定位**：面向终端用户的苹果风 **「Telegram + 自定义 MCP + 定时任务」** App；Android 优先打磨，架构天然兼容后续 iOS 维护。

---

## 阶段总览（Stage 1 → Stage 4）

| 阶段 | 核心目标 | 核心交付物 | 状态 |
| :--- | :--- | :--- | :---: |
| **Stage 1** | **苹果风视觉底座 + 实时通信与认证** | 液态玻璃/岛屿/果冻/Bento 基础组件库、SecureStore 鉴权与自动刷新、WebSocket 实时同步与 `sync/delta` 补齐、登录与邀请码注册 | 待开始 |
| **Stage 2** | **Telegram 核心聊天闭环** | 消息列表（置顶玻璃岛 + 实时状态 + 未读角标 + 长按玻璃菜单）、对话页（灵动状态岛 + 连续短气泡聚合与果冻入场 + 悬浮玻璃输入岛 + 图片/文件上传与预览 + 开启新话题） | 待开始 |
| **Stage 3** | **发现精选、助手资料 Bento 与定时任务** | 发现页预置助手 Bento 精选、新建/编辑助手、助手资料 Bento 页、可视化定时任务管理（单次/每天/每周/每月，零原始 Cron）、极简「助手记忆」查看与删除 | 待开始 |
| **Stage 4** | **自定义 MCP 扩展、我的 Bento 页与 Android 打磨** | 自定义 MCP 管理页（新增/编辑/启停/删除/工具清单 + 助手绑定）、个人中心 Bento 页（资料编辑、Expo Push 通知绑定、浅/深色切换、安全退出）、Android Edge-to-Edge 质感与性能收口 | 待开始 |

---

## 详细拆解清单

### Stage 1：苹果风设计系统底座 + 实时通信与认证

1. **SDK 58 依赖与配置**
   - [ ] 通过 `npx expo install` 安装匹配依赖：`expo-blur`、`expo-linear-gradient`、`expo-haptics`、`@expo/vector-icons`、`expo-secure-store`、`@react-native-async-storage/async-storage`、`expo-clipboard`
   - [ ] 更新 `frontend/app/app.json`（名称 `Dot`、Android Edge-to-Edge 透明系统栏、深浅色自适应）与 `frontend/app/.env.example`（`EXPO_PUBLIC_API_URL`）
2. **苹果风 UI 原语库（`src/theme/` & `src/components/`）**
   - [ ] `src/theme/tokens.ts`：浅/深色苹果色板、氛围微光渐变底色、同心圆角阶梯、字阶与 `tabular-nums`
   - [ ] `src/theme/motion.ts`：Reanimated 4 弹簧预设（`SPRING_JELLY_PRESS`、`SPRING_ISLAND_MORPH`、`SPRING_BUBBLE_POP`）
   - [ ] `src/components/glass/glass-stage.tsx`：单页共享 `BlurTargetView` + 氛围渐变画布
   - [ ] `src/components/glass/liquid-glass-surface.tsx`：Android `BlurView`（`dimezisBlurViewSdk31Plus`）+ 染色层 + 镜面高光边；iOS 26+ 自动切换原生 `GlassView`
   - [ ] `src/components/glass/jelly-pressable.tsx`：非等比果冻按压回弹 + 轻触感反馈（禁用 `android_ripple`）+ 减弱动态无障碍降级
   - [ ] `src/components/glass/bento-card.tsx`：26px 同心圆角液态玻璃 Bento 磁贴容器
   - [ ] `src/components/glass/floating-island-dock.tsx`：居中悬浮液态玻璃 3-Tab 导航岛 + 果冻滑动胶囊指示器
   - [ ] `src/components/ui/app-icon.tsx`：Android `Ionicons` / iOS SF Symbols 统一图标层
3. **API、安全会话与 WebSocket 引擎（`src/lib/` & `src/stores/`）**
   - [ ] `src/lib/types/api.ts`：精简精准的用户端 TypeScript 契约（对齐 `openapi.yaml` 与 `ws-events.yaml`）
   - [ ] `src/lib/api/client.ts` & `error-map.ts`：SecureStore Token 持久化、401 并发锁静默轮换 Refresh Token、友好中文错误翻译
   - [ ] `src/lib/ws/client.ts`：30s 一次性 `ws-ticket` 握手、心跳 `ping`/`pong`、`ack_read` 上报、指数退避重连 + 自动调用 `GET /sync/delta` 补齐漏收消息
   - [ ] `src/lib/formatters/chat.ts`：相对时间、自然中文状态文案、可视化 Cron ↔ 自然中文互转器
4. **认证体验（`src/app/(auth)/`）**
   - [ ] `/login`（账号/邮箱登录）与 `/register`（邀请码注册）：氛围画布 + 悬浮液态玻璃卡片 + 果冻切页（无任何服务器地址调试框）

---

### Stage 2：Telegram 核心聊天闭环

1. **消息列表页（`src/app/(tabs)/index.tsx`）**
   - [ ] 启动调用 `GET /sync/bootstrap` 加载联系人（助手）、未读数、最后一条消息与实时状态
   - [ ] 顶部搜索胶囊 + 右上角「新建助手」果冻按钮
   - [ ] 置顶助手横向液态玻璃头像岛（像 iMessage / Telegram 置顶磁贴）
   - [ ] 联系人会话列表（实时状态「正在输入…」「正在查资料…」、果冻未读角标、长按弹出液态玻璃菜单：置顶 / 归档 / 删除确认）
2. **核心对话页（`src/app/chat/[id].tsx`）**
   - [ ] 顶部悬浮液态玻璃导航岛（返回 + 头像/名字，点击直达助手资料 Bento 页）
   - [ ] **顶部灵动状态岛 `LiveIsland`**：助手运行中果冻弹开展示自然中文进展（「正在输入…」「正在查资料…」「正在使用外部扩展…」），轻点可一键「停止回答」（`POST /runs/{id}/cancel`）
   - [ ] **原子多气泡消息流**：
     - 连续同侧短气泡自动收紧间距与圆角，呈现真人连发聊天感；新气泡以 `SPRING_BUBBLE_POP` 果冻弹入；
     - 支持纯文本、图片缩略图（点击全屏灯箱预览）、文件气泡、网页来源胶囊、`context_boundary` 柔和「新话题」分割线；
     - 向上滚动游标分页（`before_seq`）加载历史，阅读到底部自动防抖上报已读（`ack_read` / `POST /read`）
   - [ ] **底部悬浮液态玻璃输入岛 `GlassComposer`**：
     - 自适应多行输入 + Android 键盘平滑联动；
     - 接入 `expo-image-picker` / `expo-document-picker` / `expo-file-system` 完成图片/文件直传与大文件 3 步预签名上传；
     - 幂等发送（`client_msg_id` 乐观上屏 + 失败点按重发）；
     - 快捷玻璃操作菜单：拍照、相册、文件、开启新话题（`POST /context/reset`）、添加定时任务

---

### Stage 3：发现精选、助手资料 Bento 与定时任务

1. **发现页（`src/app/(tabs)/explore.tsx`）与新建助手（`src/app/assistant/new.tsx`）**
   - [ ] 对接 `GET /assistant-templates`，以 Bento 网格呈现精选预置助手大卡与分类卡
   - [ ] 点击模板果冻弹出液态玻璃预览面板，一键「开始聊天」（自动创建助手并直达 `/chat/[id]`）
   - [ ] 自定义新建助手页：头像、名字、简介、性格与相处方式、思考风格（快速 / 均衡 / 深度）、联网开关、绑定 MCP 扩展
2. **助手资料 Bento 页（`src/app/assistant/[id]/index.tsx`）与编辑页（`edit.tsx`）**
   - [ ] `2×1` 助手名片主卡（头像、名字、简介、发消息 / 置顶 / 编辑快捷按钮）
   - [ ] `1×1` **定时任务** Bento 磁贴（展示开启数量 → 进入定时任务管理）
   - [ ] `1×1` **MCP 扩展** Bento 磁贴（展示已启用数量 → 弹窗/页面直接勾选绑定个人 MCP）
   - [ ] `1×1` **联网搜索** Bento 开关磁贴（即时保存）
   - [ ] `1×1` **助手记忆** Bento 轻入口磁贴（→ `memory.tsx` 简洁列表查看与删除助手记住的事项，无 L1/L2/L3 技术术语）
   - [ ] 底部操作：「开启新话题」「删除助手」（危险确认）
3. **定时任务管理页（`src/app/assistant/[id]/schedules.tsx`）**
   - [ ] 对接 `GET/POST /assistants/{id}/schedules` 与 `PATCH/DELETE /schedules/{id}`
   - [ ] Apple 闹钟/提醒风 Bento 卡片列表：任务名、自然中文时间（如「每天 08:30」「每周一、五 09:00」「12 月 5 日 14:00」）、内容摘要、右侧即时启停 `Switch`
   - [ ] 新建/编辑面板：可视化选择单次 / 每天 / 每周（星期胶囊多选）/ 每月 + 时间滚轮/点选，自动生成标准 Cron 或 `run_at`，**全程零原始 Cron 语法**

---

### Stage 4：自定义 MCP 扩展、个人中心 Bento 与 Android 质感收口

1. **自定义 MCP 扩展管理（`src/app/mcp/index.tsx`）**
   - [ ] 对接 `GET/POST/PATCH/DELETE /mcp-servers` 与 `GET /tools`
   - [ ] 卡片列表展示每个自定义 MCP 服务的名称、连接状态开关、已发现的扩展能力标签
   - [ ] 新增/编辑液态玻璃表单：名称、服务地址（HTTP URL）、可选鉴权头/密钥（密钥仅提交加密保存，不回显明文），删除带危险确认
2. **我的页（`src/app/(tabs)/profile.tsx`）**
   - [ ] `2×1` 个人资料主卡（头像、昵称、用户名，支持弹窗编辑昵称与时区）
   - [ ] `2×1` **自定义 MCP 扩展** 亮点入口卡（已连接数量 + 快捷管理）
   - [ ] `1×1` **消息推送** 开关卡（接入 `expo-notifications` 请求权限并调用 `PUT /devices/{device_id}/push-token`）
   - [ ] `1×1` **外观风格** 磁贴（浅色 / 深色 / 跟随系统，即时响应）
   - [ ] 底部「退出登录」（调用 `POST /auth/logout` 并清空本地凭证，带确认弹窗）
3. **Android 深度打磨与质量验收**
   - [ ] Android Edge-to-Edge 沉浸栏、键盘平滑避让、长聊天列表 Memo 优化与高刷验证
   - [ ] 全量执行 `npx expo lint`、`npx tsc --noEmit`、`npx expo-doctor` 零报错通过
   - [ ] 核查零技术黑名单术语、零多余说教文案及 iOS 26+ 原生 `GlassView` / `SymbolView` 分支接口一致

---

## 开发轮次记录（Round Logs）

### Round 1 — 2026-12-02

#### 本轮计划（Plan）
按 Stage 1 → Stage 4 完整落地 `frontend/app`（Android 优先苹果风 Telegram + 自定义 MCP + 定时任务客户端），每完成一个 Stage 执行静态检查并原子化提交：

1. **依赖与工程配置**：
   - 使用 `npx expo install` 在 `frontend/app` 一次性安装 SDK 58 兼容包：`expo-blur`、`expo-linear-gradient`、`expo-haptics`、`@expo/vector-icons`、`expo-secure-store`、`@react-native-async-storage/async-storage`、`expo-clipboard`、`expo-image-picker`、`expo-document-picker`、`expo-file-system`、`expo-notifications`。
   - 更新 `app.json`（名称 `Dot`、Android Edge-to-Edge 配置）与 `.env.example`（`EXPO_PUBLIC_API_URL`）。
2. **Stage 1（苹果风底座 + 通信/WS + 认证）**：
   - `src/theme/{tokens,motion,theme-provider}.tsx`
   - `src/components/glass/{glass-stage,liquid-glass-surface,jelly-pressable,bento-card,floating-island-dock,glass-modal,live-island}.tsx`
   - `src/components/ui/{app-icon,avatar-badge,glass-input}.tsx`
   - `src/lib/types/api.ts`、`src/lib/api/{client,error-map,dot}.ts`、`src/lib/ws/client.ts`、`src/lib/formatters/chat.ts`
   - `src/stores/{auth-store,chat-store}.tsx`
   - `src/app/_layout.tsx`、`src/app/(auth)/{_layout,login,register}.tsx`、`src/app/(tabs)/_layout.tsx`
3. **Stage 2（Telegram 核心聊天闭环）**：
   - `src/app/(tabs)/index.tsx`（消息列表、置顶玻璃岛、实时状态、果冻未读角标、长按玻璃菜单）
   - `src/app/chat/[id].tsx`（灵动状态岛、连续短气泡聚合与果冻入场、多模态图片灯箱/文件卡片/来源芯片、悬浮玻璃输入岛与图片/文件上传、开启新话题）
4. **Stage 3（发现精选 + 助手资料 Bento + 可视化定时任务 + 极简记忆）**：
   - `src/app/(tabs)/explore.tsx`、`src/app/assistant/new.tsx`
   - `src/app/assistant/[id]/{index,edit,schedules,memory}.tsx`
5. **Stage 4（自定义 MCP + 我的 Bento 页 + 推送与打磨验证）**：
   - `src/app/mcp/index.tsx`、`src/app/(tabs)/profile.tsx`
   - 清理旧模板遗留文件，全量运行 `npx tsc --noEmit`、`npx expo lint`、`npx expo-doctor` 并完成原子提交与差距复盘。
