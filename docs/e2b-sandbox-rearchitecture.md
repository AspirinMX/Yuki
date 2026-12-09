# E2B 桌面沙箱重构计划

> 状态：核心实现完成；E2B Cloud、restic 备份、noVNC Gateway 与 App 入口已联调。Xray BYOP 与宿主 runsc 需在生产环境完成运行时验收。
> 日期：2026-12-10
> 影响：破坏性变更。删除 CubeSandbox 与旧 sandbox 实现，不保留兼容层。当前无已部署沙箱实例，不做数据迁移。

## 1. 决策摘要

1. 沙箱统一改用 E2B Cloud，默认 2 vCPU / 4GB 内存 / 10GB 总磁盘；使用 Hobby 限额，单次连续运行上限 15 分钟，超时自动 pause。
2. 删除 CubeSandbox 全部代码、配置、镜像、网络脚本和部署说明；不保留兼容分支。
3. 桌面镜像使用 Ubuntu 24.04 + XFCE + Google Chrome stable deb，预装常用软件；不追求 Chromium 开源构建。
4. 不挂载 RustFS FUSE。用户文件、Chrome profile 和 cookie 全部先写沙箱本地盘。
5. 显式 pause 和 destroy 都执行备份；备份上传到 RustFS 时加密。15 分钟超时触发的自动 pause 只保留 E2B 快照，不执行 restic。运行中的沙箱磁盘不做应用层加密。
6. 加密使用 per-user DEK；DEK 由 master key 包裹后存 PostgreSQL；master key 放进程环境或受控 secret。
7. VNC 使用 TigerVNC (`Xvnc`) + Go 单二进制 `yuki-desktopd` (`:6080`) + Yuki Gateway；移动端原生 RFB 客户端通过 WSS (`/ws/rfb` 与 `/ws/control`) 观看和操作，不依赖 WebView/noVNC，且不直接暴露 E2B 端口。
8. Xray 保留，但不再做 CubeSandbox TPROXY；改为 E2B BYOP SOCKS5 出网代理，继续提供动态封禁和出网审计。
9. JS Worker 保留现有 Rust + deno_core 实现，运行位置改为宿主机 gVisor（runsc），不进入 E2B。
10. 仓库中不再保留旧 sandbox 域和 guest agent；沙箱相关只保留一个 E2B 镜像构建脚本目录。

## 2. 目标与非目标

### 2.1 目标

- 每个助手拥有可创建、暂停、恢复、销毁的远程 XFCE 桌面。
- 用户可在普通浏览器中实时看到桌面，并用鼠标、键盘控制。
- Chrome 的 cookie、登录态、localStorage 在 pause/resume 后保留；destroy 后可从加密备份恢复。
- 出网流量可审计、可动态封禁，并保留稳定出口。
- JS 代码执行与桌面沙箱隔离，不共享宿主内核边界。
- 删除 CubeSandbox 后，部署面收敛为 E2B Cloud + Yuki Gateway + Xray + 宿主 runsc。

### 2.2 非目标

- 不兼容 CubeSandbox API、模板、快照或网络模型。
- 不实现运行中磁盘加密（LUKS/fscrypt）；只保证上传 RustFS 的备份加密。
- 不使用 RustFS FUSE 挂载用户目录。
- 不自托管 E2B；使用 E2B Cloud。
- 不把 VNC 流量送进 Xray；VNC 只走 Yuki Gateway。
- 不保证 session cookie 在冷恢复后 100% 保留；以真实站点验收为准。

## 3. 总体架构

    Yuki App 原生 RFB 客户端（非 WebView）
      │ WSS (/ws/rfb + /ws/control)
      ▼
    desktop.example.com / Yuki Gateway
      │ 注入 e2b-traffic-access-token
      ▼
    E2B sandbox :6080 yuki-desktopd (Go)
      ▼
    TigerVNC Xvnc :0 (127.0.0.1:5900) -> XFCE -> Chrome

    Yuki API -- E2B REST API（create / pause / resume / kill）
    Yuki API -- E2B commands/files/pty（shell、文件、备份）
    Yuki API -- Xray gRPC（StatsService / RoutingService）

    E2B sandbox 出站 TCP
      -> E2B host allowOut/denyOut
      -> Xray SOCKS5（BYOP）
      -> Internet

    E2B sandbox 备份
      -> restic over HTTPS
      -> RustFS（加密对象）

    JS Worker（run_code）
      -> 宿主 Docker + runsc
      -> 无外网，仅 gRPC

### 3.1 边界

- E2B：桌面 microVM、生命周期、私有公网入口、出网过滤。
- Yuki Gateway：用户鉴权、VNC ticket、noVNC 静态页、E2B token 注入、WSS 代理。
- Yuki API：桌面生命周期编排、备份触发、usage 计费、Xray 策略同步。
- Xray：E2B 出站 SOCKS5、动态封禁、流量统计。
- RustFS：加密备份对象存储；不直接挂载到沙箱。
- JS Worker：宿主 runsc 内的 Deno/V8 执行服务，与 E2B 桌面无关。

## 4. 桌面镜像

### 4.1 基础

- Ubuntu 24.04 minimal。
- XFCE，不使用完整 xfce4-goodies，控制体积。
- Google Chrome stable deb；不使用 Ubuntu 的 snap Chromium。
- 常用软件：
  - Thunar、xfce4-terminal、Mousepad、Evince、Ristretto、File Roller、Galculator、xfce4-screenshooter；
  - LibreOffice Writer/Calc/Impress；
  - git、curl、wget、python3、python3-websocket、xclip、xdotool、scrot；
  - Noto CJK/emoji 字体、zh_CN.UTF-8（中文输入经 `/ws/control` 剪切板+粘贴直注，无需沙箱内 fcitx5）；
  - `tigervnc-standalone-server` (`Xvnc`) 与 Go 静态二进制 `/opt/yuki/yuki-desktopd`。
- 不安装 Docker、GIMP、VLC 等非必需大件；镜像目标不超过 5GB。

### 4.2 仓库只保留镜像脚本

    sandbox/e2b/
      Dockerfile          # 镜像定义（TigerVNC Xvnc + yuki-desktopd）
      start-desktop.sh    # Xvnc / XFCE / yuki-desktopd (:6080) 启动
      init-desktop.sh     # 原子写入每沙箱 VNC 密码、健康检查并启动 Chrome
      build.sh            # 静态编译 backend/cmd/desktopd 并构建 E2B 模板 yuki-desktop-v2

不再保留：

- backend/internal/core/sandbox/
- backend/internal/sandboxd/
- backend/internal/adapter/cubesandbox/
- backend/cmd/sandboxd/
- sandbox/images/、sandbox/network/
- 旧 sandbox 测试、配置、OpenAPI 端点、部署文档

### 4.3 启动流程

模板构建时（E2B 快照）：

1. `Xvnc :0 -geometry 1440x900 -depth 24 -localhost -rfbport 5900 -SecurityTypes VncAuth -AcceptSetDesktopSize=1`
2. `startxfce4`
3. `/opt/yuki/yuki-desktopd` 监听 `:6080`，提供 `/ws/rfb`、`/ws/control` 与 `/healthz`。

沙箱创建/恢复后（Yuki 调 E2B commands.run）：

1. 通过 `vncpasswd -f` 原子覆盖 `$HOME/.vnc/passwd`（`Xvnc` 在每次新连接握手时读取密码文件，无需重启 Xvnc）。
2. 校验 `127.0.0.1:5900` 与 `http://127.0.0.1:6080/healthz`。
3. 启动 Chrome（headed，非 --headless，绑定 `127.0.0.1:9222` CDP）。
4. 标记桌面 ready；Yuki 通过 HTTPS JSON 返回 `rfb_ws_url`、`control_ws_url`、`vnc_password` 与剩余运行时间。

不使用常驻 guest agent；生命周期、VNC 初始化、备份都由 E2B commands 触发。

### 4.4 Chrome

- Profile 固定 `/home/user/.config/google-chrome-yuki`；不能使用 Chrome 默认 profile，否则 CDP 拒绝启动。
- 启动参数固定 --password-store=basic，保证 profile 跨沙箱可恢复。
- --remote-debugging-port=9222 --remote-debugging-address=127.0.0.1。
- --no-first-run --no-default-browser-check --disable-dev-shm-usage。
- 不启用 headless；用户必须通过 VNC 看到真实窗口。
- Agent 的 browser 工具接同一个 9222；用户和 Agent 共享桌面。
- 页面访问 9222 必须被限制（iptables owner 规则或后续 CDP pipe）；验收包含此检查。

## 5. 生命周期

### 5.1 状态

    cold
      -> creating
      -> initializing
      -> running
      -> pausing
      -> paused
      -> resuming
      -> running
      -> destroying
      -> destroyed

任一步失败进入 failed，由 reconciler 重试或清理。

### 5.2 Create

1. PG advisory lock（user_id + assistant_id），防并发。
2. E2B CreateSandbox：
   - cpuCount=2
   - memoryMB=4096
   - templateID=yuki-desktop-v1
   - timeout=900（`DESKTOP_MAX_RUNTIME=15m`）
   - lifecycle.onTimeout=pause
   - network.allowPublicTraffic=false
   - network.exposeLocalhostPorts=false
   - network.egressProxy 指向 Xray SOCKS5
   - 磁盘由模板构建决定，不在 create 参数里设置
3. 调 init-desktop.sh：VNC 密码、启动 x11vnc、Chrome。
4. 如果存在上一次 pause/destroy 的备份：从 RustFS 恢复 /home/user。
5. 打开 desktop usage segment。
6. 生成 VNC ticket，返回 viewer URL。

### 5.3 Pause

1. 关闭 viewer，撤销 ticket。
2. 调 E2B command：优雅关闭 Chrome，等待退出。
3. restic backup 备份 /home/user，上传 RustFS；等待成功。
4. 如备份失败：保持 running，告警并重试；不 pause。
5. E2B pause。
6. 关闭 usage segment。

首次 pause 是全量备份，之后 restic 增量；前端显示“正在保存桌面”。10GB 总盘下首次备份可能较慢，属于预期。

### 5.4 Resume

1. E2B resume。
2. 重新设置 `timeout=900`，继续保持 `lifecycle.onTimeout=pause`；每次 resume 重新计算 15 分钟。
3. 调 init-desktop.sh；如 x11vnc/Chrome 已随内存快照恢复，则只做健康检查。
4. 新 VNC ticket。
5. 打开 usage segment。
6. 前端重连 noVNC。

### 5.5 Destroy

1. 关闭 viewer，撤销 ticket。
2. 关闭 Chrome。
3. 最终 restic backup + 校验（restic check 或抽样 restore）。
4. 校验失败：中止销毁，保持沙箱。
5. E2B kill。
6. 关闭 usage segment，保留备份和 DEK。

“删除助手”与“销毁沙箱”不同：删除助手会删除备份并 crypto-shred DEK。

### 5.6 自动超时

- 产品单次运行上限 15m，由 create/resume 设置 `timeout=900`，超时由 E2B 直接 pause。
- Hobby 自身最长连续运行 1h；15m 上限低于该限制，因此不再需要 Pro 的 24h 能力。
- `onTimeout=pause` 是硬上限，不是空闲检测；用户操作不会延长这 15 分钟。
- 自动 pause 不关闭 Chrome、不执行 restic；数据保留在 E2B 的内存和磁盘快照里。显式 pause/destroy 才走备份。
- E2B paused retention 设为产品可接受的长周期；到期删除前必须告警。
- 崩溃/节点丢失时，RPO 为最近一次显式备份，不是最近一次超时 pause。

## 6. 数据与备份

### 6.1 10GB 总盘

    10GB total
      ├─ OS + XFCE + Chrome + 常用软件   目标 <= 5GB（当前实测约 2.1GB）
      └─ /home/user                     剩余约 8GB

- 不设独立 10GB 用户数据盘。
- 用户数据配额按剩余空间动态计算；写满时拒绝写入并提示清理。
- 镜像超过 6GB 视为不可接受，需裁剪软件，不扩盘。

### 6.2 本地数据

- /home/user/.config/google-chrome-yuki：profile、Cookies、Login Data、Local Storage、IndexedDB、Local State。
- /home/user/Documents、Downloads、workspace。
- 运行中不加密；依靠 E2B microVM 边界和平台磁盘保护。

### 6.3 备份

- 每个用户一个 restic repo：s3:https://<rustfs>/yuki-backups/<user_id>
- restic 密码由 per-user DEK 派生。
- 备份范围：/home/user。
- 排除：Cache、Code Cache、GPUCache、ShaderCache、Crashpad。
- 备份点：显式 pause、destroy；15 分钟超时自动 pause 不备份，不做周期备份。
- 保留：最近 7 个 pause + 最近 2 个 destroy（可调）。
- 备份通过 Xray/TCP 到 RustFS；Xray 规则必须放行 RustFS endpoint。

### 6.4 加密与密钥

    user_data_keys(
      user_id,
      key_version,
      wrapped_dek,
      nonce,
      created_at,
      rotated_at
    )

- 每个用户随机 32 字节 DEK。
- master key 放 YUKI_MASTER_KEY 环境变量/受控 secret，不进数据库、不进镜像。
- wrapped_dek = AEAD(master_key, DEK)；数据库只存密文和 nonce。
- restic 密码由 DEK 派生；备份清单记录 key_version。
- 删除用户：删除备份 + 删除 wrapped DEK，crypto-shred。
- 轮换：新增 key_version；旧备份保留旧版本直到删除。
- master key 丢失等于备份不可恢复；必须有 secret 备份与轮换流程。

### 6.5 Cookie 与 session

- 备份整个 Chrome profile，不是只备份 Cookies。
- --password-store=basic 固定加密方式，避免 keyring 密钥丢失导致 cookie 解不开。
- pause/resume：E2B 内存快照保留，cookie 不丢。
- destroy/恢复：从 restic 恢复 profile；持久 cookie 可恢复，部分 session cookie 可能要求重新登录。
- 验收用真实站点登录 -> pause/resume -> destroy/restore 验证。

## 7. VNC 转发

### 7.1 链路

    Yuki App 原生 RFB 客户端
      │ WSS (/ws/rfb + /ws/control)
      ▼
    Yuki Gateway（ticket 鉴权，仅放行 /ws/rfb、/ws/control、/healthz）
      │ WSS + e2b-traffic-access-token
      ▼
    E2B sandbox :6080 yuki-desktopd
      ▼
    TigerVNC Xvnc 127.0.0.1:5900

### 7.2 规则

- E2B allowPublicTraffic=false；Gateway 注入 e2b-traffic-access-token，token 不出现在前端。
- Xvnc 只绑 127.0.0.1；5900 永不对外。
- 不暴露 noVNC 静态 HTML/JS；Gateway 仅代理 `/ws/rfb`、`/ws/control`、`/healthz`。
- VNC 密码通过鉴权后的 HTTPS JSON 响应体下发，永不拼入 URL query string。
- ticket 绑定 user/assistant/sandbox，短 TTL；pause 撤销，resume 重发。
- 公网只开 443；Yuki 在 NAT 后时用 Cloudflare Tunnel/frp 暴露 443。
- VNC 不经过 Xray。
- 用户浏览器无需插件；桌面和手机浏览器都应可用。

### 7.3 Agent 与用户共享

- 用户看 noVNC；Agent 走 Chrome CDP。
- 用户打开 viewer 即接管；Agent browser 工具返回 desktop_user_controlling。
- 用户释放或 60s 无输入后交还 Agent。
- 提供观看/接管模式；观看模式不抢控制权。

## 8. Xray 出网

### 8.1 角色

Xray 只做 E2B 出站 SOCKS5 代理，不再做 CubeSandbox TPROXY。

    E2B sandbox
      -> E2B host（allowOut/denyOut）
      -> SOCKS5 + TLS
      -> Xray sandbox-socks-in
      -> Internet

### 8.2 配置变更

- 删除 cube-router、TPROXY、ip rule/table、iptables、IP_TRANSPARENT。
- Xray 增加公网 TLS socks 入站，tag 保持 sandbox-socks-in。
- E2B network.egressProxy 指向 Xray，username/password 按用户配置。
- `cmd/pipeline` 内的 audit 部分继续使用 XRAY_API_ADDR：
  - StatsService 采集 xray_egress；
  - RoutingService 同步 SandboxEgress 动态封禁。
- gRPC API 只绑 127.0.0.1:10085。

### 8.3 审计归因

Xray 的 SOCKS/HTTP 入站不支持通过 gRPC 动态加账号。审计到用户需要：

- 按用户预置 Xray SOCKS 账号，E2B egressProxy 使用该用户账号；
- 或加一个薄 SOCKS5 前置：按 sandbox/user token 鉴权，记录 user_id/sandbox_id/目标/字节，再转发 Xray。

当前计划采用按用户预置账号；审计粒度到用户。若需要按沙箱归因，再加前置代理，不在首期实现。

当前代码从 `E2B_EGRESS_PROXY_USER/PASS` 读取一组账号，适合单用户/内测；多用户生产部署必须为每个用户生成 Xray 账号，或部署带用户鉴权的薄 SOCKS 前置，否则审计只能到服务级。

### 8.4 限制

- E2B BYOP 只代理 TCP；DNS、QUIC/HTTP3、WebRTC UDP 不走 Xray。
- Chrome 固定加 --disable-quic、--force-webrtc-ip-handling-policy=disable_non_proxied_udp。
- RustFS 备份是 HTTPS/TCP，会经过 Xray；Xray 放行 RustFS。
- Xray 是出网单点；至少两实例 + LB + 健康检查。
- Xray 公网入口必须 TLS，不能裸 SOCKS5。

## 9. JS Worker 运行在宿主 gVisor

### 9.1 保留现有实现

- backend/js-worker（Rust + deno_core）
- backend/internal/adapter/jsworker
- backend/proto/jsworker.proto
- compose js profile
- run_code 工具与配置

### 9.2 运行方式

    yuki-js-worker:
      runtime: runsc
      network_mode: bridge
      environment:
        JS_WORKER_ADDR: 0.0.0.0:8090
      ports:
        - "127.0.0.1:8090:8090"
      read_only: true
      tmpfs:
        - /tmp:size=64m,noexec,nosuid
      cap_drop: [ALL]
      security_opt:
        - no-new-privileges:true
      pids_limit: 64
      mem_limit: 2g
      cpus: 2

- 宿主安装 runsc，Docker runtime 注册为 runsc；固定版本。
- API 仍用 JS_WORKER_ADDR=127.0.0.1:8090。
- 不开 --net-raw；JS Worker 无外网，不需要 raw socket。
- 云主机用 systrap；裸金属可选 KVM。

### 9.3 必测项

- current_exe() / /proc/self/exe 是否可用；不可用则改固定路径。
- 子进程 fork/exec、超时 kill、进程回收。
- V8 JIT、crypto.subtle、node:zlib、WASM。
- 4 并发、队列满、30s 超时、256MB heap。
- 只读 rootfs + tmpfs 下 V8/Deno 是否需其他写路径。
- gRPC 端口发布与 token 鉴权。
- 对比 runc 的 p95 延迟和内存。

## 10. 删除与重构范围

### 10.1 删除

- CubeSandbox adapter、client、tests。
- core/sandbox、sandboxd、sandbox HTTP API、sandbox Temporal 维护活动。
- sandbox 工具和旧浏览器 manager。
- CubeSandbox 镜像、网络脚本、文档、环境变量、Compose 服务。
- assistant_sandboxes 旧表及迁移。

### 10.2 新增

- internal/adapter/e2b：薄 REST client（create/pause/resume/kill/commands/files/pty）。
- internal/core/desktop：生命周期、备份、VNC ticket、usage。
- internal/delivery/desktopgateway：noVNC HTTP/WSS 代理、ticket/E2B token 注入。
- 表：desktop_sandboxes、desktop_sessions、user_data_keys、backup_manifests、desktop_usage_segments。
- OpenAPI/WS 契约、App viewer、Admin 状态页。

### 10.3 兼容性

- 不保留 CubeSandbox 兼容。
- 不做旧 sandbox 数据迁移。
- credit 账本保留，新增 desktop 计费产品。
- 旧 CUBESANDBOX_* 配置全部删除。

## 11. 配置

    E2B_API_KEY=
    E2B_API_URL=https://api.e2b.app
    E2B_TEMPLATE_ID=yuki-desktop-v1
    E2B_DOMAIN=e2b.app

    DESKTOP_DOMAIN=desktop.example.com
    DESKTOP_VNC_PORT=6080
    DESKTOP_MAX_RUNTIME=15m   # create/resume 的单次运行上限；到点 onTimeout=pause

    XRAY_API_ADDR=127.0.0.1:10085
    XRAY_EGRESS_ADDR=xray.example.com:1080
    E2B_EGRESS_PROXY_TLS=true
    E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com

    YUKI_MASTER_KEY=       # 32-byte base64；不进数据库
    RUSTFS_ENDPOINT=
    RUSTFS_BACKUP_BUCKET=

    JS_WORKER_ADDR=127.0.0.1:8090
    JS_WORKER_TOKEN=

## 12. 验收

### 12.1 桌面

- create 2C4G/10GB，Xvfb/XFCE/Chrome 启动。
- 用户浏览器通过 VNC 看到画面，鼠标/键盘/滚动/剪贴板可用。
- 中文输入、LibreOffice、Chrome 下载、文件管理器可用。
- pause/resume 后桌面恢复；destroy 后从 RustFS 恢复。
- create/resume 后 15 分钟到点自动 pause；resume 后重新计时。
- 超时 pause 不执行 Chrome 优雅关闭或 restic，但 resume 后页面与文件仍在。
- 10GB 写满时拒绝写入，不损坏现有数据。

### 12.2 Cookie

- 登录站点 -> pause -> resume，登录态保留。
- destroy -> create -> 从备份恢复，持久 cookie 恢复。
- 只恢复 Cookies 文件、不恢复 Local State 的场景应被测试并确认失败，防止误实现。

### 12.3 备份与密钥

- 显式 pause 备份成功后才 pause。
- destroy 备份校验通过后才 kill。
- 15 分钟超时 pause 不执行备份，但 E2B paused 快照可 resume。
- RustFS 对象无法在无 DEK 情况下解密。
- DB 只有 wrapped DEK，无明文。
- 删除用户后备份和密钥不可恢复。

### 12.4 VNC 安全

- 无 ticket 访问 viewer 被拒绝。
- 无 E2B traffic token 访问 6080 返回 403。
- `network.exposeLocalhostPorts=false`；带 token 访问 5900/9222 仍返回 502。
- 页面不能访问 9222（CDP）。
- pause 后旧 ticket 失效。

### 12.5 Xray

- E2B 出站 TCP 经 Xray；直连公网被阻断。
- Chrome QUIC/WebRTC 不绕过审计。
- Xray 动态封禁对 E2B 生效。
- xray_egress 审计事件可按用户归属。
- Xray 挂掉时新连接失败，不静默直连。

### 12.6 JS Worker

- 宿主 runsc 启动；docker info 包含 runsc。
- run_code 现有测试全过；4 并发/超时/内存限制正常。
- 无外网；只监听 loopback 发布端口。
- gVisor 下 V8/child spawn 无崩溃。

### 12.7 删除

- grep -R -i cubesandbox 无运行时代码引用。
- 无 CubeSandbox 进程、端口、systemd unit、镜像、网络规则。
- 旧 sandbox 包删除后仓库可编译、测试通过。

## 13. 已知风险与限制

1. 10GB 总盘容量：当前镜像约 2.1GB，实测剩余约 8GB；后续增加软件会压缩用户空间。写满时必须阻断写入。
2. pause 备份延迟：首次全量备份可能几分钟；后续增量。用户恢复时可能等待。
3. 崩溃 RPO：只有显式 pause/destroy 备份；15 分钟超时 pause 不执行 restic，E2B 侧丢失时回到最近一次显式备份。
4. Xray 审计粒度：首期按用户，不按沙箱；SOCKS 动态账号不受支持。
5. BYOP UDP 缺口：DNS/QUIC/WebRTC 不走 Xray；必须禁用浏览器 QUIC/WebRTC UDP。
6. E2B 供应商风险：Hobby 并发 10、创建速率 1/s、区域、暂停保留期、价格变化；需监控。
7. Chrome stable 更新：镜像固定版本，需定期重建；不能依赖容器内自动更新。
8. 无 guest agent：VNC 初始化、备份、Chrome 控制全部依赖 E2B commands；命令失败要有重试和状态机。
9. CDP 本地暴露：9222 只绑 loopback，但页面仍可能访问；需要 owner 规则或 pipe。
10. VNC 密码强度：RFB 密码最多 8 字符；依赖 Gateway 鉴权、ticket、TLS、限流。

## 14. 实施顺序

1. 构建 sandbox/e2b 镜像；在 E2B Cloud 验证 XFCE/Chrome/noVNC。（已完成）
2. 实现 adapter/e2b + core/desktop 生命周期与备份。（已完成）
3. 实现 desktopgateway（ticket、E2B token、WSS）。（已完成）
4. 接入 Xray BYOP SOCKS5，保留 audit 消费（`cmd/pipeline`），删除 TPROXY。（配置已完成，生产 Xray 运行时待验收）
5. 接入 App 桌面 viewer；完成 cookie/pause/destroy 验收。（已完成）
6. 宿主安装 runsc；JS Worker 切 runtime: runsc 并跑兼容测试。（Compose/安装脚本已完成，宿主运行时待验收）
7. 删除 CubeSandbox/旧 sandbox 代码、配置、文档。（已完成）
8. 更新 README、.env.example、架构文档、OpenAPI/WS 契约。（已完成）

## 15. 验收命令（草案）

    # E2B 模板
    ./sandbox/e2b/build.sh

    # 宿主 runsc
    docker info --format '{{json .Runtimes}}'
    docker run --rm --runtime=runsc debian:bookworm-slim dmesg | head

    # JS Worker
    docker compose --profile js up -d yuki-js-worker
    go test ./backend/internal/adapter/jsworker/...

    # 代码清理
    grep -R -i cubesandbox backend frontend docs docker-compose.yaml .env.example
    go test ./backend/...
