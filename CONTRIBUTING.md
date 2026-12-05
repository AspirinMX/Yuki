# Contributing to Yuki

欢迎参与 Yuki 开发。请按改动范围查阅项目规范，并以原子提交交付改动。

## 1. 参与开发前必读

动手前请阅读与改动相关的文档。

1. **后端架构**：改动后端架构、模块边界、数据库、Agent Loop、工作记忆或模型接入时，阅读 [docs/backend-architecture.md](docs/backend-architecture.md)。
2. **接口契约**：涉及接口变更时，先查阅并同步更新 `docs/api/` 下的 OpenAPI（`openapi.yaml`）与客户端 WebSocket 协议（`ws-events.yaml`）。
3. **前端子项目规范**：修改前端时，分别阅读 [frontend/app/AGENTS.md](frontend/app/AGENTS.md)（Expo）或 [frontend/admin/AGENTS.md](frontend/admin/AGENTS.md)（Next.js）。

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
  - `docs`：架构设计、API 契约或说明文档变更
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
