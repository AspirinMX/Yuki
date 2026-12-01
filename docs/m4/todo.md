# M4 阶段 Todo 提案：MCP 扩展 + Admin 后台完备 + 自动化验证

> **架构提案参考**：[docs/backend-architecture.md](../backend-architecture.md) · **协作与提交规范**：[CONTRIBUTING.md](../../CONTRIBUTING.md)  
> **阶段目标**：接入多用户 MCP 外部工具生态，补齐面向 `frontend/admin` 的全部管理运维 API，并完成核心架构红线与长期运行确定性的自动化测试覆盖，达到 V1 生产可用标准。

---

## 一、任务提案清单（建议按功能原子提交）

### 1. 多用户 MCP Client 工具生态 (`core/agent/tools/mcp.go` + `adapter`)
- [ ] 实现 `mcp_servers` CRUD API（支持按用户隔离配置、敏感鉴权凭据加密存储）
- [ ] 实现 MCP Client 工具动态发现与执行桥接，默认将外部写操作归类为 `review_required` 交由 Review Agent 审核
- [ ] 实现 `GET /api/v1/tools` 统一目录接口，展示内置工具、Tavily 与当前用户可用 MCP 工具及其审核策略

### 2. 管理后台完整 API（面向 `frontend/admin`）
- [ ] 实现 `GET /api/v1/admin/overview`（用户总数、邀请码核销数、活跃助手与运行中 Loop 数、平均 Prompt Cache 命中率）
- [ ] 实现 `assistant_templates` 完整 CRUD（`/api/v1/admin/assistant-templates`）及用户侧模板列表与基于模板一键创建助手
- [ ] 实现运行与审计观测接口：`GET /api/v1/admin/runs`（支持按状态、超步数、`force_stopped` 筛选）、`GET /api/v1/admin/runs/{id}/trace`、`GET /api/v1/admin/tool-calls`（支持筛选 Review Agent 拦截记录）
- [ ] 实现全局系统配置接口：`GET / PATCH /api/v1/admin/settings`（默认模型、6 档推理强度、272k/128k 与 80% 压缩比例、500+50 步数策略、Review/Curator 模型配置）

### 3. 契约完善与自动化测试加固
- [ ] 完善 `docs/api/openapi.yaml` 与 `docs/api/ws-events.yaml`，校验与全部实际路由/DTO 100% 一致
- [ ] 编写 `core/agent` 纯内存单元测试套件（零 DB/Redis/Temporal 依赖）：覆盖 6 步循环、80% Compact 触发、500 步软提醒与硬停、跨模型 `encrypted_content` 无条件回传、工作记忆仅 Delta 广播、Review Agent 拦截回流
- [ ] 编写 Temporal `WorkflowReplayer` 确定性回归测试与 `ContinueAsNew` 状态续接测试
- [ ] 编写多用户隔离与安全集成测试（验证跨用户 IDOR 零越权、邀请码并发核销、RustFS 路径隔离、多模态 Base64 校验）
- [ ] 补齐架构边界静态检查（验证 `internal/core` 未 import 任何 `internal/adapter` 或 `internal/delivery` 包）

---

## 二、阶段验收标准

1. 用户可自主挂载一个测试 MCP Server，读取类工具直接执行，写操作类工具必经 Review Agent 评审并在管理后台 `tool_calls` 审计页完整可见。
2. `frontend/admin` 所需的全套 `/api/v1/admin/*` 接口全部就绪并通过 OpenAPI 校验。
3. `go test -race ./...` 全量通过（含 `core/agent` 内存测试、Temporal Replay 确定性测试与多用户隔离测试）。
4. 架构依赖检查脚本通过，零反向依赖。

---

## 三、开发轮次记录（Round Logs）

<!-- 按 AGENTS.md 规范记录每一轮的「本轮计划」「本轮改动」「距离架构设计提案的差距」 -->
