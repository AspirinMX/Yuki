# Yuki

[English](README.md) | [简体中文](README_zh-CN.md)

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Yuki** is a personal AI companion and assistant app built around **endless, Telegram-style conversations**. Each assistant in Yuki is a persistent contact in your inbox: one continuous timeline, memory that evolves with you, proactive reminders, your own MCP tools, and a private workspace to actually get things done.

---

## Why Yuki?

### 1. One Endless Conversation, Like Messaging a Real Friend
- **No "New Chat" button**: Every assistant has a single continuous timeline—just pick up where you left off days or months later.
- **Natural messaging rhythm**: Assistants reply in short, human-like bubbles instead of dumping walls of text, with real-time typing/activity status, message quoting, pinned chats, unread badges, and image/file sharing.
- **Zero context babysitting**: Long history stays organized quietly in the background so you never have to clear a chat or copy-paste summaries.

### 2. Memory That Grows With You
- Assistants remember your habits, preferences, ongoing projects, past discussions, and shared documents—and automatically update outdated facts as things change.
- You can inspect and edit an assistant's active memory right from its profile whenever you want.

### 3. Proactive Reminders & Scheduled Check-Ins
- Create one-time or recurring schedules visually (daily briefings, habit nudges, weekly wrap-ups), or simply tell your assistant *"remind me every Friday at 5 PM"* in chat.
- When it's time, your assistant messages you proactively inside the same thread.

### 4. Bring Your Own Tools with MCP
- Connect your own MCP servers (notes, calendars, repos, personal APIs) in one place and choose which assistants have access.
- Built-in web search and reading let assistants verify live information and summarize links on the spot.

### 5. Real Work, Not Just Answers
- Send images, PDFs, spreadsheets, or code files directly in chat.
- When a task calls for running scripts, processing data, or generating artifacts, each assistant has its own isolated cloud workspace and can send finished files straight back to your chat.

### 6. Crafted for Everyday Use—and Easy to Self-Host for Your Group
- **Mobile App (`frontend/app`)**: Android-first (with iOS & Web support) consumer app (`app.pagefault.yuki`) crafted with floating Liquid Glass surfaces, fluid spring motion, tactile haptics, and a distraction-free interface with zero developer clutter.
- **Admin Console (`frontend/admin`)**: Clean web dashboard for running Yuki for yourself, your family, or a small community—manage invite codes, members, assistant templates, model/search providers, usage, and safety guardrails.

---

## What's Inside

| App | Path | Purpose |
| :--- | :--- | :--- |
| **Yuki App** | [`frontend/app`](frontend/app) | Mobile client for endless chat, attachments, MCP extensions, and schedules |
| **Admin Console** | [`frontend/admin`](frontend/admin) | Web console for invites, users, assistant templates, providers, and safety controls |
| **Backend Server** | [`backend`](backend) | Self-hostable server powering real-time chat, memory, scheduling, tools, and workspaces |

---

## Quick Start

### 1. Prepare Environment

```bash
cp .env.example .env
```

Edit `.env` if needed (set strong `JWT_SECRET` and `ENCRYPTION_KEY` for non-local deployments). Model and search API keys can be set in `.env` or configured directly in the Admin Console after launch.

### 2. Start Dependencies & Server

```bash
# Start local services (or use `docker compose`)
podman compose -f docker-compose.yaml up -d

# Initialize database & start server
go -C backend run ./cmd/migrate
go -C backend run ./cmd/api
go -C backend run ./cmd/worker
```

### 3. Launch Admin Console & Mobile App

```bash
# Admin Console
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin dev

# Mobile App
cp frontend/app/.env.example frontend/app/.env.local
pnpm --dir frontend/app install
pnpm --dir frontend/app start
# Or build & install on Android (app.pagefault.yuki):
# pnpm --dir frontend/app android
```

Sign in to the Admin Console with the bootstrap account from `.env` (default: `admin@yuki.local` / `changeme123456`) to configure model providers and generate invite codes for users.

---

## Further Reading

Looking for technical specs, architecture details, or contribution guidelines?

- [Contributing Guide](CONTRIBUTING.md)
- [Mobile App Product & Design Guidelines](docs/app/design-and-guidelines.md)
- [Admin Console Guidelines](docs/admin/frontend-guidelines.md)
- [REST & WebSocket API Specs](docs/api/openapi.yaml) · [WebSocket Events](docs/api/ws-events.yaml)
- [Technical Architecture Docs](docs/backend-architecture.md) · [Phase 2 Design](docs/phase2/design.md)

---

## License

MIT License © 2026 **AspirinMX**. See [LICENSE](LICENSE) for details.
