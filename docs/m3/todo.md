# M3 阶段 Todo 提案：RustFS 多模态（Base64 水合）+ 定时主动消息 + Expo Push

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：打通 RustFS 多用户媒体上传/下载管线与上游 OpenAI 严格的 Base64 多模态输入编码，并落地基于 Temporal Schedules 的定时任务主动消息与 Expo 移动端离线推送。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. RustFS 媒体上传、去重与下载 (`core/media` + `adapter/rustfs`)
- [x] 实现小文件直传（`POST /api/v1/media/upload`）与大文件三步预签名直传（`POST /media/uploads/init` → 客户端直传 RustFS → `POST /media/uploads/{id}/complete`）
- [x] 严格按 `users/{user_id}/media/{yyyy}/{mm}/{asset_id}/{filename}` 前缀隔离，按 `(user_id, sha256)` 单用户去重
- [x] 实现图片缩略图生成（纯 Go 零 CGO JPEG 缩略图 `users/{user_id}/thumbs/{asset_id}.jpg`）与图片尺寸元信息提取
- [x] 实现短效预签名下载/缩略图 URL 接口（`GET /api/v1/media/{id}/url`，严格校验 `user_id` 归属）

### 2. 多模态 Base64 水合与上游编码 (`core/media` + `core/agent/context.go` + `adapter/openai`)
- [x] 在 `core/media` 实现 Base64 水合服务（从 RustFS 读取原始字节并转为 `data:<mime>;base64,...`，配套 Redis 短时字节热缓存避免单轮多步重复拉取 RustFS）
- [x] 在 `adapter/openai` 完善图片（`input_image`）与文件（`input_file`）的 Base64 Data URI 组装逻辑，**强制校验严禁传入任何 HTTP/S3 URL**
- [x] 支持 `send_message` 工具携带 `attachment_ids` 向用户发送多模态附件消息
- [x] 确保 `context_items` 仅存轻量 `media_asset_id`/`mime_type`/`filename`，不把大体积 Base64 冗余写入 PostgreSQL

### 3. 定时任务与主动触达 (`core/chat` + `delivery/temporal` + `adapter/push`)
- [x] 实现 `assistant_schedules` CRUD API（支持 `cron` 与一次性 `once`，携带用户时区）并同步创建/更新/删除 Temporal Schedules
- [x] 注册助手内置工具：`schedule_create`、`schedule_list`、`schedule_delete`
- [x] 实现 Temporal Schedule 触发逻辑：到期发送 `SigScheduleDue` 至 `AssistantLoopWorkflow`；若助手空闲则跳过防抖立刻唤醒，若助手忙碌则在下一轮 Step 2 通过 `<system-reminder type="schedule-due">` 注入
- [x] 支持静默定时巡检（无异常时不调用 `send_message` 静默结束）与主动提醒（调用 `send_message` 落库并发推送）
- [x] 实现 Expo Push 推送适配器（`adapter/push`）与设备 Token 绑定接口（`PUT /api/v1/devices/{device_id}/push-token`），用户无活跃 WS 连接时自动触发推送
- [x] 同步更新 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`

---

## 二、阶段验收标准

1. 通过直传与预签名两种方式上传图片和 PDF 文档至 RustFS，跨用户访问返回 403/404；发送带图片和 PDF 的消息给助手，`gpt-6.2-astra` 能准确多模态理解回答。
2. 抓包/单测确认送往 OpenAI 的所有图片与文件均为标准 `data:<mime>;base64,...`，零 URL 传参，且数据库 `context_items` 体积保持轻量。
3. 对助手说“1 分钟后提醒我喝水”，助手调用 `schedule_create` 创建定时任务；到点后（分别测试助手空闲与正在执行长任务两种状态）均能准确响应并通过 `send_message` 发消息、离线端收到 Expo Push 请求。

---

## 三、开发轮次记录（Round Logs）

### Round 1 (2026-12-02)

#### 本轮计划
- RustFS 媒体与 Base64 水合服务（`core/media/{types,ports,service,service_test}.go`、`adapter/postgres/media_repo.go`、`delivery/httpapi/media.go`）：实现小文件直传与大文件三步预签名直传、`users/{uid}/...` 前缀隔离、单用户 `(user_id, sha256)` 去重、图片缩略图生成、短效客户端下载 URL 以及供 Agent Step 1 使用的 `HydrateBase64DataURI`（带 Redis 字节热缓存，严禁传 URL 给 OpenAI）。
- 定时任务 REST 与内置工具（`core/agent/tools/schedule.go`、`delivery/httpapi/schedule.go`）：开放 `/assistants/:id/schedules` 与 `/schedules/:schedule_id` CRUD，注册 `schedule_create` / `schedule_list` / `schedule_delete` 工具并联动 Temporal Schedules。
- Expo Push 推送适配器（`adapter/push/{expo,expo_test}.go`）：实现 Expo Push HTTP 推送并接线至 `send_message`（用户无活跃 WS 时触发离线推送）。
- 完善 `wire_api.go`、`wire_worker.go`、`routes.go` 与 `docs/api/openapi.yaml`，补齐多模态 Base64 水合端到端单测并按功能原子提交。

#### 本轮改动
- RustFS 多模态与 Base64 水合：新增 `internal/core/media/{types,ports,service,service_test}.go`、`internal/adapter/postgres/media_repo.go`、`internal/delivery/httpapi/media.go` 与 `internal/core/agent/m3_test.go`。完成直传与三步预签名直传、单用户 SHA-256 去重、纯 Go 图片缩放缩略图、短效客户端下载 URL 以及带 Redis 热缓存的 `HydrateBase64DataURI`（严格杜绝向 OpenAI 传 URL）。
- 定时任务与内置工具：新增 `internal/core/agent/tools/schedule.go` 与 `internal/delivery/httpapi/schedule.go`，开放 `/assistants/:id/schedules` 与 `/schedules/:schedule_id` CRUD 并注册 `schedule_create`/`schedule_list`/`schedule_delete` 工具。
- Expo Push 离线推送：新增 `internal/adapter/push/{expo,expo_test}.go`，接入 `send_message`（无活跃 WS 连接时批量推送）；更新 `wire_api.go`、`wire_worker.go`、`routes.go` 与 `docs/api/openapi.yaml`。
- 验证结果：`go build ./...` 与 `go test -race ./...` 全部通过（含 `core/media`、`adapter/push`、`core/agent` 多模态 Base64 端到端测试与 `core/arch_test.go`）。

#### 距离架构设计提案的差距
- 缩略图编码采用零 CGO 的纯 Go JPEG（`image/jpeg` + `golang.org/x/image/draw`）而非依赖 C 库 `libwebp` 的 WebP 编码，便于容器与跨平台静态编译；PDF 页数与音频时长元数据目前依赖上传元数据，未引入重型原生解析器。
- 多用户 MCP Client、Admin 完整后台看板/模板/审计/全局设置接口与 Temporal `WorkflowReplayer` 确定性测试将在 M4 完成。
