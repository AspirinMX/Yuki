# Yuki

[English](README.md) | [简体中文](README_zh-CN.md)

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Yuki** 是一款以**无限单流聊天**为核心体验的个人 AI 伙伴与助手应用。像在微信上和朋友发消息一样，每一位助手都是通讯录里的专属联系人：你们之间只有一条永不中断的聊天记录，它会记住你的偏好与过往、有事没事找你聊天、帮你把事情做完。

---

## 产品特色

### 1. 无限单流聊天，像联系真朋友一样自然
- **没有「新建话题」**：每位助手只有一条持续延伸的对话流，隔几天或几个月随时接着聊，不用重新交代背景。
- **贴近真人的聊天节奏**：助手会像真人一样分多条简短气泡回复，而不是一次性甩出一整屏长文；支持实时状态提示、消息引用回复、会话置顶、未读提醒以及图片和文件收发。
- **告别手动管上下文**：长对话的整理与归纳全部在后台静默完成，前台始终保持纯粹干净的聊天体验。

### 2. 越聊越懂你的长期记忆
- 自动记住你的习惯、偏好、正在推进的事情、历史对话细节与发过的文件，并在情况变化时自然更新旧记忆，不再反复犯错。
- 你可以随时在助手资料页查看或清理它记住的内容，掌控感完全在你手里。

### 3. 会主动找你的定时提醒
- 像设置手机闹钟一样可视化创建单次或周期任务（早间简报、日程提醒、每周复盘），也可以直接在聊天里随口一句「每周五下午五点提醒我」。
- 到点后助手会在聊天里主动发消息给你，把结果或提醒直接送到手边。

### 4. 自由扩展你的 MCP 工具
- 支持接入个人常用的 MCP 服务（笔记、日历、代码仓库、个人接口等），并可按需为不同助手单独开启或关闭。
- 内置联网搜索与网页阅读能力，遇到实时信息或文章链接时直接查证并给出结论。

### 5. 不只陪聊，更能真正动手做事
- 直接在聊天里发图片、PDF、表格或代码文件即可理解与处理。
- 当任务需要写脚本、做数据分析或转换文件时，每位助手都有独立的云端工作区，处理完直接把成品文件发回聊天框。

### 6. 精致的日常手感，也适合小圈子自建使用
- **移动端客户端（`frontend/app`）**：面向日常使用的原生客户端（Android 优先，同时支持 iOS / Web，包名 `app.pagefault.yuki`），采用悬浮液态玻璃岛屿、果冻物理动效与线性马达触感反馈，绝不把晦涩的开发者参数塞进聊天界面。
- **管理后台（`frontend/admin`）**：配套清爽的 Web 管理控制台，方便为自己、家人或小团队自托管——统一管理邀请码准入、成员账号、助手模板、模型与搜索配置以及安全风控策略。

---

## 仓库内容

| 模块 | 路径 | 说明 |
| :--- | :--- | :--- |
| **Yuki 客户端** | [`frontend/app`](frontend/app) | 移动端应用，提供无限单流聊天、附件收发、MCP 扩展与定时提醒 |
| **管理后台** | [`frontend/admin`](frontend/admin) | Web 运营控制台，用于邀请码、成员、助手模板、模型配置与安全管理 |
| **后端服务** | [`backend`](backend) | 可自托管的服务端，驱动实时聊天、记忆、定时任务、工具与云端工作区 |

---

## 快速体验

### 1. 准备配置

```bash
cp .env.example .env
```

按需修改 `.env`（非本机部署请务必更换强随机的 `JWT_SECRET` 与 `ENCRYPTION_KEY`）。大模型与联网搜索密钥既可填在 `.env` 中，也可启动后在管理后台直接配置。

### 2. 启动依赖与后端服务

```bash
# 启动依赖服务（也可使用 docker compose）
podman compose -f docker-compose.yaml up -d

# 初始化数据库并启动服务
go -C backend run ./cmd/migrate
go -C backend run ./cmd/api
go -C backend run ./cmd/worker
```

### 3. 启动管理后台与移动端

```bash
# 管理后台
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin dev

# 移动端客户端
cp frontend/app/.env.example frontend/app/.env.local
pnpm --dir frontend/app install
pnpm --dir frontend/app start
# 或直接编译安装到 Android 真机（app.pagefault.yuki）：
# pnpm --dir frontend/app android
```

使用 `.env` 中的初始管理员账号（默认 `admin@yuki.local` / `changeme123456`）登录管理后台，配置模型服务并生成邀请码即可开始使用。

---

## 更多文档

如果你想进一步了解设计规范、接口协议、底层技术实现或参与贡献：

- [贡献指南](CONTRIBUTING.md)
- [移动端产品定位与设计规范](docs/app/design-and-guidelines.md)
- [管理后台设计规范](docs/admin/frontend-guidelines.md)
- [REST 接口规范](docs/api/openapi.yaml) · [WebSocket 事件协议](docs/api/ws-events.yaml)
- [技术架构设计](docs/backend-architecture.md) · [Phase 2 扩展设计](docs/phase2/design.md)

---

## 开源许可

本项目采用 [MIT License](LICENSE) 开源 © 2026 **AspirinMX**。
