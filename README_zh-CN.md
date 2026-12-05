<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>你的下一个 AI 助手，何必是 AI 助手。</strong></p>
  <p>午睡醒来点亮屏幕，除了公众号推送，总该有个朋友找你聊聊。</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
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
> 部署注意事项与已知问题见[部署避坑记录](docs/deployment-pitfalls.md)。

Yuki 有两种部署方式：核心版不需要任何沙箱基础设施，云端工作区按需开启。

| 模式 | 能力 | 额外要求 |
| :--- | :--- | :--- |
| **核心版** | 无限聊天、长期记忆、主动分享、定时提醒、联网搜索、个人 MCP | 无 |
| **核心版 + 云端工作区** | 在此基础上增加隔离 VM 内执行脚本、处理文档/表格与导出成品文件 | 支持 KVM 或 PVM 的 CubeSandbox 主机、8 GB 以上内存、`/data/cubelet` 需挂载 XFS 且至少 50 GB |

### 第一步：准备配置

```bash
cp .env.example .env
```

公网自部署前，请务必修改 `.env` 中的以下关键配置：
- `JWT_SECRET`、`ENCRYPTION_KEY`（至少 64 位十六进制随机串）
- `BOOTSTRAP_ADMIN_EMAIL`、`BOOTSTRAP_ADMIN_PASSWORD`、`BOOTSTRAP_INVITE_CODE`
- `RUSTFS_PUBLIC_ENDPOINT`（设为外部可访问的对象存储地址，用于图片与文件预签名下载）
- `CORS_ALLOWED_ORIGINS`（填入你的管理后台与 Web 域名）

大模型（OpenAI 兼容接口）与联网搜索（Tavily）密钥可留空，服务启动后直接在管理后台「模型与服务商」页面可视化配置与在线测通。

### 第二步：启动基础设施与后端

```bash
docker compose --profile app up -d
```

一条命令会启动共享服务、拉取 GHCR 上预构建的后端与管理后台镜像，并执行一次性数据库迁移。`yuki-migrate` 初始化管理员与邀请码后退出，其余服务在迁移完成后启动；管理后台监听 `http://localhost:3000`。所有应用容器使用 host 网络（Linux），因此 `.env` 里的 `localhost` 地址无需修改，也能直接访问宿主机上的 CubeSandbox / 上游 SOCKS5 代理。

如需从源码构建镜像：

```bash
for service in migrate api worker indexer audit-sink; do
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
go -C backend run ./cmd/worker     # 助手对话循环、定时提醒与主动聊天
go -C backend run ./cmd/indexer    # 可选：长期记忆与归档向量检索索引器
go -C backend run ./cmd/audit-sink # 可选：ClickHouse 审计数据湖落盘与风控同步
```

### 第三步：管理后台

管理后台已随 Compose 启动在 `http://localhost:3000`。使用 `.env` 中的初始管理员账号登录，配置模型服务并生成邀请码，并将后端 API 反代为 HTTPS 域名（如 `https://yuki-api.example.com`，记得开启 WebSocket 升级转发）。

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

纯核心版部署可以完全跳过本节。没有 CubeSandbox 时，聊天、长期记忆、主动分享、定时提醒、联网搜索与个人 MCP 均正常可用；只是助手不能在隔离环境中执行代码、驱动浏览器或导出生成的文件。

#### 5.1 部署 CubeSandbox

CubeSandbox 用硬件隔离的 microVM 运行每个沙箱，需要宿主机有 `/dev/kvm`，或在普通 x86_64 云服务器上安装 **PVM** 宿主内核（PVM 不支持 ARM64）。使用 PVM 时请参考腾讯云官方部署文档：

- 简体中文：<https://cubesandbox.com/zh/guide/pvm-deploy.html>
- English: <https://cubesandbox.com/guide/pvm-deploy.html>

通用要求：root 权限、8 GB 以上内存、`/data/cubelet` 挂载 XFS 且至少 50 GB 可用空间（计划保留多个模板时建议 200 GB 以上）。

#### 5.2 构建并注册 Yuki 模板

基础镜像内置 `yuki-sandboxd`（`:49990`）、CubeSandbox 的 `envd`（`:49983`）、`hev-socks5-tunnel` 与 Obscura 无头浏览器。在仓库根目录构建，并给出默认上游 SOCKS5 代理：

```bash
docker build -f sandbox/images/base/Dockerfile \
  --build-arg SANDBOX_EGRESS_SOCKS5_ADDR=<socks5-ip> \
  --build-arg SANDBOX_EGRESS_SOCKS5_PORT=1080 \
  -t <registry>/yuki-sandbox-base:v1 .
docker push <registry>/yuki-sandbox-base:v1

cubemastercli tpl create-from-image \
  --image <registry>/yuki-sandbox-base:v1 \
  --writable-layer-size 2G \
  --expose-port 49983 \
  --expose-port 49990 \
  --probe 49983 \
  --probe-path /health \
  --allow-out-cidr <socks5-ip>/32
```

构建参数只是默认值：后端创建每个沙箱时会注入 `SANDBOX_EGRESS_SOCKS5_*`，更换代理地址无需重建模板。当 SOCKS5 地址位于私有网段时，`--allow-out-cidr` 必须显式放行，因为 CubeVS 默认拒绝私有 CIDR。记下命令返回的 `template_id` 供下一步使用。

#### 5.3 配置后端与沙箱出网

```env
CUBESANDBOX_API_URL=http://<cubesandbox-api>:3000
CUBESANDBOX_PROXY_URL=http://<cubesandbox-proxy>:8088
CUBESANDBOX_API_KEY=<your-cubesandbox-api-key>
CUBESANDBOX_TEMPLATE_ID=<template-id>

# hev-socks5-tunnel 使用的上游 SOCKS5，地址必须是 IPv4 字面量。
SANDBOX_EGRESS_SOCKS5_ADDR=<socks5-ip>
SANDBOX_EGRESS_SOCKS5_PORT=1080
SANDBOX_EGRESS_SOCKS5_USERNAME=
SANDBOX_EGRESS_SOCKS5_PASSWORD=
SANDBOX_EGRESS_SOCKS5_UDP_MODE=udp
SANDBOX_EGRESS_DNS_MODE=mapdns

# 可选：外部 Xray gRPC API，用于出网流量审计与动态黑名单同步。
# 使用普通 SOCKS5 代理时留空。
XRAY_API_ADDR=<xray-api-ip>:10085
```

`hev-socks5-tunnel` 默认使用 SOCKS5 原生 UDP；如果上游不支持 UDP ASSOCIATE，把 `SANDBOX_EGRESS_SOCKS5_UDP_MODE` 改为 `tcp`。`mapdns` 会把原始域名交给上游代理，保证域名分流与封锁继续生效；需要沙箱内拿到真实 IP 时可用 `SANDBOX_EGRESS_DNS_MODE=system`。

如需保留出网审计与动态黑名单，把 `XRAY_API_ADDR` 指向同时提供 SOCKS5 上游的 Xray，开启其 gRPC API 与 SOCKS 入站的 UDP 支持，并把入站标记为 `sandbox-socks-in`（或 `sandbox-http-in`）、提供 `block` 出站。上游代理不要拦截 `198.18.0.0/15`：它是沙箱 TUN 地址与 Mapped DNS 的 Fake IP 段。项目不再内置 `xray-egress` 容器，代理及其规则由部署方管理。原先 `sandbox-egress.json` 中的 geosite/geoip/恶意域名/RustFS 静态路由基线也已移除；如需保留，请在上游代理中配置等价规则。沙箱内仍会静态拦截私网/元数据/保留地址与 SMTP/BT 端口。

> [!WARNING]
> 沙箱流量会经你配置的 SOCKS5 代理转发。部分云服务商的可接受使用政策禁止代理、中转或规避审查类流量，所在地法律也可能对此有限制。启用前请确认你的服务商条款与合规要求。

```bash
docker compose --profile app up -d
```

重启 `api` 与 `worker`，随后在管理后台「风控策略」中按需配置沙箱出网拦截规则。

#### 5.4 可选的轻量 JavaScript 沙箱

可选的 `yuki-js-worker` 在隔离的 Deno/V8 子进程中运行 JavaScript ES 模块。用 `export default` 返回 JSON 结果，用 `console.log` 记录日志。支持标准 `import`、`await`、`crypto.subtle`、`TextEncoder`、`TextDecoder`，以及 `node:crypto`、`node:buffer`、`node:util`、`node:url` 和 `node:zlib`。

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

在脚本中使用 `await tools.schedule_list({})` 或 `await tools.working_memory_read_all({})`。可以用 `Promise.all` 并行执行只读查询。用 `export default` 返回整理后的结果，用 `await tools.send_message({ content })` 向用户发送消息。

本地开发时，在 `backend/js-worker` 中依次运行 `npm ci --ignore-scripts`、`npm run build` 和 `cargo test --locked`。Rust 构建需要 CMake 和 libclang。

---

## 更多文档

- [贡献指南](CONTRIBUTING.md)
- [移动端产品定位与设计规范](docs/app/design-and-guidelines.md)
- [管理后台设计规范](docs/admin/frontend-guidelines.md)
- [REST 接口规范](docs/api/openapi.yaml) · [WebSocket 事件协议](docs/api/ws-events.yaml)
- [技术架构设计](docs/backend-architecture.md)
- [部署避坑记录](docs/deployment-pitfalls.md)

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
