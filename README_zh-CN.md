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

**Yuki** 是一个开源、可自托管的个人 AI 助手。与以会话为单位的聊天产品不同，每个助手都是一位长期存在的联系人，而不是一个等你打开的对话框：它保留同一条对话历史，记得你的偏好和正在推进的事情，会按自己的节奏主动找你、分享你关注的话题，也能调用工具、执行代码和创建定时提醒。核心区别在于主动性：它不必等你先开口。

---

## 实机预览

<table>
  <tr>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-00-29-09-698_app.pagefault.yuki.jpg" alt="注册时的兴趣选择" width="200" />
      <br /><sub><b>兴趣设置</b><br />注册时选择关注的话题</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-00-42-54-799_app.pagefault.yuki.jpg" alt="图片理解与提醒" width="200" />
      <br /><sub><b>看图与提醒</b><br />结合上传的颈椎片子给出观察，并建好明早的提醒</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-00-44-28-070_app.pagefault.yuki.jpg" alt="定时任务与日历" width="200" />
      <br /><sub><b>定时任务</b><br />单次提醒与每 15 分钟的补货监控</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-01-02-13-256_app.pagefault.yuki.jpg" alt="助手记忆记账本" width="200" />
      <br /><sub><b>助手记忆</b><br />从截图里整理出的记账条目</sub>
    </td>
    <td align="center" width="19%">
      <img src="assets/Screenshot_2026-12-05-01-25-44-775_app.pagefault.yuki.jpg" alt="主动聊天消息" width="200" />
      <br /><sub><b>主动消息</b><br />半夜自己发来的两条闲聊</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/admin-runs.png" alt="管理后台运行记录" width="320" />
      <br /><sub><b>运行记录</b><br />定时与用户触发运行的步骤数、缓存命中</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/admin-tool-review.png" alt="管理后台工具审核" width="320" />
      <br /><sub><b>工具审核</b><br />Playwright 调用按策略审核通过或拒绝</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/admin-risk-policy.png" alt="管理后台风控策略" width="320" />
      <br /><sub><b>风控策略</b><br />沙箱出网的域名、IP、端口与 BT 限制</sub>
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

一条命令会启动共享服务、拉取 GHCR 上预构建的后端与管理后台镜像，并执行一次性数据库迁移。`yuki-migrate` 初始化管理员与邀请码后退出，其余服务在迁移完成后启动；管理后台监听 `http://localhost:3000`。所有应用容器使用 host 网络（Linux），因此 `.env` 里的 `localhost` 地址无需修改，也能直接访问宿主机上的 CubeSandbox / Xray。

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
  - 可直接填写自定义默认 `api_url`、`build_type`（`release` / `debug`）与架构（默认打包全部四类 ABI：`armeabi-v7a,arm64-v8a,x86,x86_64`）；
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

基础镜像内置 `yuki-sandboxd`（`:49990`）与 CubeSandbox 的 `envd`（`:49983`）。在仓库根目录构建，并把出网网关指向宿主机 Xray / SOCKS 代理：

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

当宿主机 Xray 地址位于私有网段时，`--allow-out-cidr` 必须显式放行，因为 CubeVS 默认拒绝私有 CIDR。记下命令返回的 `template_id` 供下一步使用。

#### 5.3 配置后端并启动出网代理

```env
CUBESANDBOX_API_URL=http://<cubesandbox-api>:3000
CUBESANDBOX_PROXY_URL=http://<cubesandbox-proxy>:8088
CUBESANDBOX_API_KEY=<your-cubesandbox-api-key>
CUBESANDBOX_TEMPLATE_ID=<template-id>
SANDBOX_HOST_XRAY_ADDR=<host-xray-ip>:10808
```

> [!WARNING]
> `xray-egress` 使用 Xray-core 转发沙箱出网流量。部分云服务商的可接受使用政策禁止代理、中转或规避审查类流量，所在地法律也可能对此有限制。启用前请确认你的服务商条款与合规要求。

```bash
docker compose --profile app --profile sandbox up -d
```

`sandbox` profile 会在核心栈之上额外启动 `xray-egress`。重启 `api` 与 `worker`，随后在管理后台「风控策略」中按需配置沙箱出网拦截规则。

---

## 更多文档

- [贡献指南](CONTRIBUTING.md)
- [移动端产品定位与设计规范](docs/app/design-and-guidelines.md)
- [管理后台设计规范](docs/admin/frontend-guidelines.md)
- [REST 接口规范](docs/api/openapi.yaml) · [WebSocket 事件协议](docs/api/ws-events.yaml)
- [技术架构设计](docs/backend-architecture.md) · [Phase 2 扩展设计（混合记忆与 CubeSandbox）](docs/phase2/design.md)
- [部署避坑记录](docs/deployment-pitfalls.md)

---

## 友链

- [Linux.do](https://linux.do/)

---

## 开源许可

本项目采用 [MIT License](LICENSE) 开源 © 2026 **AspirinMX**。
