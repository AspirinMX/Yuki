# Contributing to Yuki

欢迎参与 Yuki 开发。本仓库采用 **文档驱动 + 原子化提交** 的协作方式，参与贡献前请务必阅读以下规范。

## 1. 参与开发前必读

在编写任何代码前，请先阅读 `docs/` 下的核心文档，确保理解系统边界与当前阶段目标：

1. **架构总纲**：阅读 [docs/backend-architecture.md](docs/backend-architecture.md)，掌握仓库分层（`app` / `delivery` / `core` / `adapter`）、Codex 风格 6 步 Agent Loop、数据库 Schema 以及上游 OpenAI Responses API 强约束。
2. **接口契约**：涉及接口变更时，先查阅并同步更新 `docs/api/` 下的 OpenAPI（`openapi.yaml`）与客户端 WebSocket 协议（`ws-events.yaml`）。
3. **阶段提案与进度**：进入对应开发阶段前，阅读该阶段的 [docs/{phase}/todo.md](docs/m0/todo.md)（如 `docs/m0/todo.md` ~ `docs/m4/todo.md`），查看未完成项与上一轮记录的“距离架构提案差距”。
4. **前端子项目规范**：修改前端时，分别阅读 [frontend/app/AGENTS.md](frontend/app/AGENTS.md)（Expo）或 [frontend/admin/AGENTS.md](frontend/admin/AGENTS.md)（Next.js）。

## 2. Git 提交规范（强制）

### 2.1 原子化提交（Atomic Commits）

- **以单个完整功能（或单一逻辑改动）作为提交的基本单位**。
- 一次提交只做一件事：新增一个独立功能、修复一个明确 Bug、完成一项文档/迁移变更；不要把无关重构、多个独立功能或纯格式化混入同一提交。
- 每次提交都必须保持仓库处于**可编译、测试通过、可独立回滚**的状态。

### 2.2 多行 Commit Message 格式

所有提交信息**必须使用多行格式**：第一行遵循 Conventional Commits 摘要，空一行后**必须补充一段详细正文**说明改动内容、设计动机与验证方式（禁止只有单行标题）。

```text
<type>(<scope>): <简明摘要，不超过 72 字符>

<一段详细说明：说明本次实现了什么具体能力、为什么采用该设计或取舍、
涉及哪些核心模块/表结构/接口变更，以及本地如何验证通过。>
```

- **常用 `type`**：
  - `feat`：新增功能或业务能力
  - `fix`：缺陷修复
  - `refactor`：不改变外部行为的结构重构
  - `docs`：架构设计、API 契约、阶段 Todo 或说明文档变更
  - `test`：补充或修复测试
  - `chore`：构建脚本、Docker、依赖或工程配置变更
  - `perf`：性能优化
- **常用 `scope`**：`agent`、`working-memory`、`chat`、`account`、`invite`、`media`、`rustfs`、`openai`、`tavily`、`temporal`、`httpapi`、`ws`、`infra`、`docs`、`app`、`admin`。

#### 正确示例

```text
feat(invite): implement invite-code redemption on user registration

Add atomic invite code validation and redemption inside the user registration
transaction in core/account and adapter/postgres. Registration now requires a
valid, enabled, unexpired invite code with remaining uses, incrementing
used_count and recording a row in invite_redemptions to prevent race conditions.
Verified with concurrent registration unit tests and postgres integration tests.
```

#### 错误示例（禁止）

```text
# 禁止：单行无详细正文
feat(invite): add invite code

# 禁止：多个不相关功能混在同一提交
feat(backend): add auth, rustfs upload, tavily tool and update readme
```
