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
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** 是一款以**「微信好友式无限单流聊天」**为核心体验的开源个人 AI 伙伴应用。每一位助手都是你通讯录里的真实联系人：没有「新建话题」，只有一条持续延伸的聊天记录；它会记住你的近况与习惯、主动找你闲聊、顺手分享你感兴趣的新鲜事，并在需要时真正动手帮你把事情做完。

---

## 实机预览

<table>
  <tr>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-05-10-25-123_app.pagefault.yuki.jpg" alt="多气泡聊天与记忆串联提醒" width="210" />
      <br /><sub><b>真人多气泡 + 记忆串联</b><br />查天气顺带提醒明早去医院带伞</sub>
    </td>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-05-32-25-423_app.pagefault.yuki.jpg" alt="实时联网检索与记忆自我纠错" width="210" />
      <br /><sub><b>实时联网 + 记忆自更新</b><br />带来源芯片，主动修正过时记忆</sub>
    </td>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-04-44-27-138_app.pagefault.yuki.jpg" alt="注册兴趣卡片引导" width="210" />
      <br /><sub><b>兴趣卡片零配置引导</b><br />选好话题，好友顺手分享新鲜事</sub>
    </td>
    <td align="center" width="25%">
      <img src="assets/Screenshot_2026-12-04-05-08-28-491_app.pagefault.yuki.jpg" alt="苹果风日历定时提醒" width="210" />
      <br /><sub><b>口语建日程 + 可视化日历</b><br />聊天随口一句自动带上下文建提醒</sub>
    </td>
  </tr>
</table>

---

## 项目亮点

### 1. 无限单流聊天，像联系真朋友一样自然
- **彻底告别「新建话题」**：每位助手只有一条永不中断的对话流，隔几天或几个月随时接着聊，不用重复交代前情。
- **真人聊天节奏与质感**：助手会像真人一样拆成多条短气泡自然回复，支持实时状态岛、引用回复、会话置顶、未读角标、Markdown / 代码块一键复制、图片灯箱、文件下载分享以及离线秒开缓存。
- **上下文静默整理**：超长对话在后台自动归纳压缩，前台永远保持干净轻盈。

### 2. 有事没事会主动找你聊、顺手分享新鲜事
- **像活着的微信好友**：随机由你的某位助手偶尔主动找你打招呼、关心之前聊过的事情，不再只有冷冰冰的问答框。
- **注册即选的兴趣分享**：注册后通过兴趣卡片勾选关注领域（AI 科技、编程开源、数码、财经、热榜、影视等），好友刷到有意思的新鲜事会顺手发到聊天里；底层接入自建 **NewsNow** 热榜缓存，多人共用也零额外新闻检索账单。

### 3. 越聊越懂你，还会主动纠错的长期记忆
- 自动沉淀你的称呼、偏好、正在推进的事情、过往聊天细节与上传的文件；当事实发生变化或此前记错时，会像截图里那样**主动修正旧记忆**。
- 全部记忆透明可控，随时在助手资料页查看或清理。

### 4. 口语一句自动定日程，配合苹果风日历视图
- 在聊天里随口一句「明天早上七点半提醒我去医院」，助手会自动带上问诊背景与准备清单建好提醒，到点直接在原聊天里叫你。
- 内置可视化日历与单次 / 每天 / 每周 / 每月 / 每隔 N 分钟提醒管理，零复杂 Cron 语法。

### 5. 不只陪聊，更能真正动手做事
- **隔离云端工作区（CubeSandbox）**：发图片、PDF、表格或代码文件即可直接理解处理；需要写脚本、跑数据分析或生成文件时，助手在独立沙箱中完成并直接把成品发回聊天框。
- **自由接入个人 MCP 与实时联网**：支持为不同助手按需绑定个人 MCP 服务（笔记、日历、代码库、私有接口等），联网查询自动附带可点击的来源芯片。

### 6. 消费级原生手感，也极易为自己或小圈子自建
- **移动端客户端（`frontend/app`）**：Android 优先打磨（兼顾 iOS / Web，包名 `app.pagefault.yuki`），悬浮液态玻璃岛屿、果冻物理动效与线性马达触感反馈，零开发者术语污染。
- **Web 管理后台（`frontend/admin`）**：邀请码准入、成员管理、助手模板、多模型与搜索服务商配置、风控审核与安全审计一站搞定。
- **官网着陆页（`frontend/landing`）**：独立单屏极光长虹玻璃着陆页，支持直接部署至 Cloudflare Pages / Vercel。

---

## 仓库结构

| 模块 | 路径 | 说明 |
| :--- | :--- | :--- |
| **Yuki 客户端** | [`frontend/app`](frontend/app) | Expo / React Native 移动端 App（无限聊天、兴趣引导、定时日历、MCP、附件） |
| **管理后台** | [`frontend/admin`](frontend/admin) | Next.js + Arco Design 运营与安全管理控制台 |
| **官网着陆页** | [`frontend/landing`](frontend/landing) | Vite + WebGL 极光长虹玻璃单屏着陆页 |
| **后端服务** | [`backend`](backend) | Go 服务端（实时聊天、多级记忆、定时与主动聊天、MCP、审核与沙箱调度） |
| **沙箱与基础镜像** | [`sandbox`](sandbox) · [`infra`](infra) | CubeSandbox 基础工作区镜像、Xray 出网代理与数据库/CDC 初始化配置 |

---

## 自部署建议

### 第一步：准备配置并拉起基础设施

```bash
cp .env.example .env
```

公网自部署前，请务必修改 `.env` 中的以下关键配置：
- `JWT_SECRET`、`ENCRYPTION_KEY`（至少 64 位十六进制随机串）
- `BOOTSTRAP_ADMIN_EMAIL`、`BOOTSTRAP_ADMIN_PASSWORD`、`BOOTSTRAP_INVITE_CODE`
- `RUSTFS_PUBLIC_ENDPOINT`（设为外部可访问的对象存储地址，用于图片与文件预签名下载）
- `CORS_ALLOWED_ORIGINS`（填入你的管理后台与 Web 域名）

大模型（OpenAI 兼容接口）与联网搜索（Tavily）密钥可留空，服务启动后直接在管理后台「模型与服务商」页面可视化配置与在线测通。

随后一键构建并启动基础设施容器（推荐 Docker Compose，亦可替换为 `podman compose`）：

```bash
docker compose up -d --build
```

> 若暂不需要云端沙箱出网代理，可在启动时省略 `xray-egress`；`newsnow` 容器会随 Compose 自动拉起，为好友趣味分享提供共享热榜缓存。

### 第二步：初始化数据库并启动后端与管理后台

```bash
# 1. 数据库迁移并初始化管理员与首个邀请码
go -C backend run ./cmd/migrate

# 2. 启动核心后端服务（建议配合 systemd / supervisor / 容器常驻）
go -C backend run ./cmd/api        # HTTP API & WebSocket（默认 :8080）
go -C backend run ./cmd/worker     # 助手对话循环、定时提醒与主动聊天
go -C backend run ./cmd/indexer    # 可选：长期记忆与归档向量检索索引器
go -C backend run ./cmd/audit-sink # 可选：ClickHouse 审计数据湖落盘与风控同步

# 3. 启动管理后台（默认 :3000）
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

使用 `.env` 中的初始管理员账号登录管理后台，配置模型服务并生成邀请码，并将后端 API 反代为 HTTPS 域名（如 `https://yuki-api.example.com`，记得开启 WebSocket 升级转发）。

### 第三步：配置 CubeSandbox 云端工作区（可选）

若希望助手能够真正执行代码、处理文档/表格并回传成品文件，建议部署 **CubeSandbox**（支持 KVM 及无嵌套虚拟化的 PagetableVM 云主机）：

1. 基于 [`sandbox/images/base/Dockerfile`](sandbox/images/base/Dockerfile) 构建基础沙箱模板镜像（默认模板 ID：`yuki-sandbox-base-v1`，内含 `yuki-sandboxd` 守护进程）。
2. 在 `.env` 中填好 CubeSandbox 连接与出网代理配置：
   ```env
   CUBESANDBOX_API_URL=http://<cubesandbox-api>:3000
   CUBESANDBOX_PROXY_URL=http://<cubesandbox-proxy>:8088
   CUBESANDBOX_API_KEY=<your-cubesandbox-api-key>
   CUBESANDBOX_TEMPLATE_ID=yuki-sandbox-base-v1
   SANDBOX_HOST_XRAY_ADDR=<host-xray-ip>:10808
   ```
3. 启动 `docker compose up -d --build xray-egress`，并在管理后台「风控策略」中按需配置沙箱出网拦截规则。

> 暂不配置 CubeSandbox 也可以完整使用聊天、长期记忆、主动分享、定时提醒、联网搜索与个人 MCP。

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

---

## 更多文档

- [贡献指南](CONTRIBUTING.md)
- [移动端产品定位与设计规范](docs/app/design-and-guidelines.md)
- [管理后台设计规范](docs/admin/frontend-guidelines.md)
- [REST 接口规范](docs/api/openapi.yaml) · [WebSocket 事件协议](docs/api/ws-events.yaml)
- [技术架构设计](docs/backend-architecture.md) · [Phase 2 扩展设计（混合记忆与 CubeSandbox）](docs/phase2/design.md)

---

## 开源许可

本项目采用 [MIT License](LICENSE) 开源 © 2026 **AspirinMX**。
