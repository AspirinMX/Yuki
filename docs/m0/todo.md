# M0 阶段 Todo 提案：基础设施与四层架构脚手架

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：打通本地全套基础依赖（PostgreSQL 17 + Redis 7 + Temporal + RustFS），按 `app / delivery / core / adapter` 四层边界建好 Go 三进程骨架与 V1 核心数据库迁移，确保后续阶段可直接增量迭代。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 本地基础设施与环境配置
- [ ] 编写根目录 `docker-compose.yaml`：
  - PostgreSQL 17（`pgvector/pgvector:pg17`，挂载 `infra/postgres/init.sql`）
  - Redis 7（开启 AOF/健康检查）
  - Temporal Server + Temporal Web UI
  - RustFS（`rustfs/rustfs:latest`，端口 `9000` S3 API / `9001` Console，遵循非 Root UID `10001`）
- [ ] 编写 `infra/postgres/init.sql`（启用 `pg_trgm` 与 `vector` 扩展）与 `infra/temporal/` 初始化配置
- [ ] 完善根目录 `.env.example`（覆盖 Postgres、Redis、Temporal、RustFS 内外网 Endpoint、OpenAI、Tavily、JWT、初始 Admin 引导配置）

### 2. Go 四层工程骨架与配置装配
- [ ] 初始化 `backend/cmd/api/main.go`、`backend/cmd/worker/main.go`、`backend/cmd/migrate/main.go` 入口及优雅退出（Graceful Shutdown）
- [ ] 实现 `backend/internal/app/config.go` 配置解析与强校验（默认 `gpt-6.2-astra` 272k/128k、80% 压缩比、6 档 `ReasoningEffort` 枚举校验、500+50 步数策略）
- [ ] 实现 `backend/internal/app/wire_api.go` 与 `wire_worker.go` 基础装配骨架
- [ ] 初始化 `backend/pkg/` 基础包（`id` UUIDv7、`pagination`、`tokens` 估算、`redact` 脱敏）
- [ ] 接入 `backend/internal/adapter/telemetry`（`log/slog` 结构化日志 + OpenTelemetry 初始化）

### 3. 基础设施出站适配器底座
- [ ] `adapter/postgres`：`pgxpool` 连接池、事务管理器、健康检查与 `sqlc.yaml` 生成配置
- [ ] `adapter/redis`：`go-redis/v9` 连接封装与健康检查
- [ ] `adapter/rustfs`：`aws-sdk-go-v2/service/s3` Path-Style 客户端封装 + 启动时自动确保私有桶（`dot-media`）存在
- [ ] `adapter/temporal`：Temporal Client 初始化封装与基础连接校验
- [ ] `delivery/httpapi`：Gin 路由底座、RequestID / Recovery / CORS / Logging 中间件与 `GET /healthz`、`GET /readyz`

### 4. V1 数据库迁移与契约骨架
- [ ] 接入 `goose` 迁移体系并在 `backend/migrations/` 下落地 V1 核心表迁移脚本：
  - `users`、`invite_codes`、`invite_redemptions`、`user_sessions`
  - `assistants`、`messages`、`assistant_templates`、`system_settings`
  - `agent_runs`、`system_reminders`、`tool_calls`、`context_items`、`context_checkpoints`
  - `working_memory_sections`、`working_memory_entries`、`working_memory_changelog`
  - `media_assets`、`assistant_schedules`、`mcp_servers`
- [ ] 在 `cmd/migrate` 或启动引导中实现首个管理员账号与初始邀请码幂等初始化
- [ ] 创建 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml` 基础骨架

---

## 二、阶段验收标准

1. `docker compose up -d` 一键拉起 PG17、Redis 7、Temporal (+UI) 与 RustFS，全部容器健康检查通过且 RustFS Console (`:9001`) 可访问。
2. `go run ./cmd/migrate up` 幂等完成全量 V1 建表与初始 Admin/邀请码引导；`sqlc generate` 无报错。
3. `cmd/api`（`/readyz` 校验 PG/Redis/RustFS/Temporal 连通）与 `cmd/worker`（Temporal UI 可见 Worker 在线）均正常启动并支持 `SIGINT/SIGTERM` 优雅退出。
4. `go test ./...` 通过，且依赖检查确认 `internal/core` 零引入基础设施 SDK。

---

## 三、开发轮次记录（Round Logs）

> Coding Agent 在每轮开发前先写「本轮计划」，开发后回填「本轮改动」与「距离架构设计提案的差距」。

<!-- 模板：
### Round 1 (YYYY-MM-DD)

#### 本轮计划
- ...

#### 本轮改动
- ...
- 验证结果：`...`

#### 距离架构设计提案的差距
- ...
-->
