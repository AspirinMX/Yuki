# 沙箱与服务器部署说明

> **已废弃**：CubeSandbox 将被 E2B 取代。新的架构与迁移计划见 [e2b-sandbox-rearchitecture.md](e2b-sandbox-rearchitecture.md)。本文仅作 CubeSandbox 拆除前的历史部署参考。

本文记录从一台全新的 Ubuntu 云主机开始，部署 Yuki、CubeSandbox、Yuki 沙箱模板、Nginx 反向代理和防火墙的完整流程，以及实际踩过的问题。

> [!NOTE]
> 因为 CubeSandbox 配置过程较繁琐，建议使用一个好点的模型辅助，以免遗漏

## 1. 目标拓扑

```text
Internet
  │
  ├─ 22/tcp   SSH
  └─ 443/tcp   Nginx（Cloudflare 回源）
        ├─ <api-domain>      -> 127.0.0.1:8080   yuki-api
        ├─ <admin-domain>    -> 127.0.0.1:3001   yuki-admin
        └─ <storage-domain>  -> 127.0.0.1:19000  RustFS

Docker / host 网络
  ├─ PostgreSQL / Redis / Temporal / Kafka / Elasticsearch / ClickHouse
  ├─ CubeSandbox:
  │    ├─ CubeAPI       127.0.0.1:13000
  │    ├─ CubeProxy     127.0.0.1:8088
  │    ├─ MinIO         127.0.0.1:9000
  │    └─ CubeMaster / Cubelet / 其他内部组件
  └─ 沙箱模板
       ├─ 2 vCPU / 2 GB 内存 / 2 GB 可写层
       ├─ 49983 envd
       └─ 49990 yuki-sandboxd
```

原则：

- 公网只开放 `22/tcp` 和 `443/tcp`
- 源站 Nginx 只监听 443；对外 HTTPS 由 Cloudflare 终结
- 数据库、消息队列、CubeSandbox 管理面、RustFS 控制台全部只监听本机或内网
- 不把 Docker socket 暴露给任何应用容器

## 2. 主机准备

本次使用 Ubuntu 26.04、8 vCPU、16 GB 内存。最低建议：

- x86_64
- 8 GB 以上内存
- 50 GB 以上系统盘
- `/data/cubelet` 使用 XFS
- 支持 KVM，或安装 CubeSandbox PVM 宿主内核

安装基础工具：

```bash
apt-get update
apt-get install -y \
  curl wget jq ca-certificates xfsprogs ufw \
  net-tools dnsutils iproute2 initramfs-tools
systemctl enable --now systemd-resolved
```

### 2.1 创建 XFS 数据盘

没有独立数据盘时，可以在系统盘上创建 XFS 镜像文件：

```bash
mkdir -p /data /data/cubelet
truncate -s 100G /data/cubelet.img
mkfs.xfs -f /data/cubelet.img
mount -o loop /data/cubelet.img /data/cubelet

echo '/data/cubelet.img /data/cubelet xfs loop,defaults,noatime 0 0' >>/etc/fstab
findmnt -no TARGET,FSTYPE,SIZE /data/cubelet
```

CubeSandbox 的一键安装预检会明确检查 `/data/cubelet` 所在文件系统是否为 `xfs`。

### 2.2 网络：重启前必须先固定 IPv4 路由

> [!NOTE]
> CubeSandbox 在安装时要禁用 ipv6，这可能会导致一些服务器重启后路由配置错误！遇到这种情况请前往云服务器 VNC 控制台恢复！
> 这是 CubeSandbox 的一个坑，一些系统可能会这样（比如 Ubuntu26-CPX42-Helsinki-1），一些系统也可能不会（比如 Hetzner Debian13-CPX42-Helsinki-1）。

这是最容易导致 SSH 失联的一步。PVM 的内核参数会禁用 IPv6，而 Hetzner 的 DHCP/netplan 配置里带有 IPv6 默认路由；IPv6 被禁用后，networkd 可能不再安装 DHCP 下发的 IPv4 默认路由。

**在重启前**，把 IPv4 网关和默认路由写进 netplan，并增加一个开机兜底服务。

Hetzner 示例网关是 `172.31.1.1`，实际值以 `ip route` 为准：

```bash
cp -a /etc/netplan/50-cloud-init.yaml "/etc/netplan/50-cloud-init.yaml.bak.$(date +%s)"
```

```yaml
# /etc/netplan/50-cloud-init.yaml
network:
  version: 2
  ethernets:
    eth0:
      match:
        macaddress: "你的网卡 MAC"
      dhcp4: true
      dhcp4-overrides:
        use-routes: false
      set-name: "eth0"
      routes:
        - to: 172.31.1.1/32
          scope: link
        - to: default
          via: 172.31.1.1
```

禁用 cloud-init 重新生成网络配置：

```bash
mkdir -p /etc/cloud/cloud.cfg.d
printf 'network: {config: disabled}\n' >/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg
```

开机兜底：

```ini
# /etc/systemd/system/yuki-netguard.service
[Unit]
Description=Yuki IPv4 default route guard
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/bin/sh -c 'ip link show eth0 >/dev/null 2>&1 && ip route replace default via 172.31.1.1 dev eth0 || true'
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload
systemctl enable yuki-netguard.service
netplan generate
netplan apply
ip route
```

确认 `default via 172.31.1.1 dev eth0` 存在，并且 `curl -4 https://ifconfig.me` 或 DNS 解析正常后，才继续重启。

## 3. 安装 PVM 宿主内核

没有 `/dev/kvm` 时，使用 CubeSandbox 提供的 PVM 宿主内核。内核包在 CubeSandbox Releases 的 `kernel-release-*` 标签下。

以本次使用的版本为例：

```bash
KREL=kernel-release-261012-1
KDEB=linux-image-6.6.117-opencloudos9.cubesandbox.pvm.host-gbc75224fca7e_6.6.117-gbc75224fca7e-1_amd64.deb

curl -fL -o "/tmp/${KDEB}" \
  "https://github.com/TencentCloud/CubeSandbox/releases/download/${KREL}/${KDEB}"
dpkg -i "/tmp/${KDEB}"
```

设置 PVM 内核为默认启动项：

```bash
KVER="$(ls /boot/vmlinuz-*opencloudos9.cubesandbox.pvm.host* | sed 's|.*/vmlinuz-||' | tail -1)"
sed -i "s|^GRUB_DEFAULT=.*|GRUB_DEFAULT=\"Advanced options for Ubuntu>Ubuntu, with Linux ${KVER}\"|" /etc/default/grub
```

执行 CubeSandbox 提供的内核参数脚本：

```bash
# 从 CubeSandbox 仓库获取，执行前先检查内容
bash host_grub_config.sh
```

脚本会写入这些关键参数，其中 `ipv6.disable=1` 正是必须提前处理 IPv4 路由的原因：

```text
ipv6.disable=1 systemd.unified_cgroup_hierarchy=1 net.ifnames=0 biosdevname=0
transparent_hugepage=never kvm.nx_huge_pages=never ...
```

重启：

```bash
reboot
```

重启后验证：

```bash
uname -r
# 期望包含 opencloudos9.cubesandbox.pvm.host

modprobe kvm
modprobe kvm_pvm
echo kvm_pvm >/etc/modules-load.d/kvm-pvm.conf

ls -l /dev/kvm
lsmod | grep kvm
```

如果 `/dev/kvm` 仍不存在，检查是否真的进入了 PVM 内核，以及 `kvm_pvm` 是否加载。

## 4. 防火墙

只开放 SSH 和 443

```bash
ufw --force reset
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp comment 'ssh'
ufw allow 443/tcp comment 'yuki http'
ufw --force enable
ufw status verbose
```

不要开放：

- `443`：源站不监听，公网 HTTPS 由 Cloudflare 处理
- `3000`：CubeAPI / 管理后台
- `5432`、`6379`、`7233`、`9200`、`19092`、`8083`、`8123`、`9000`
- CubeProxy 的 `8088`、`8443`、`9090`
- RustFS 控制台 `9001`

Docker 发布端口可能会绕过普通 UFW 规则。因此除了 UFW，还应把基础设施端口绑定到 `127.0.0.1`，例如：

```yaml
ports:
  - "127.0.0.1:${POSTGRES_PORT:-5432}:5432"
  - "127.0.0.1:${REDIS_PORT:-6379}:6379"
  - "127.0.0.1:${RUSTFS_API_PORT:-9000}:9000"
  - "127.0.0.1:${RUSTFS_CONSOLE_PORT:-9001}:9001"
```

然后从外部验证：

```bash
for p in 22 80 443 3000 5432 6379 8080 9000 13000; do
  timeout 4 bash -c "</dev/tcp/<server-ip>/$p" 2>/dev/null && echo "$p OPEN" || echo "$p closed"
done
```

预期只有 `22` 和 `443` 是 `OPEN`。

## 5. 安装 CubeSandbox

使用 PVM 模式在线安装，并显式指定节点 IP：

```bash
curl -sL https://raw.githubusercontent.com/TencentCloud/CubeSandbox/master/deploy/one-click/online-install.sh -o /tmp/online-install.sh
CUBE_PVM_ENABLE=1 bash /tmp/online-install.sh --node-ip=<server-ip>
```

安装完成后确认：

```bash
grep CUBE_PVM_ENABLE /usr/local/services/cubetoolbox/.one-click.env
# CUBE_PVM_ENABLE=1

systemctl is-active cube-sandbox-control.target
cubemastercli template list
```

### 5.1 WebUI 安装检查失败

本次安装中 `cube-sandbox-webui.service` 启动后 `/health` 挂起，导致一键安装脚本以非 0 退出，但控制面其它服务实际已经启动。WebUI 不是必需组件：

```bash
systemctl stop cube-sandbox-webui.service
systemctl disable cube-sandbox-webui.service
```

再次确认：

```bash
systemctl is-active cube-sandbox-control.target cube-sandbox-cube-api.service cube-sandbox-cube-proxy.service
```

### 5.2 调整端口和 API Key

默认端口与 Yuki 有冲突：

| 组件 | 默认 | 冲突 | 调整后 |
| :--- | :--- | :--- | :--- |
| CubeAPI | `3000` | Admin | `127.0.0.1:13000` |
| CubeProxy HTTP | `80` | Nginx | `8088` |
| CubeProxy HTTPS | `443` | 公网策略 | `8443` |
| CubeProxy gRPC | `9090` | - | `9090` |
| MinIO | `0.0.0.0:9000` | 公网暴露 | `127.0.0.1:9000` |

在 `/usr/local/services/cubetoolbox/.one-click.env` 中设置：

```env
CUBE_API_BIND=127.0.0.1:13000
CUBE_API_KEY=<随机 API Key>
CUBE_API_HEALTH_ADDR=127.0.0.1:13000
CUBE_PROXY_HTTP_PORT=8088
CUBE_PROXY_HTTPS_PORT=8443
CUBE_PROXY_GRPC_PORT=9090
CUBE_PROXY_ADMIN_PORT=8082
CUBE_SANDBOX_MINIO_API_BIND=127.0.0.1
```

重启：

```bash
systemctl restart cube-sandbox-cube-api.service
systemctl restart cube-sandbox-cube-proxy.service
```

`cube-api-postcheck.sh` 默认检查 `127.0.0.1:3000`，改端口后必须同时设置 `CUBE_API_HEALTH_ADDR=127.0.0.1:13000`，否则 service 会反复重启。

### 5.3 旧 CubeProxy 进程占用 8443

CubeProxy 停止后可能残留 nginx master：

```bash
ss -ltnp | grep 8443
ps -eo pid,ppid,cmd | grep nginx
kill <残留 master pid>
systemctl restart cube-sandbox-cube-proxy.service
```

不要用 `pkill -f "cube-proxy-postcheck"` 这类会匹配到当前 SSH 命令自身的写法。

### 5.4 验证 Cube 控制面

```bash
curl -sS http://127.0.0.1:13000/health
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8088/
```

## 6. 构建并注册 Yuki 沙箱模板

CubeMaster 不能直接读取本机 Docker 的未推送镜像。使用本机 registry：

```bash
docker run -d --restart=unless-stopped \
  --name yuki-registry \
  -p 127.0.0.1:5000:5000 \
  registry:2
```

### 6.1 必须启用 BuildKit

sandbox Dockerfile 使用了 `COPY --chmod`。如果系统只有 legacy builder，会报：

```text
the --chmod option requires BuildKit
```

安装 buildx 并使用 BuildKit：

```bash
apt-get install -y docker-buildx
DOCKER_BUILDKIT=1 docker build \
  -f sandbox/images/base/Dockerfile \
  -t 127.0.0.1:5000/yuki-sandbox-base:v13 .
docker push 127.0.0.1:5000/yuki-sandbox-base:v13
```

### 6.2 创建模板

```bash
cubemastercli template create-from-image \
  --image 127.0.0.1:5000/yuki-sandbox-base:v13 \
  --alias yuki-sandbox-base-v13 \
  --writable-layer-size 2G \
  --cpu 2000 \
  --memory 2000 \
  --expose-port 49983 \
  --expose-port 49990 \
  --probe 49983 \
  --probe-path /health \
  --allow-internet-access \
  --qos '{"network":{"bandwidthMbps":100,"packetsPerSecond":5000},"blockIo":{"throughputMiBps":64,"iops":1000}}'
```

`--json` 会返回 `job_id` 和 `template_id`，但任务仍然是异步的。等待完成：

```bash
cubemastercli template watch --job-id <job-id> --interval 3s
```

成功后：

```bash
cubemastercli template list
```

应看到模板 `READY`。Yuki 使用别名即可：

```env
CUBESANDBOX_TEMPLATE_ID=yuki-sandbox-base-v13
```

### 6.3 验证真实沙箱

用 CubeAPI 创建一次测试沙箱，确认 PVM 和模板都正常：

```bash
KEY="$(grep '^CUBE_API_KEY=' /usr/local/services/cubetoolbox/.one-click.env | cut -d= -f2)"
TOKEN="$(openssl rand -hex 16)"

curl -sS -X POST http://127.0.0.1:13000/sandboxes \
  -H "Authorization: Bearer $KEY" \
  -H 'Content-Type: application/json' \
  --data "{\"templateID\":\"yuki-sandbox-base-v13\",\"timeout\":300,\"envVars\":{\"SANDBOX_AUTH_TOKEN\":\"$TOKEN\"}}"

cubemastercli list
```

验证后删除测试沙箱：

```bash
curl -sS -X DELETE http://127.0.0.1:13000/sandboxes/<sandbox-id> \
  -H "Authorization: Bearer $KEY"
```

### 6.4 可选的 Xray 出网

默认使用 CubeSandbox 的 IPv4 出口。选择 Xray 的部署可在 CubeSandbox 节点上自行运行 Xray，让沙箱公网流量沿 `CubeVS → cube-router → Xray TPROXY` 出网。模板和实例的 L7 `network.rules` 保持为空，CubeVS 继续提供 IP 层过滤。[CubeSandbox 路由文档](https://cubesandbox.com/guide/route-aware-egress) · [CubeSandbox 网络策略](https://cubesandbox.com/guide/network-policy.html)

1. 在支持 `cube-router` 的 CubeSandbox 节点上，按官方安装或升级流程设置 `CUBE_SANDBOX_CUBE_ROUTER_ENABLE=1`。用 `ip -4 addr show dev cube-router` 确认接口已创建。接入范围是该节点的 `cube-router` 流量，切换时现有沙箱的出站连接需要重连。
2. 将配置模板用于自行管理的 Xray 实例。先用 `xray run -test -c infra/xray/sandbox-egress.example.json` 检查配置，再按自己的方式启动。默认出口是 `freedom`，从 Xray 所在宿主机访问公网。已有上游代理的部署可替换第一个出站。透明入站绑定 `127.0.0.1:12345`，使用 TPROXY 所需的 `IP_TRANSPARENT` 套接字权限。入站 tag 沿用 `sandbox-socks-in` 以匹配 Yuki 的动态规则，协议为 `tunnel`。[配置模板](../infra/xray/sandbox-egress.example.json)
3. 将从 `cube-router` 进入的 IPv4 TCP 和 UDP 交给透明入站。下面是使用 iptables 的节点示例。确认路由表 `200`、规则优先级 `12000` 和标记位 `0x20000` 空闲，再在宿主机以 root 执行。将规则纳入现有防火墙和策略路由的持久化配置。[Xray TPROXY 文档](https://xtls.github.io/en/document/level-2/tproxy.html)

   ```bash
   ip -4 route add local 0.0.0.0/0 dev lo table 200
   ip -4 rule add pref 12000 iif cube-router fwmark 0x20000/0x20000 lookup 200
   iptables -w -I FORWARD -i cube-router -j DROP
   iptables -w -I INPUT -i cube-router -j DROP
   iptables -w -I INPUT -i cube-router -m mark --mark 0x20000/0x20000 -j ACCEPT
   iptables -w -t mangle -I PREROUTING -i cube-router -p tcp -j TPROXY \
     --on-ip 127.0.0.1 --on-port 12345 --tproxy-mark 0x20000/0x20000
   iptables -w -t mangle -I PREROUTING -i cube-router -p udp -j TPROXY \
     --on-ip 127.0.0.1 --on-port 12345 --tproxy-mark 0x20000/0x20000
   ```

   规则阻断该接口的直接转发。测试沙箱中的 HTTPS、DNS、Obscura 和 RustFS 预签名上传与下载，再停掉测试节点的 Xray，确认沙箱公网连接中断。确认 `envd` 和 `yuki-sandboxd` 仍可经 CubeProxy 访问。

4. 需要流量审计和后台动态拦截时，在同节点的 `audit-sink` 设置 `XRAY_API_ADDR=127.0.0.1:10085`，重新创建服务以加载 `.env`。模板包含 `StatsService`、`RoutingService` 和 `block` 出站。Xray 依规则顺序匹配，未命中时使用第一个出站。让默认流量通过该机制选路，追加的动态规则才能生效。Xray 单独重启后重启 `audit-sink`，重新同步数据库中的当前策略。[Xray 路由规则](https://xtls.github.io/en/config/routing.html)

恢复直连时，通过 CubeSandbox 的升级流程将 `CUBE_SANDBOX_CUBE_ROUTER_ENABLE` 设为 `0`。确认节点恢复直连后，移除上面的 TPROXY、防火墙和策略路由规则。若启用了审计，清空 `XRAY_API_ADDR` 并重新创建 `audit-sink`。

## 7. 部署 Yuki

```bash
git clone https://github.com/AspirinMX/yuki.git /opt/yuki
cd /opt/yuki
cp .env.example .env
chmod 600 .env
```

### 7.1 关键 `.env`

```env
APP_ENV=production
API_ADDR=127.0.0.1:8080
CORS_ALLOWED_ORIGINS=https://<admin-domain>,https://<api-domain>

JWT_SECRET=<openssl rand -hex 32>
JWT_ACCESS_TTL=15m
JWT_REFRESH_TTL=336h
ENCRYPTION_KEY=<openssl rand -hex 32>

POSTGRES_PASSWORD=<strong-password>
DATABASE_URL=postgres://yuki:<strong-password>@127.0.0.1:5432/yuki?sslmode=disable

# 避开 CubeSandbox 的 6379
REDIS_PORT=16379
REDIS_ADDR=127.0.0.1:16379

# 避开 CubeSandbox 的 9000/9001
RUSTFS_API_PORT=19000
RUSTFS_CONSOLE_PORT=19001
RUSTFS_ENDPOINT=http://127.0.0.1:19000
RUSTFS_PUBLIC_ENDPOINT=https://<storage-domain>
RUSTFS_CORS_ALLOWED_ORIGINS=https://<admin-domain>,http://localhost:8081

# 避开 Cube Lifecycle Manager 的 8083
DEBEZIUM_PORT=18084

# CubeSandbox
CUBESANDBOX_API_URL=http://127.0.0.1:13000
CUBESANDBOX_PROXY_URL=http://127.0.0.1:8088
CUBESANDBOX_API_KEY=<Cube API Key>
CUBESANDBOX_TEMPLATE_ID=yuki-sandbox-base-v13
SANDBOX_IDLE_TIMEOUT=15m

# JS worker
JS_WORKER_ADDR=127.0.0.1:8091
JS_WORKER_TOKEN=<random-token>
AGENT_PTC_MODE=mixed

PROACTIVE_ENABLED=true
PROACTIVE_SCAN_INTERVAL=10m
```

`RUSTFS_PUBLIC_ENDPOINT` 必须指向浏览器/沙箱能访问的地址；如果 Cloudflare 在前面，使用 HTTPS 域名，不要再写成宿主机内网地址。

### 7.2 Compose 覆盖

`docker-compose.override.yaml`：

```yaml
services:
  yuki-api:
    environment:
      API_ADDR: 127.0.0.1:8080

  yuki-admin:
    environment:
      NODE_ENV: production
      PORT: "3001"
      HOSTNAME: 127.0.0.1
      BACKEND_API_URL: http://127.0.0.1:8080

  yuki-js-worker:
    environment:
      JS_WORKER_ADDR: 127.0.0.1:8091
```

启动：

```bash
docker compose up -d
docker compose --profile app --profile js up -d
```

`yuki-migrate` 会初始化数据库和管理员后退出。

### 7.3 Nginx 只监听 443

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl;
    server_name <api-domain>;
    client_max_body_size 25m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $http_x_forwarded_proto;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_read_timeout 3600;
        proxy_buffering off;
    }
}

server {
    listen 443 ssl;
    server_name <admin-domain>;
    client_max_body_size 25m;

    location / {
        proxy_pass http://127.0.0.1:3001;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $http_x_forwarded_proto;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_read_timeout 3600;
        proxy_cookie_flags ~ nosecure;
    }
}

server {
    listen 443 ssl;
    server_name <storage-domain>;
    client_max_body_size 0;
    proxy_request_buffering off;

    location / {
        proxy_pass http://127.0.0.1:19000;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $http_x_forwarded_proto;
        proxy_buffering off;
        proxy_read_timeout 3600;
    }
}
```

安装并启用：

```bash
apt-get install -y nginx
install -m 644 yuki-nginx.conf /etc/nginx/sites-available/yuki-public
ln -sf /etc/nginx/sites-available/yuki-public /etc/nginx/sites-enabled/yuki-public
rm -f /etc/nginx/sites-enabled/default
nginx -t
systemctl enable --now nginx
```

Ubuntu 禁用了 IPv6 时，Nginx 默认可能尝试绑定 `[::]:443` 并报 `Address family not supported by protocol`。只写 IPv4 `listen 443;`，不要保留只含默认 IPv6 的 server block。

## 8. 验证

```bash
curl -sS http://127.0.0.1:8080/readyz
# {"status":"ready",...}

curl -sS -H 'Host: <api-domain>' http://127.0.0.1/readyz
curl -sS -H 'Host: <admin-domain>' http://127.0.0.1/ -o /dev/null -w '%{http_code}\n'
curl -sS -H 'Host: <storage-domain>' http://127.0.0.1/ -o /dev/null -w '%{http_code}\n'
```

预期：

- API `/readyz` 返回 `ready`
- Admin 返回 `307` 到 `/login`
- Storage 根路径返回 `403`（S3 正常行为，不代表故障）
- 外部只有 `22`、`443` 开放
- `cubemastercli template list` 显示模板 `READY`
- 测试沙箱 `running` 后清理

## 9. 常见问题

### SSH 重启后失联

先检查是否有公网 IP、是否有默认路由。PVM 内核禁用 IPv6 后，必须依赖 2.2 的 netplan 静态路由和 `yuki-netguard`。

### Docker 构建报 `--chmod requires BuildKit`

安装 `docker-buildx`，并使用 `DOCKER_BUILDKIT=1 docker build`。

### CubeAPI 不断重启

检查 `CUBE_API_HEALTH_ADDR` 是否与 `CUBE_API_BIND` 的端口一致。改到 13000 后仍检查 3000 会导致 postcheck 失败。

### CubeProxy 启动报端口占用

检查残留 nginx master；停止容器不一定杀掉旧 master。

### 模板一直 PENDING

用 `cubemastercli template watch --job-id ...` 查看阶段。常见原因是本机 registry 不可访问、镜像未 push，或 PVM guest kernel 未启用。

### 沙箱创建成功但无法出网

- 确认模板创建时使用了 `--allow-internet-access`
- 检查 Guest 的 `/var/log/egress-setup.log`
- 检查 guest 默认路由和 `/etc/resolv.conf`
- 私网、链路本地、云元数据地址会被 CubeVS/Guest 防火墙拦截
- 使用 Xray 的节点可按[可选的 Xray 出网](#64-可选的-xray-出网)检查 `cube-router`、透明入站和审计配置

### 对象存储 URL 失败

`RUSTFS_PUBLIC_ENDPOINT` 必须是公网可达地址。Cloudflare 回源到 Nginx 443， Nginx 反代到 `127.0.0.1:19000`。根路径 403 是正常 S3 行为，测试应使用实际预签名 URL。

### 模型返回普通文本但前端没消息

Yuki 的用户可见消息必须通过 `send_message` 工具。当前已加兜底：用户消息触发的 run 如果没有成功调用 `send_message`，会把本轮 `output_text` 作为最终回复落库。若模型长期不遵循工具调用，优先换支持工具调用的模型。

## 10. 更新与重建

- 更新 sandbox 镜像后，使用新的 tag/alias 创建新模板
- 旧沙箱和快照保留创建时的网络与镜像；重建前先导出文件
- 修改 `CUBESANDBOX_TEMPLATE_ID` 后重启 `yuki-api` 和 `yuki-worker`
- 修改 `PROACTIVE_SCAN_INTERVAL` 后重启 `yuki-worker`；worker 会替换旧的主动消息 schedule
- 不要把 `.env`、provider API Key、Cube API Key、JWT/ENCRYPTION_KEY 提交到 Git
