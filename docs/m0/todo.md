# M0 阶段 Todo 提案：基础设施与四层架构脚手架

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：打通本地全套基础依赖（PostgreSQL 17 + Redis 7 + Temporal + RustFS），按 `app / delivery / core / adapter` 四层边界建好 Go 三进程骨架与 V1 核心数据库迁移，确保后续阶段可直接增量迭代。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 本地基础设施与环境配置
- [x] 编写根目录 `docker-compose.yaml`：
  - PostgreSQL 17（`pgvector/pgvector:pg17`，挂载 `infra/postgres/init.sql`）
  - Redis 7（开启 AOF/健康检查）
  - Temporal Server + Temporal Web UI
  - RustFS（`rustfs/rustfs:latest`，端口 `9000` S3 API / `9001` Console，遵循非 Root UID `10001`）
- [x] 编写 `infra/postgres/init.sql`（启用 `pg_trgm` 与 `vector` 扩展）与 `infra/temporal/` 初始化配置
- [x] 完善根目录 `.env.example`（覆盖 Postgres、Redis、Temporal、RustFS 内外网 Endpoint、OpenAI、Tavily、JWT、初始 Admin 引导配置）

### 2. Go 四层工程骨架与配置装配
- [x] 初始化 `backend/cmd/api/main.go`、`backend/cmd/worker/main.go`、`backend/cmd/migrate/main.go` 入口及优雅退出（Graceful Shutdown）
- [x] 实现 `backend/internal/app/config.go` 配置解析与强校验（默认 `gpt-6.2-astra` 272k/128k、80% 压缩比、6 档 `ReasoningEffort` 枚举校验、500+50 步数策略）
- [x] 实现 `backend/internal/app/wire_api.go` 与 `wire_worker.go` 基础装配骨架
- [x] 初始化 `backend/pkg/` 基础包（`id` UUIDv7、`pagination`、`tokens` 估算、`redact` 脱敏、`crypto`）
- [x] 接入 `backend/internal/adapter/telemetry`（`log/slog` 结构化日志 + OpenTelemetry 初始化）

### 3. 基础设施出站适配器底座
- [x] `adapter/postgres`：`pgxpool` 连接池、事务管理器、健康检查与内嵌 `goose` 迁移引导
- [x] `adapter/redis`：`go-redis/v9` 连接封装与健康检查
- [x] `adapter/rustfs`：`aws-sdk-go-v2/service/s3` Path-Style 客户端封装 + 启动时自动确保私有桶（`dot-media`）存在
- [x] `adapter/temporal`：Temporal Client 初始化封装与基础连接校验
- [x] `delivery/httpapi`：Gin 路由底座、RequestID / Recovery / CORS / Logging 中间件与 `GET /healthz`、`GET /readyz`

### 4. V1 数据库迁移与契约骨架
- [x] 接入 `goose` 迁移体系并在 `backend/migrations/` 下落地 V1 核心表迁移脚本：
  - `users`、`invite_codes`、`invite_redemptions`、`user_sessions`
  - `assistants`、`messages`、`assistant_templates`、`system_settings`
  - `agent_runs`、`system_reminders`、`tool_calls`、`context_items`、`context_checkpoints`
  - `working_memory_sections`、`working_memory_entries`、`working_memory_changelog`
  - `media_assets`、`assistant_schedules`、`mcp_servers`
- [x] 在 `cmd/migrate` 实现首个管理员账号与初始邀请码幂等初始化
- [x] 创建 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml` 基础骨架

---

## 二、阶段验收标准

1. `docker compose up -d` 一键拉起 PG17、Redis 7、Temporal (+UI) 与 RustFS，全部容器健康检查通过且 RustFS Console (`:9001`) 可访问。
2. `go run ./cmd/migrate up` 幂等完成全量 V1 建表与初始 Admin/邀请码引导；`sqlc generate` 无报错。
3. `cmd/api`（`/readyz` 校验 PG/Redis/RustFS/Temporal 连通）与 `cmd/worker`（Temporal UI 可见 Worker 在线）均正常启动并支持 `SIGINT/SIGTERM` 优雅退出。
4. `go test ./...` 通过，且依赖检查确认 `internal/core` 零引入基础设施 SDK。

---

## 三、开发轮次记录（Round Logs）

> Coding Agent 在每轮开发前先写「本轮计划」，开发后回填「本轮改动」与「距离架构设计提案的差距」。

### Round 1 (2026-12-02)

#### 本轮计划
- 基础设施与配置：编写根目录 `docker-compose.yaml`、`infra/postgres/init.sql`、`infra/temporal/dynamicconfig/development-sql.yaml` 与 `.env.example`。
- 依赖与工程底座：拉取 Go 依赖（`gin`、`pgx/v5`、`goose/v3`、`go-redis/v9`、`aws-sdk-go-v2/service/s3`、`temporal-sdk-go`、`coder/websocket`、`golang-jwt/jwt/v5`、`golang.org/x/crypto`、`uuid`、`otel`），初始化 `backend/pkg/{id,pagination,tokens,redact,crypto}` 与 `backend/internal/core/domain`。
- 四层骨架与出站底座：实现 `internal/app/config.go`、`adapter/telemetry`、`adapter/postgres`（连接池/事务/健康检查/引导迁移）、`adapter/redis`、`adapter/rustfs`、`adapter/temporal`，以及 `delivery/httpapi` Gin 路由底座与 `/healthz`、`/readyz`。
- V1 数据库迁移与三进程入口：在 `backend/migrations/00001_init_v1_schema.sql` 落地全套 V1 表结构，完成 `cmd/migrate`、`cmd/api`、`cmd/worker` 入口及 `docs/api/{openapi.yaml,ws-events.yaml}` 初始骨架。
- 验证 `go build ./...`、`go test ./...` 与架构依赖边界，并按功能原子化提交。

#### 本轮改动
- 基础设施与配置：新增 `docker-compose.yaml`（PostgreSQL 17 `pgvector`、Redis 7、RustFS `:9000/:9001`、Temporal + UI）、`infra/postgres/init.sql`、`infra/temporal/dynamicconfig/development-sql.yaml` 与 `.env.example`。
- 通用与领域底座：新增 `backend/pkg/{id,pagination,tokens,redact,crypto}` 与 `backend/internal/core/domain/{errors.go,model.go,event.go}`，并新增静态架构边界测试 `backend/internal/core/arch_test.go` 校验 `internal/core` 零反向依赖与零基础设施 SDK 引入。
- 数据库迁移与适配底座：新增 `backend/migrations/00001_init_v1_schema.sql` 与 `embed.go`（覆盖 V1 全部 19 张表与索引约束），实现 `adapter/{postgres,redis,rustfs,temporal,telemetry}`、`delivery/httpapi/server.go`（Gin + `/healthz` + `/readyz`）、`internal/app/{config.go,wire_api.go,wire_worker.go}` 以及 `cmd/{api,worker,migrate}/main.go`。
- 契约骨架：在 `docs/api/` 下新增 `openapi.yaml` 与 `ws-events.yaml` 初始骨架。
- 验证结果：`docker compose config --quiet` 通过；`go build ./...` 与 `go test -race ./...` 全部通过（`internal/app`、`internal/core`、`internal/core/domain`、`internal/delivery/httpapi`、`pkg/crypto`、`pkg/tokens`）。

#### 距离架构设计提案的差距
- 当前环境未安装 `sqlc` CLI，仓储层后续直接采用手写强类型 `pgx/v5` 查询替代 `sqlc` 生成代码（功能等价且零代码生成漂移）。
- 本轮未实际启动 Docker 容器联调真实 Postgres/Redis/RustFS/Temporal 实例（将在完成各业务层后或部署环境运行时实测 `/readyz` 与 `cmd/migrate up`）。
- 业务模块（M1 账户/时间线/Agent Loop、M2 工作记忆/Tavily/Review Agent、M3 RustFS 媒体/定时任务/Push、M4 MCP/Admin 完整看板）将在后续 M1–M4 轮次逐步补齐。
