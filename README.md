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
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
  <p>
    <img src="https://img.shields.io/badge/Go-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/PostgreSQL-4169E1?style=for-the-badge&logo=postgresql&logoColor=white" alt="PostgreSQL" />
    <img src="https://img.shields.io/badge/Temporal-000000?style=for-the-badge&logo=temporal&logoColor=white" alt="Temporal" />
    <img src="https://img.shields.io/badge/Redis-DC382D?style=for-the-badge&logo=redis&logoColor=white" alt="Redis" />
    <img src="https://img.shields.io/badge/Apache%20Kafka-231F20?style=for-the-badge&logo=apachekafka&logoColor=white" alt="Apache Kafka" />
    <img src="https://img.shields.io/badge/Elasticsearch-005571?style=for-the-badge&logo=elasticsearch&logoColor=white" alt="Elasticsearch" />
    <img src="https://img.shields.io/badge/React-61DAFB?style=for-the-badge&logo=react&logoColor=black" alt="React" />
    <img src="https://img.shields.io/badge/CubeSandbox-0052D9?style=for-the-badge" alt="CubeSandbox" />
    <img src="https://img.shields.io/badge/Playwright-2EAD33?style=for-the-badge" alt="Playwright" />
    <img src="https://img.shields.io/badge/SELinux-B71C1C?style=for-the-badge" alt="SELinux" />
  </p>
</div>

**Yuki** is an open-source, self-hostable personal AI assistant. Unlike session-based chat products, each assistant is a long-lived contact rather than a chat you open: it keeps one continuous history, remembers your preferences and ongoing work, can start conversations on its own schedule, shares topics you follow, and uses tools, code execution, and schedules to act on your behalf. The key difference is initiative: the assistant does not wait for your next prompt.

---

## Screenshots

<table>
  <tr>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-00-29-09-698_app.pagefault.yuki.jpg" alt="Interest selection during onboarding" width="200" />
      <br /><sub><b>Interest setup</b><br />Pick topics at signup</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-00-42-54-799_app.pagefault.yuki.jpg" alt="Image understanding and reminders" width="200" />
      <br /><sub><b>Image understanding</b><br />Responds to an uploaded X-ray and schedules the morning reminder</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-00-44-28-070_app.pagefault.yuki.jpg" alt="Schedules and calendar" width="200" />
      <br /><sub><b>Schedules</b><br />One-shot reminders and 15-minute stock monitoring</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-01-02-13-256_app.pagefault.yuki.jpg" alt="Assistant memory ledger" width="200" />
      <br /><sub><b>Assistant memory</b><br />Expense entries extracted from screenshots</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-01-25-44-775_app.pagefault.yuki.jpg" alt="Proactive chat messages" width="200" />
      <br /><sub><b>Proactive messages</b><br />Unprompted late-night check-ins with something interesting</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/admin-runs.png" alt="Admin run records" width="320" />
      <br /><sub><b>Run records</b><br />Scheduled and user-triggered runs with step counts and cache hits</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/admin-tool-review.png" alt="Admin tool review" width="320" />
      <br /><sub><b>Tool review</b><br />Playwright calls approved or rejected by policy</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/admin-risk-policy.png" alt="Admin risk policy" width="320" />
      <br /><sub><b>Risk policy</b><br />Sandbox egress limits for domains, IPs, ports, and BT traffic</sub>
    </td>
  </tr>
</table>

---

## Self-Hosting Guide

> [!NOTE]
> Deployment notes and known issues: [Deployment Pitfalls](docs/deployment-pitfalls.md).

Yuki has two deployment modes. The core deployment needs no sandbox infrastructure; cloud workspaces are optional.

| Mode | What you get | Extra requirements |
| :--- | :--- | :--- |
| **Core** | Endless chat, living memory, proactive sharing, schedules, web search, personal MCP tools | None |
| **Core + cloud workspaces** | Everything above, plus script execution, document/data analysis and file export inside isolated VMs | A CubeSandbox host with KVM or PVM, 8 GB+ RAM, and 50 GB+ of XFS storage for `/data/cubelet` |

### 1. Configure Environment

```bash
cp .env.example .env
```

Before exposing Yuki beyond localhost, update these values in `.env`:
- `JWT_SECRET` and `ENCRYPTION_KEY` (strong random secret; `ENCRYPTION_KEY` must be at least 64 hex characters)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`, `BOOTSTRAP_INVITE_CODE`
- `RUSTFS_PUBLIC_ENDPOINT` (publicly reachable object storage endpoint for signed media URLs)
- `CORS_ALLOWED_ORIGINS` (your Admin Console / Web origins)

LLM (OpenAI-compatible) and web search (Tavily) keys are optional in `.env`—you can configure and test them directly inside the Admin Console under **Providers**.

### 2. Start Infrastructure & Backend

```bash
docker compose --profile app up -d
```

This starts the shared services, pulls the prebuilt backend and Admin Console images from GHCR, and runs the one-shot migration. `yuki-migrate` seeds the initial admin and invite code and exits; the remaining services start after it completes. The Admin Console is served on `http://localhost:3000`. All application containers use host networking (Linux), so the `localhost` URLs in `.env` keep working and CubeSandbox / Xray on the host stay reachable.

To build the images from source instead of pulling them:

```bash
for service in migrate api worker indexer audit-sink; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

Set `YUKI_IMAGE_PREFIX` and `YUKI_IMAGE_TAG` in `.env` if you publish the images under your own namespace.

To run the Go services directly instead of in containers, start the infrastructure only and run them from source:

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API & WebSocket (:8080)
go -C backend run ./cmd/worker     # Agent loop, schedules & proactive friend loop
go -C backend run ./cmd/indexer    # Optional: episodic/archive hybrid search indexer
go -C backend run ./cmd/audit-sink # Optional: ClickHouse audit sink & risk policy sync
```

### 3. Admin Console

The Admin Console is already running on `http://localhost:3000`. Sign in with your bootstrap admin account to configure model providers and mint invite codes, and put the API behind an HTTPS reverse proxy (e.g. `https://yuki-api.example.com`) with WebSocket upgrade support enabled.

To develop or run it outside Compose:

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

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

### 5. Enable Cloud Workspaces (Optional)

Skip this section entirely for a core-only deployment. Without CubeSandbox, assistants still chat, remember, share, schedule, search the web, and call MCP tools; they just cannot run code, drive a browser, or export generated files.

#### 5.1 Deploy CubeSandbox

CubeSandbox runs each sandbox in a hardware-isolated microVM and needs either a host with `/dev/kvm` or the **PVM** host kernel on an ordinary x86_64 cloud VM (PVM does not support ARM64). For the latter, follow the official Tencent Cloud PVM deployment guide:

- English: <https://cubesandbox.com/guide/pvm-deploy.html>
- 简体中文: <https://cubesandbox.com/zh/guide/pvm-deploy.html>

The general requirements are root access, 8 GB+ RAM, and an XFS filesystem mounted at `/data/cubelet` with at least 50 GB free (200 GB+ recommended if you plan to keep several templates).

#### 5.2 Build and Register the Yuki Template

The base image bundles `yuki-sandboxd` (`:49990`) and CubeSandbox's `envd` (`:49983`). Build it from the repository root, pointing it at the host Xray / SOCKS gateway the sandboxes will egress through:

```bash
docker build -f sandbox/images/base/Dockerfile \
  --build-arg SANDBOX_HOST_XRAY_IP=<host-xray-ip> \
  --build-arg SANDBOX_HOST_XRAY_PORT=10808 \
  -t <registry>/yuki-sandbox-base:v1 .
docker push <registry>/yuki-sandbox-base:v1

cubemastercli tpl create-from-image \
  --image <registry>/yuki-sandbox-base:v1 \
  --writable-layer-size 2G \
  --expose-port 49983 \
  --expose-port 49990 \
  --probe 49983 \
  --probe-path /health \
  --allow-out-cidr <host-xray-ip>/32
```

The `--allow-out-cidr` entry is required when the host Xray address falls inside a private range, because CubeVS denies private CIDRs by default. Record the returned `template_id` for the next step.

#### 5.3 Configure Backend and Start the Egress Proxy

```env
CUBESANDBOX_API_URL=http://<cubesandbox-api>:3000
CUBESANDBOX_PROXY_URL=http://<cubesandbox-proxy>:8088
CUBESANDBOX_API_KEY=<your-cubesandbox-api-key>
CUBESANDBOX_TEMPLATE_ID=<template-id>
SANDBOX_HOST_XRAY_ADDR=<host-xray-ip>:10808
```

> [!WARNING]
> `xray-egress` forwards sandbox traffic through Xray-core. Some cloud providers prohibit proxy, relay, or circumvention traffic in their acceptable-use policies, and local law may restrict it. Review your provider's terms of service and your jurisdiction before enabling this container.

```bash
docker compose --profile app --profile sandbox up -d
```

The `sandbox` profile adds `xray-egress` on top of the core stack. Restart `api` and `worker`, then manage sandbox egress allow/block rules in the Admin Console under **Risk Policies**.

---

## Documentation

- [Contributing Guide](CONTRIBUTING.md)
- [Mobile App Product & Design Guidelines](docs/app/design-and-guidelines.md)
- [Admin Console Guidelines](docs/admin/frontend-guidelines.md)
- [REST API Spec](docs/api/openapi.yaml) · [WebSocket Event Protocol](docs/api/ws-events.yaml)
- [Technical Architecture](docs/backend-architecture.md) · [Phase 2 Design (Hybrid Memory & CubeSandbox)](docs/phase2/design.md)
- [Deployment Pitfalls](docs/deployment-pitfalls.md)

---

## Friend Links

- [Linux.do](https://linux.do/)

---

## License

MIT License © 2026 **AspirinMX**. See [LICENSE](LICENSE) for details.
