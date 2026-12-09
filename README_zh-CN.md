<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>你的下一个 AI 助手，何必是 AI 助手。</strong></p>
  <p>午睡醒来点亮屏幕，除了公众号推送，总该有个朋友找你聊聊。</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="https://yuki.pagefault.app">官网</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** 是一个开源、可自托管的个人 AI 助手。与以会话为单位的聊天产品不同，每个助手都是一位长期存在的联系人，而不是一个等你打开的对话框：它保留同一条对话历史，记得你的偏好和正在推进的事情，会按自己的节奏主动找你、分享你关注的话题，也能调用工具、执行代码和创建定时提醒。核心区别在于主动性：它不必等你先开口。

> [!NOTE]
> 项目目前处于早期开发阶段，可能存在较多 bug，若遇到了麻烦反馈在 issue 区，我会尽力修复

---

## 实机预览

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="助手主动分享话题" width="200" />
      <br /><sub>主动分享</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="助手记忆页面" width="200" />
      <br /><sub>助手记忆</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="聊天里的图片问答" width="200" />
      <br /><sub>图片问答</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="显示待办提醒的定时日历" width="200" />
      <br /><sub>定时提醒</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="通过浏览器查询商品库存" width="200" />
      <br /><sub>浏览器沙箱</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="管理后台运行追踪详情" width="320" />
      <br /><sub>运行追踪</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="管理后台安全审计日志" width="320" />
      <br /><sub>安全审计</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="管理后台单用户风控策略" width="320" />
      <br /><sub>风控策略</sub>
    </td>
  </tr>
</table>

---

## 自部署指南

> [!NOTE]
> E2B 桌面、加密备份、noVNC 网关与 Xray BYOP 的设计见 [E2B 沙箱重构计划](docs/e2b-sandbox-rearchitecture.md)。

Yuki 有两种部署方式：核心版不需要任何沙箱基础设施，云端工作区按需开启。

| 模式 | 能力 | 额外要求 |
| :--- | :--- | :--- |
| **核心版** | 无限聊天、长期记忆、主动分享、定时提醒、联网搜索、个人 MCP | 无 |
| **核心版 + 云端工作区** | 在此基础上增加隔离桌面内的 Shell/文件工具与浏览器 | E2B Cloud API key；RustFS 备份；`YUKI_MASTER_KEY`；可选公网 Xray SOCKS5 |

### 第一步：准备配置

```bash
cp .env.example .env
```

公网自部署前，请务必修改 `.env` 中的以下关键配置：
- `JWT_SECRET`、`ENCRYPTION_KEY`（至少 64 位十六进制随机串）
- `BOOTSTRAP_ADMIN_EMAIL`、`BOOTSTRAP_ADMIN_PASSWORD`
- `RUSTFS_PUBLIC_ENDPOINT`（设为外部可访问的对象存储地址，用于图片与文件预签名下载）
- `CORS_ALLOWED_ORIGINS`（填入你的管理后台与 Web 域名）

大模型（OpenAI 兼容接口）与联网搜索（Tavily）密钥可留空，服务启动后直接在管理后台「模型与服务商」页面可视化配置与在线测通。

### 第二步：启动基础设施与后端

```bash
docker compose --profile app up -d
```

一条命令会启动共享服务、拉取 GHCR 上预构建的后端与管理后台镜像，并执行一次性数据库迁移。`yuki-migrate` 初始化管理员后退出，其余服务在迁移完成后启动；管理后台监听 `http://localhost:3000`。所有应用容器使用 host 网络（Linux），因此 `.env` 里的 `localhost` 地址无需修改。

如需从源码构建镜像：

```bash
for service in migrate api worker pipeline; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

如果在自己的命名空间发布镜像，修改 `.env` 中的 `YUKI_IMAGE_PREFIX` 与 `YUKI_IMAGE_TAG`。

如不使用容器运行后端，可以只启动基础设施，再直接跑 Go 服务：

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API & WebSocket（默认 :8080）
go -C backend run ./cmd/worker     # 助手对话循环、定时提醒与异步 L3 摘要 worker
go -C backend run ./cmd/pipeline   # 可选：长期记忆索引器 + ClickHouse/RustFS 审计落盘
```

`worker` 在同一进程内运行 agent 队列与 L3 摘要队列（`yuki-summary-queue`），摘要仍异步生成；`pipeline` 在同一进程内运行记忆索引器与 audit-sink 两个 Kafka consumer。

### 第三步：管理后台

管理后台已随 Compose 启动在 `http://localhost:3000`。使用 `.env` 中的初始管理员账号登录，配置模型服务并发放额度，并将后端 API 反代为 HTTPS 域名（如 `https://yuki-api.example.com`，记得开启 WebSocket 升级转发）。

本地开发或脱离 Compose 运行时：

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 第四步：连接你的后端（App 内修改 URL 或自行编译 APK）

App 默认连接的后端地址为 **`https://yuki-api.pagefault.app`**，自部署用户有两种接入方式：

#### 方式一：直接在 App 内切换服务器地址（推荐，免编译）
1. 从本仓库的 [Releases](https://github.com/AspirinMX/yuki/releases) 或 GitHub Actions Artifacts 下载安装 Android APK。
2. 打开 App，在**登录页右上角点击 `•••` 菜单 →「服务器地址」**。
3. 输入你的自部署后端地址（如 `https://yuki-api.example.com`），点击**「测试连接」**确认延迟与连通性后点击**「保存」**即可（随时可一键「恢复默认地址」）。

#### 方式二：自行编译定制 APK
- **GitHub Actions 云编译（推荐）**：Fork 仓库后进入 **Actions → Build Android APK → Run workflow**：
  - 可直接填写自定义默认 `api_url`、`build_type`（`release` / `debug`）与架构（默认仅打包 `arm64-v8a`，也可显式指定其他 ABI）；
  - 可选配置仓库 Secrets：`ANDROID_KEYSTORE_*`（自定义正式签名）、`GOOGLE_SERVICES_JSON_BASE64` + `EXPO_EAS_PROJECT_ID`（开启 Android 离线 FCM 推送）。
- **本地编译安装**：
  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # 按需在 frontend/app/.env.local 中设置 EXPO_PUBLIC_API_URL=https://yuki-api.example.com
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 第五步：开启云端工作区（可选）

纯核心版部署可以跳过本节。没有 E2B 时，聊天、长期记忆、主动分享、定时提醒、联网搜索与个人 MCP 均正常可用；助手只是不能使用 Shell、文件与浏览器工具。

#### 5.1 构建 E2B 桌面模板

```bash
cd sandbox/e2b
E2B_API_KEY=<your-e2b-key> ./build.sh
```

模板包含 Ubuntu 24.04、XFCE、Google Chrome stable、X11VNC/noVNC、LibreOffice 与 fcitx5，构建为 `yuki-desktop-v1`，规格 2 vCPU / 4 GB，单次运行 15 分钟自动 pause。

#### 5.2 配置后端

```env
E2B_API_KEY=<your-e2b-key>
E2B_TEMPLATE_ID=yuki-desktop-v1
DESKTOP_PUBLIC_URL=https://yuki-api.example.com
DESKTOP_MAX_RUNTIME=15m
YUKI_MASTER_KEY=<32-byte-base64>
RUSTFS_ENDPOINT=http://rustfs:9000
RUSTFS_BUCKET=yuki-media
```

`YUKI_MASTER_KEY` 用于包裹每个用户的备份 DEK。pause/destroy 会把经过校验的 restic 快照写入 `RUSTFS_BUCKET/desktop-backups`；master key 必须保持稳定，否则旧备份无法解密。

如需 Xray 出网审计与动态拦截，配置公网 TLS SOCKS5 入站，并让 E2B 使用它：

```env
E2B_EGRESS_PROXY_ADDR=xray.example.com:1080
E2B_EGRESS_PROXY_USER=<user-id>
E2B_EGRESS_PROXY_PASS=<socks-password>
E2B_EGRESS_PROXY_TLS=true
E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com
XRAY_API_ADDR=127.0.0.1:10085
```

`docker compose --profile app up -d` 会重启 API 与 worker 并加载新配置。

#### 5.3 可选的轻量 JavaScript 沙箱

可选的 `yuki-js-worker` 在宿主 **gVisor `runsc`** 下运行隔离的 Deno/V8 子进程。启用 `js` profile 前，先用 `infra/gvisor/install-runsc.sh` 安装并注册固定版本的 `runsc`。用 `export default` 返回 JSON 结果，用 `console.log` 记录日志。支持标准 `import`、`await`、`crypto.subtle`、`TextEncoder`、`TextDecoder`，以及 `node:crypto`、`node:buffer`、`node:util`、`node:url` 和 `node:zlib`。

镜像内置 `lodash`、`date-fns`、`decimal.js`、`fast-xml-parser`、`papaparse`、`semver`、`smol-toml`、`yaml` 和 `zod`，按包名导入即可。模块离线加载，脚本无法访问网络、宿主文件或环境变量，也无法启动子进程。

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<共享随机 token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

只有 `JS_WORKER_ADDR` 非空时才会注册 `run_code`。Worker 默认支持 4 个并发任务，每个任务限时 30 秒，代码上限 128 KiB，V8 堆上限 256 MiB。可用以下命令从源码构建镜像。

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

配置 Worker 后，`AGENT_PTC_MODE=mixed` 默认允许直调和通过 JS 编排工具。设为 `only` 时，模型只通过 `run_code` 调用支持 PTC 的工具。设为 `off` 可保留纯计算的 `run_code` 和现有直调。启用 PTC 之前先运行数据库迁移并升级 JS Worker。

在脚本中使用 `await tools.schedule_list({})` 或 `await tools.core_memory_read_all({})`。可以用 `Promise.all` 并行执行只读查询。用 `export default` 返回整理后的结果，用 `await tools.send_message({ content })` 向用户发送消息。

本地开发时，在 `backend/js-worker` 中依次运行 `npm ci --ignore-scripts`、`npm run build` 和 `cargo test --locked`。Rust 构建需要 CMake 和 libclang。

---

## 更多文档

- [贡献指南](CONTRIBUTING.md)
- [移动端产品定位与设计规范](docs/app/design-and-guidelines.md)
- [管理后台设计规范](docs/admin/frontend-guidelines.md)
- [REST 接口规范](docs/api/openapi.yaml) · [WebSocket 事件协议](docs/api/ws-events.yaml)
- [技术架构设计](docs/backend-architecture.md)
- [E2B 沙箱重构计划](docs/e2b-sandbox-rearchitecture.md)

---

## 友链

- [Linux.do](https://linux.do/)

---

## 贡献者

[![Yuki 贡献者](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## Star 趋势

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Yuki 的 GitHub Star 趋势图" />
  </picture>
</a>

---

## 开源许可

本项目采用 [MIT License](LICENSE) 开源 © 2026 **AspirinMX**。
