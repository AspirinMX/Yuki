<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>Your next AI assistant doesn't have to feel like an AI assistant.</strong></p>
  <p>Wake up from an afternoon nap to a real friend checking in—not just another wall of newsletter notifications.</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="https://yuki.pagefault.app">Website</a>
  </p>
  <p>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** is an open-source, self-hostable personal AI companion built around **endless, WeChat/Telegram-style conversations**. Every assistant in Yuki lives like a real contact in your inbox: no "New Chat" resets, one continuous timeline, evolving memory that self-corrects, spontaneous check-ins and interest-based sharing, visual schedules, MCP tools, and isolated cloud workspaces to get real work done.

---

## Screenshots

<table>
  <tr>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-05-10-25-123_app.pagefault.yuki.jpg" alt="Multi-bubble chat with contextual memory" width="210" />
      <br /><sub><b>Human Rhythm + Living Memory</b><br />Checks live weather and remembers tomorrow's hospital visit</sub>
    </td>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-05-32-25-423_app.pagefault.yuki.jpg" alt="Live web search and self-updating memory" width="210" />
      <br /><sub><b>Web Search + Self-Correction</b><br />Clickable source chips and automatic memory updates</sub>
    </td>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-04-44-27-138_app.pagefault.yuki.jpg" alt="Onboarding interest cards" width="210" />
      <br /><sub><b>Zero-Config Interest Cards</b><br />Pick topics once; friends casually share fresh finds</sub>
    </td>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-05-08-28-491_app.pagefault.yuki.jpg" alt="Visual calendar schedules" width="210" />
      <br /><sub><b>Natural Schedules + Calendar</b><br />One casual message creates rich context-aware reminders</sub>
    </td>
  </tr>
</table>

---

## Highlights

### 1. One Endless Conversation, Like Messaging a Real Friend
- **No "New Chat" button**: Every assistant keeps a single continuous timeline—pick up seamlessly days or months later without re-explaining who you are.
- **Human-like messaging rhythm**: Replies arrive as short natural bubbles with a live activity island, quote-replies, pinned contacts, unread badges, Markdown & copyable code blocks, image lightbox, attachment previews/sharing, and instant offline cache loading.
- **Zero context babysitting**: Long conversation history compacts quietly in the background so the chat always stays clean and responsive.

### 2. Friends Who Reach Out First & Share Things You Actually Care About
- **Spontaneous check-ins**: A random companion checks in on you from time to time—remembering what you talked about earlier rather than sitting silently waiting for prompts.
- **Effortless interest sharing**: Select topics on clean onboarding cards right after signup (AI & Tech, Open Source, Hardware, Finance, Trending, Film & Books, Science, etc.). Assistants share timely stories powered by a **self-hosted NewsNow** container with shared caching—zero per-user news API bills.

### 3. Memory That Evolves and Corrects Itself
- Automatically remembers your name, habits, ongoing plans, past discussions, and shared files—and proactively fixes outdated facts when things change.
- Transparent and editable anytime from each assistant's profile.

### 4. Casual Reminders & Apple-Style Visual Calendar
- Simply say *"remind me to go to the hospital at 7:30 AM tomorrow"* in chat and your assistant schedules a reminder complete with context and checklist—then messages you right inside the same thread when it's time.
- Manage one-time, daily, weekly, monthly, and fixed-interval (every N minutes) schedules visually with zero raw cron syntax.

### 5. Real Work Beyond Chat
- **Isolated Cloud Workspaces (CubeSandbox)**: Drop images, PDFs, spreadsheets, or code into chat. When a task requires running scripts, crunching data, or producing files, each assistant works inside its own isolated VM sandbox and sends finished files right back.
- **Personal MCP Tools & Live Web Search**: Connect your own MCP servers (notes, calendars, repos, internal APIs) per assistant, alongside built-in web lookup with clickable source chips.

### 6. Native Consumer Craft, Built for Easy Self-Hosting
- **Mobile App (`frontend/app`)**: Android-first (plus iOS & Web, package `app.pagefault.yuki`) crafted with floating Liquid Glass islands, jelly spring physics, linear-motor haptics, and zero developer clutter.
- **Admin Console (`frontend/admin`)**: Clean Next.js + Arco Design dashboard for invite codes, users, assistant templates, model/search providers, risk guardrails, and audit logs.
- **Landing Page (`frontend/landing`)**: Standalone single-screen aurora fluted-glass site ready for Cloudflare Pages or Vercel.

---

## Repository Layout

| Module | Path | Description |
| :--- | :--- | :--- |
| **Yuki App** | [`frontend/app`](frontend/app) | Expo / React Native mobile client (endless chat, interest onboarding, calendar schedules, MCP, attachments) |
| **Admin Console** | [`frontend/admin`](frontend/admin) | Next.js + Arco Design operations & safety dashboard |
| **Landing Page** | [`frontend/landing`](frontend/landing) | Vite + WebGL aurora fluted-glass single-screen landing page |
| **Backend Server** | [`backend`](backend) | Go services (API/WS, Temporal agent loop, memory indexer, proactive chat, audit sink, sandbox orchestration) |
| **Sandbox & Infra** | [`sandbox`](sandbox) · [`infra`](infra) | CubeSandbox base VM image, Xray egress proxy, database/CDC init configs |

---

## Self-Hosting Guide

### 1. Configure Environment & Start Infrastructure

```bash
cp .env.example .env
```

Before exposing Yuki beyond localhost, update these values in `.env`:
- `JWT_SECRET` and `ENCRYPTION_KEY` (strong random secret; `ENCRYPTION_KEY` must be at least 64 hex characters)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`, `BOOTSTRAP_INVITE_CODE`
- `RUSTFS_PUBLIC_ENDPOINT` (publicly reachable object storage endpoint for signed media URLs)
- `CORS_ALLOWED_ORIGINS` (your Admin Console / Web origins)

LLM (OpenAI-compatible) and web search (Tavily) keys are optional in `.env`—you can configure and test them directly inside the Admin Console under **Providers**.

Build and start the infrastructure stack (or substitute `podman compose -f docker-compose.yaml`):

```bash
docker compose up -d --build
```

> Skip `xray-egress` if you are not enabling cloud sandboxes yet. The `newsnow` container starts automatically with Compose to power zero-cost interest sharing.

### 2. Migrate Database & Run Backend + Admin Console

```bash
# 1. Run database migrations & seed the initial admin + invite code
go -C backend run ./cmd/migrate

# 2. Start backend services (run under systemd / supervisor / containers in production)
go -C backend run ./cmd/api        # HTTP API & WebSocket (:8080)
go -C backend run ./cmd/worker     # Agent loop, schedules & proactive friend loop
go -C backend run ./cmd/indexer    # Optional: episodic/archive hybrid search indexer
go -C backend run ./cmd/audit-sink # Optional: ClickHouse audit sink & risk policy sync

# 3. Build & start Admin Console (:3000)
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

Sign in to the Admin Console with your bootstrap admin account to configure model providers and mint invite codes, and put the API behind an HTTPS reverse proxy (e.g. `https://yuki-api.example.com`) with WebSocket upgrade support enabled.

### 3. Configure CubeSandbox for Cloud Workspaces (Optional)

To let assistants execute scripts, analyze files, and export deliverables inside isolated per-assistant workspaces, deploy **CubeSandbox** (supports KVM as well as PagetableVM on standard cloud VMs without nested virtualization):

1. Build the base sandbox template image from [`sandbox/images/base/Dockerfile`](sandbox/images/base/Dockerfile) (default template ID: `yuki-sandbox-base-v1`, bundling `yuki-sandboxd`).
2. Configure CubeSandbox and egress proxy settings in `.env`:
   ```env
   CUBESANDBOX_API_URL=http://<cubesandbox-api>:3000
   CUBESANDBOX_PROXY_URL=http://<cubesandbox-proxy>:8088
   CUBESANDBOX_API_KEY=<your-cubesandbox-api-key>
   CUBESANDBOX_TEMPLATE_ID=yuki-sandbox-base-v1
   SANDBOX_HOST_XRAY_ADDR=<host-xray-ip>:10808
   ```
3. Start `docker compose up -d --build xray-egress` and manage sandbox egress allow/block rules in the Admin Console under **Risk Policies**.

> Without CubeSandbox, endless chat, living memory, proactive sharing, schedules, web search, and personal MCP tools all continue to work out of the box.

### 4. Connect the Mobile App (Switch URL In-App or Build Your Own APK)

The app defaults to **`https://yuki-api.pagefault.app`**. For self-hosted instances, choose either option:

#### Option A: Point the Prebuilt App to Your Server (Recommended)
1. Download and install the Android APK from [Releases](https://github.com/AspirinMX/yuki/releases) or GitHub Actions Artifacts.
2. On the **Login screen**, tap the top-right `•••` menu → **Server Address (服务器地址)**.
3. Enter your backend URL (e.g. `https://yuki-api.example.com`), tap **Test Connection** to verify latency, and tap **Save** (you can reset to the default address anytime).

#### Option B: Build a Custom APK Yourself
- **Via GitHub Actions (Recommended)**: Fork the repository and run **Actions → Build Android APK → Run workflow**:
  - Optionally customize `api_url`, `build_type` (`release` / `debug`), and target ABIs (all four ABIs `armeabi-v7a,arm64-v8a,x86,x86_64` are included by default).
  - Optional repository secrets: `ANDROID_KEYSTORE_*` for custom release signing, and `GOOGLE_SERVICES_JSON_BASE64` + `EXPO_EAS_PROJECT_ID` to enable background Android push notifications via FCM / Expo Push.
- **Locally**:
  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # Optionally set EXPO_PUBLIC_API_URL=https://yuki-api.example.com in .env.local
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

---

## Documentation

- [Contributing Guide](CONTRIBUTING.md)
- [Mobile App Product & Design Guidelines](docs/app/design-and-guidelines.md)
- [Admin Console Guidelines](docs/admin/frontend-guidelines.md)
- [REST API Spec](docs/api/openapi.yaml) · [WebSocket Event Protocol](docs/api/ws-events.yaml)
- [Technical Architecture](docs/backend-architecture.md) · [Phase 2 Design (Hybrid Memory & CubeSandbox)](docs/phase2/design.md)

---

## License

MIT License © 2026 **AspirinMX**. See [LICENSE](LICENSE) for details.
