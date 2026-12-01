# M3 阶段 Todo 提案：RustFS 多模态（Base64 水合）+ 定时主动消息 + Expo Push

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：打通 RustFS 多用户媒体上传/下载管线与上游 OpenAI 严格的 Base64 多模态输入编码，并落地基于 Temporal Schedules 的定时任务主动消息与 Expo 移动端离线推送。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. RustFS 媒体上传、去重与下载 (`core/media` + `adapter/rustfs`)
- [ ] 实现小文件直传（`POST /api/v1/media/upload`）与大文件三步预签名直传（`POST /media/uploads/init` → 客户端直传 RustFS → `POST /media/uploads/{id}/complete`）
- [ ] 严格按 `users/{user_id}/media/{yyyy}/{mm}/{asset_id}/{filename}` 前缀隔离，按 `(user_id, sha256)` 单用户去重
- [ ] 实现图片异步 WebP 缩略图生成（`users/{user_id}/thumbs/{asset_id}.webp`）与基础媒体元信息提取（尺寸/页数/时长）
- [ ] 实现短效预签名下载/缩略图 URL 接口（`GET /api/v1/media/{id}/url`，严格校验 `user_id` 归属）

### 2. 多模态 Base64 水合与上游编码 (`core/media` + `core/agent/context.go` + `adapter/openai`)
- [ ] 在 `core/media` 实现 Base64 水合服务（从 RustFS 读取原始字节并转为 `data:<mime>;base64,...`，配套 Redis/内存短时字节热缓存避免单轮多步重复拉取 RustFS）
- [ ] 在 `adapter/openai` 完善图片（`input_image`）与文件（`input_file`）的 Base64 Data URI 组装逻辑，**强制校验严禁传入任何 HTTP/S3 URL**
- [ ] 支持 `send_message` 工具携带 `attachment_ids` 向用户发送多模态附件消息
- [ ] 确保 `context_items` 仅存轻量 `media_asset_id`/`mime_type`/`filename`，不把大体积 Base64 冗余写入 PostgreSQL

### 3. 定时任务与主动触达 (`core/chat` + `delivery/temporal` + `adapter/push`)
- [ ] 实现 `assistant_schedules` CRUD API（支持 `cron` 与一次性 `once`，携带用户时区）并同步创建/更新/删除 Temporal Schedules
- [ ] 注册助手内置工具：`schedule_create`、`schedule_list`、`schedule_delete`
- [ ] 实现 Temporal Schedule 触发逻辑：到期发送 `SigScheduleDue` 至 `AssistantLoopWorkflow`；若助手空闲则跳过防抖立刻唤醒，若助手忙碌则在下一轮 Step 2 通过 `<system-reminder type="schedule-due">` 注入
- [ ] 支持静默定时巡检（无异常时不调用 `send_message` 静默结束）与主动提醒（调用 `send_message` 落库并发推送）
- [ ] 实现 Expo Push 推送适配器（`adapter/push`）与设备 Token 绑定接口（`PUT /api/v1/devices/{device_id}/push-token`），用户无活跃 WS 连接时自动触发推送
- [ ] 同步更新 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`

---

## 二、阶段验收标准

1. 通过直传与预签名两种方式上传图片和 PDF 文档至 RustFS，跨用户访问返回 403/404；发送带图片和 PDF 的消息给助手，`gpt-6.2-astra` 能准确多模态理解回答。
2. 抓包/单测确认送往 OpenAI 的所有图片与文件均为标准 `data:<mime>;base64,...`，零 URL 传参，且数据库 `context_items` 体积保持轻量。
3. 对助手说“1 分钟后提醒我喝水”，助手调用 `schedule_create` 创建定时任务；到点后（分别测试助手空闲与正在执行长任务两种状态）均能准确响应并通过 `send_message` 发消息、离线端收到 Expo Push 请求。

---

## 三、开发轮次记录（Round Logs）

<!-- 按 AGENTS.md 规范记录每一轮的「本轮计划」「本轮改动」「距离架构设计提案的差距」 -->
