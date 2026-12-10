<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>Your next AI assistant doesn't have to feel like an AI assistant.</strong></p>
  <p>Wake up from an afternoon nap to a real friend checking in—not just another wall of newsletter notifications.</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="https://yuki.pagefault.app">Website</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** is an open-source, self-hostable personal AI assistant. Unlike session-based chat products, each assistant is a long-lived contact rather than a chat you open: it keeps one continuous history, remembers your preferences and ongoing work, can start conversations on its own schedule, shares topics you follow, and uses tools, code execution, and schedules to act on your behalf. The key difference is initiative: the assistant does not wait for your next prompt.

> [!NOTE]
> The project is currently in an early stage of development and may contain a number of bugs. If you encounter any issues, please report them in issues, and I will do my best to fix them.

---

## Screenshots

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="Yuki sharing a story in chat" width="200" />
      <br /><sub>Proactive sharing</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="Assistant memory screen" width="200" />
      <br /><sub>Assistant memory</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="Image question and answer in chat" width="200" />
      <br /><sub>Image questions</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="Calendar with upcoming reminders" width="200" />
      <br /><sub>Scheduled reminders</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="Product availability checked in a browser" width="200" />
      <br /><sub>Browser sandbox</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="Admin run trace with tool calls" width="320" />
      <br /><sub>Run trace</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="Admin security audit log" width="320" />
      <br /><sub>Security audit</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="Per-user risk policy settings" width="320" />
      <br /><sub>Risk policies</sub>
    </td>
  </tr>
</table>

---

## Self-Hosting Guide

> [!NOTE]
> E2B desktop, encrypted backups, noVNC gateway and Xray BYOP design: [E2B sandbox rearchitecture](docs/e2b-sandbox-rearchitecture.md).

Yuki has two deployment modes. The core deployment needs no sandbox infrastructure; cloud workspaces are optional.

| Mode | What you get | Extra requirements |
| :--- | :--- | :--- |
| **Core** | Endless chat, living memory, proactive sharing, schedules, web search, personal MCP tools | None |
| **Core + cloud workspaces** | Everything above, plus shell/file tools and a browser inside an isolated E2B desktop with an encrypted backup | An E2B Cloud API key; RustFS for backups; `YUKI_MASTER_KEY`; optional public Xray SOCKS5 |

### 1. Configure Environment

```bash
cp .env.example .env
```

Before exposing Yuki beyond localhost, update these values in `.env`:
- `JWT_SECRET` and `ENCRYPTION_KEY` (strong random secret; `ENCRYPTION_KEY` must be at least 64 hex characters)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`
- `RUSTFS_PUBLIC_ENDPOINT` (publicly reachable object storage endpoint for signed media URLs)
- `CORS_ALLOWED_ORIGINS` (your Admin Console / Web origins)

LLM (OpenAI-compatible) and web search (Tavily) keys are optional in `.env`—you can configure and test them directly inside the Admin Console under **Providers**.

### 2. Start Infrastructure & Backend

```bash
docker compose --profile app up -d
```

This starts the shared services, pulls the prebuilt backend and Admin Console images from GHCR, and runs the one-shot migration. `yuki-migrate` seeds the initial admin and exits; the remaining services start after it completes. The Admin Console is served on `http://localhost:3000`. All application containers use host networking (Linux), so the `localhost` URLs in `.env` keep working.

To build the images from source instead of pulling them:

```bash
for service in migrate api worker; do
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
go -C backend run ./cmd/worker     # Agent loop, schedules, L3 summary, ES indexer & RustFS audit archiver
```

`worker` hosts the Temporal queues (`yuki-agent-queue` and `yuki-summary-queue`) alongside the PostgreSQL outbox consumers for Elasticsearch memory indexing and RustFS audit archiving in one process. Use `go -C backend run ./cmd/worker --reindex` to rebuild Elasticsearch from PostgreSQL or `--replay-dlq` to retry dead-lettered outbox rows.

### 3. Admin Console

The Admin Console is already running on `http://localhost:3000`. Sign in with your bootstrap admin account to configure model providers and grant credits, and put the API behind an HTTPS reverse proxy (e.g. `https://yuki-api.example.com`) with WebSocket upgrade support enabled.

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
  - Optionally customize `api_url`, `build_type` (`release` / `debug`), and target ABIs (`arm64-v8a` by default; other ABIs can be set explicitly).
  - Optional repository secrets: `ANDROID_KEYSTORE_*` for custom release signing, and `GOOGLE_SERVICES_JSON_BASE64` + `EXPO_EAS_PROJECT_ID` to enable background Android push notifications via FCM / Expo Push.
- **Locally**:
  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # Optionally set EXPO_PUBLIC_API_URL=https://yuki-api.example.com in .env.local
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 5. Enable Cloud Workspaces (Optional)

Skip this section for a core-only deployment. Without E2B, assistants still chat, remember, share, schedule, search the web, and call MCP tools; they cannot use shell, file, or browser tools.

#### 5.1 Build the E2B Desktop Template

```bash
cd sandbox/e2b
E2B_API_KEY=<your-e2b-key> ./build.sh
```

The template is Ubuntu 24.04 + XFCE + Google Chrome stable + X11VNC/noVNC + LibreOffice + fcitx5. It is built as `yuki-desktop-v1` with 2 vCPU, 4 GB RAM, and a 15 minute auto-pause timeout.

#### 5.2 Configure the Backend

```env
E2B_API_KEY=<your-e2b-key>
E2B_TEMPLATE_ID=yuki-desktop-v1
DESKTOP_PUBLIC_URL=https://yuki-api.example.com
DESKTOP_MAX_RUNTIME=15m
YUKI_MASTER_KEY=<32-byte-base64>
RUSTFS_ENDPOINT=http://rustfs:9000
RUSTFS_BUCKET=yuki-media
```

`YUKI_MASTER_KEY` wraps each user's backup DEK. Pause and destroy create verified restic snapshots in `RUSTFS_BUCKET/desktop-backups`; keep the master key stable or old backups become unreadable.

For Xray egress audit and dynamic blocking, configure a public TLS SOCKS5 inbound and point E2B at it:

```env
E2B_EGRESS_PROXY_ADDR=xray.example.com:1080
E2B_EGRESS_PROXY_USER=<user-id>
E2B_EGRESS_PROXY_PASS=<socks-password>
E2B_EGRESS_PROXY_TLS=true
E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com
XRAY_API_ADDR=127.0.0.1:10085
```

`docker compose --profile app up -d` restarts the API and worker with the new configuration.

#### 5.3 Optional Lightweight JavaScript Sandbox

The optional `yuki-js-worker` runs JavaScript ES modules in isolated Deno/V8 subprocesses under the host **gVisor `runsc`** runtime. Install a pinned `runsc` and register it with Docker before enabling the `js` profile (`infra/gvisor/install-runsc.sh`). Use `export default` for the JSON result and `console.log` for logs. Standard `import`, `await`, `crypto.subtle`, `TextEncoder`, and `TextDecoder` are available, along with `node:crypto`, `node:buffer`, `node:util`, `node:url`, and `node:zlib`.

The image bundles `lodash`, `date-fns`, `decimal.js`, `fast-xml-parser`, `papaparse`, `semver`, `smol-toml`, `yaml`, and `zod`. Import them by package name. Module loading is offline, and scripts have no access to the network, host files, environment, or subprocesses.

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<shared-random-token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

`run_code` is registered only when `JS_WORKER_ADDR` is non-empty. The worker defaults to four concurrent executions, a 30-second deadline, 128 KiB of code, and a 256 MiB V8 heap per execution. Build the worker image from source with:

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

With the worker configured, `AGENT_PTC_MODE=mixed` enables both direct tool calls and programmatic calls from JavaScript. Set it to `only` to route the main agent through `run_code` and its programmatic tool catalog, or `off` to keep `run_code` for computation alongside direct calls. Apply the database migrations and update the JS worker before enabling PTC.

Use `await tools.schedule_list({})` or `await tools.core_memory_read_all({})` from a script. Use `Promise.all` for independent reads, `export default` for the result sent to the model, and `await tools.send_message({ content })` to send a user message.

For a local build, run `npm ci --ignore-scripts`, `npm run build`, and `cargo test --locked` in `backend/js-worker`. The Rust build requires CMake and libclang.

---

## Documentation

- [Contributing Guide](CONTRIBUTING.md)
- [Mobile App Product & Design Guidelines](docs/app/design-and-guidelines.md)
- [Admin Console Guidelines](docs/admin/frontend-guidelines.md)
- [REST API Spec](docs/api/openapi.yaml) · [WebSocket Event Protocol](docs/api/ws-events.yaml)
- [Technical Architecture](docs/backend-architecture.md)
- [E2B sandbox rearchitecture](docs/e2b-sandbox-rearchitecture.md)

---

## Friend Links

- [Linux.do](https://linux.do/)

---

## Contributors

[![Yuki contributors](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## Star History

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Yuki GitHub star history chart" />
  </picture>
</a>

---

## License

MIT License © 2026 **AspirinMX**. See [LICENSE](LICENSE) for details.
