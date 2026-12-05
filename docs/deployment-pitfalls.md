# 云主机部署避坑记录

> 测试环境：Ubuntu 26.04、Hetzner CPX42、CubeSandbox v0.8.0（PVM）、1Panel OpenResty。命令中的 IP、密码、模板 ID 按实际值替换。

## 1. PVM 内核与网络

### 1.1 切换内核后无默认路由

**现象**：VNC 可登录，`eth0` 有公网 IPv4，`ip route` 没有 `default`，外网不可达。

**原因**：`host_grub_config.sh` 追加了 `ipv6.disable=1`；Hetzner 的 netplan 带有一条 IPv6 默认路由 `via fe80::1`。networkd 因此不再安装 DHCP 下发的 IPv4 网关（`172.31.1.1`）。

**处理**：

```yaml
# /etc/netplan/50-cloud-init.yaml
network:
  version: 2
  ethernets:
    eth0:
      dhcp4: true
      routes:
        - to: 172.31.1.1/32
          scope: link
        - to: default
          via: 172.31.1.1
```

```bash
netplan apply
# 临时恢复
ip route add default via 172.31.1.1 dev eth0
```

SSH 使用 IPv4 不代表故障与 IPv6 配置无关：上面的 IPv6 默认路由会压制 DHCP 的 IPv4 默认路由。

### 1.2 `/dev/kvm` 不存在

**现象**：PVM 内核已启动，`/dev/kvm` 不存在，`lsmod | grep kvm` 为空。

**原因**：`kvm_pvm` 未加载。

**处理**：

```bash
modprobe kvm
modprobe kvm_pvm
ls -l /dev/kvm
echo kvm_pvm > /etc/modules-load.d/kvm-pvm.conf
```

### 1.3 systemd-resolved 未启用

**现象**：Docker 构建或拉镜像报 `lookup registry-1.docker.io on 127.0.0.53:53: server misbehaving`；`resolvectl status` 显示 eth0 无 DNS Server，`systemd-resolved` 为 inactive。

**处理**：

```bash
systemctl enable --now systemd-resolved
resolvectl dns eth0 185.12.64.1 185.12.64.2
resolvectl domain eth0 "~."
```

### 1.4 `cube-sandbox-dns.service` 失败

**现象**：`Failed to set DNS configuration: Unit dbus-org.freedesktop.resolve1.service not found.`

**原因**：该单元调用 `resolvectl`，systemd-resolved 未运行。

**处理**：按 1.3 启动 resolved，然后：

```bash
systemctl restart cube-sandbox-dns
```

## 2. CubeSandbox 安装与端口

### 2.1 默认端口冲突

| 组件 | 默认端口 | 冲突对象 |
| :--- | :--- | :--- |
| CubeSandbox Redis | 6379 | Yuki Redis |
| MinIO 控制台 | 9001 | RustFS console |
| CubeProxy | 80 / 443 | 1Panel OpenResty |
| CubeAPI | 3000 | Yuki Admin |
| Cube Lifecycle Manager | 8083 | Debezium |

**处理**：优先挪 Yuki 的端口，其余写入 `.one-click.env` 后重启对应单元。

```bash
# Yuki .env
REDIS_PORT=16379
REDIS_ADDR=localhost:16379
RUSTFS_CONSOLE_PORT=19001
DEBEZIUM_PORT=18084
```

```bash
# /usr/local/services/cubetoolbox/.one-click.env
CUBE_API_BIND=127.0.0.1:13000
CUBE_PROXY_HTTP_PORT=8088
CUBE_PROXY_HTTPS_PORT=8443
CUBE_PROXY_GRPC_PORT=9090
CUBE_PROXY_ADMIN_PORT=8082
```

### 2.2 部分端口变量不生效

**现象**：设置 `CUBE_SANDBOX_REDIS_PORT=16379` 后，support compose 仍绑定 `127.0.0.1:6379`；`CUBE_SANDBOX_MINIO_CONSOLE_PORT` 同样无效。

**原因**：`support/docker-compose.yaml` 中 Redis 与 MinIO 控制台端口为硬编码；CubeProxy 的 HTTP/HTTPS 端口不在默认 `.one-click.env` 中，单元重启后回到 80/443。

**处理**：这些端口按 2.1 挪走冲突方；需要改 CubeSandbox 时直接修改 support compose 或 `.one-click.env`，再重启单元。

### 2.3 CubeMaster / TemplateCenter 的 Redis 地址错误

**现象**：创建沙箱返回 `setProxyToRedis fail: redis连接失败`。

**原因**：`CubeMaster/conf.yaml` 与 `CubeTemplateCenter/conf.yaml` 写的是 `127.0.0.1:16379`，CubeSandbox Redis 实际监听 6379。

**处理**：

```bash
sed -i 's/127.0.0.1:16379/127.0.0.1:6379/' \
  /usr/local/services/cubetoolbox/CubeMaster/conf.yaml \
  /usr/local/services/cubetoolbox/CubeTemplateCenter/conf.yaml
systemctl restart cube-sandbox-cubemaster cube-sandbox-cube-templatecenter
```

### 2.4 `MetricUpdate timeout` / `no more resource`

**现象**：创建沙箱返回 `CubeMaster returned error code 130597: no more resource`，节点 CPU / 内存充足。

**原因**：CubeMaster 记录 `5.222.78.103 MetricUpdate timeout,lastupdate:...`，节点指标停止上报，调度器判定无可用资源。触发点是 CubeOps / Redis 连接异常或安装过程被中断。

**处理**：先修 2.3 的 Redis 地址，再重启 CubeMaster；指标未恢复时同时重启 CubeOps 与 Cubelet。

```bash
systemctl restart cube-sandbox-cubemaster cube-sandbox-cubeops cube-sandbox-cubelet
```

### 2.5 CubeProxy 端口被遗留进程占用

**现象**：重启 `cube-sandbox-cube-proxy` 报 `port 8443 is already in use`，对应 unit 已停止。

**原因**：上一次启动的 nginx master 进程残留。

**处理**：

```bash
ss -ltnp | grep 8443
kill <pid>
systemctl restart cube-sandbox-cube-proxy
```

### 2.6 WebUI 的 `/health` 挂起，安装脚本卡住

**现象**：`systemctl enable --now cube-sandbox-control.target` 长时间不返回；`cube-sandbox-webui` 停在 `activating start-post`。`curl http://127.0.0.1:12088/health` 超时，`curl http://127.0.0.1:12088/` 返回 200。

**处理**：WebUI 非必需，停止并禁用：

```bash
systemctl stop cube-sandbox-webui
systemctl disable cube-sandbox-webui
```

### 2.7 安装脚本长时间无输出

`online-install.sh` 最后等待 control target 激活。任一单元反复重启时 target 不会 active；外层命令经过 `tail` 等管道时输出被缓冲，标准输出为空。直接查单元状态和日志：

```bash
systemctl list-units 'cube*' --no-legend
journalctl -u cube-sandbox-<unit> -n 50 --no-pager
```

## 3. 沙箱出网与模板

### 3.1 上游 SOCKS5 不可达

**现象**：沙箱内 `curl https://example.com` 超时；`/var/log/hev-socks5-tunnel.log` 显示连接上游失败或反复重连。

**原因**：

- `SANDBOX_EGRESS_SOCKS5_ADDR` 填错，或代理只监听了 `127.0.0.1`。
- 代理端口不是 `SANDBOX_EGRESS_SOCKS5_PORT` 配置的端口。
- 代理位于私有网段，但模板没有 `--allow-out-cidr` 放行。
- 代理不支持 UDP，但 `SANDBOX_EGRESS_SOCKS5_UDP_MODE=udp`。

**处理**：模板与后端都使用 IPv4 字面量和真实监听端口。手工创建模板时可覆盖镜像默认值：

```bash
cubemastercli tpl create-from-image \
  --image <registry>/yuki-sandbox-base:v1 \
  --writable-layer-size 8G \
  --expose-port 49983 \
  --expose-port 49990 \
  --probe 49983 \
  --probe-path /health \
  --allow-out-cidr <socks5-ip>/32 \
  --env SANDBOX_EGRESS_SOCKS5_ADDR=<socks5-ip> \
  --env SANDBOX_EGRESS_SOCKS5_PORT=1080
```

`--env` 覆盖镜像 ENV，无需重建镜像；后端创建沙箱时也会注入同样的变量。沙箱内确认：

```bash
cat /var/log/tun-setup.log
# [yuki-tun-setup] egress kill-switch active -> <socks5-ip>:1080 (udp=udp)
cat /var/log/hev-socks5-tunnel.log
```

上游不支持 UDP 时，把 `SANDBOX_EGRESS_SOCKS5_UDP_MODE` 改为 `tcp`。

### 3.2 ufw 拦截沙箱到 SOCKS5

**现象**：模板与策略已配置，沙箱连接上游 `:<port>` 超时。

**原因**：ufw 默认 deny incoming，sandbox bridge 的流量被丢弃。

**处理**（把 `1080` 换成实际端口；使用 UDP 模式时同时放行 UDP）：

```bash
ufw allow in on cube-dev to any port 1080 proto tcp
ufw allow from 192.168.0.0/18 to any port 1080 proto tcp
ufw allow from 169.254.68.0/24 to any port 1080 proto tcp
ufw allow in on cube-dev to any port 1080 proto udp
```

不要使用 `ufw allow 1080/tcp` 对公网开放 SOCKS 端口。

### 3.3 CubeVS 默认拒绝私有 CIDR

`10.0.0.0/8`、`169.254.0.0/16`、`172.16.0.0/12`、`192.168.0.0/16` 默认拒绝。`--allow-out-cidr` 添加的 CIDR 必须与实际访问地址完全一致；使用 `/32` 时不要写成网段。

另外，不要在上游 Xray/代理上拦截 `198.18.0.0/15`：它承载沙箱 `tun0` 地址与 Mapped DNS 的 Fake IP 段。

### 3.4 Obscura 浏览器被 SSRF 防护拦截

**现象**：`sandbox_browser` 返回 `SSRF blocked`，或页面无法打开，日志中出现 `198.18.x.x` / `198.19.x.x`。

**原因**：Obscura 的 SSRF 防护会拦截 RFC 2544 段 `198.18.0.0/15`，而沙箱 mapdns 使用 `198.19.0.0/16`。直接让 Obscura 走 tun0 会被它自己拒绝。

**处理**：`sandboxd` 会通过 `OBSCURA_PROXY=socks5h://<host>:<port>` 让浏览器直接连接上游 SOCKS5，并由代理远程解析域名，避开 fake IP；shell 仍走 tun0/mapdns。确认上游 SOCKS5 支持域名地址（SOCKS5h），不要把 `--allow-private-network` 或 `--allow-file-access` 加进 Obscura 启动参数。

如需升级内置浏览器，同时修改 `sandbox/images/base/Dockerfile` 中的 `OBSCURA_VERSION` 与 `OBSCURA_SHA256`，两者必须对应同一 release。

## 4. 现有栈

### 4.1 ClickHouse 一直 unhealthy

**现象**：`yuki-clickhouse` 为 `Up (unhealthy)`，容器内 `wget http://127.0.0.1:8123/ping` 正常。

**原因**：compose healthcheck 使用 `localhost`，容器内解析到 `::1`；ClickHouse 只监听 IPv4（宿主禁用了 IPv6）。

**处理**：healthcheck 改为 `http://127.0.0.1:8123/ping`。

### 4.2 Elasticsearch IK 初始化失败

**现象**：`yuki-elasticsearch-plugins` 退出非 0，或 Elasticsearch 启动时报 `analysis-ik` 缺失/无法加载。

**原因**：

- 初始化容器无法访问 `release.infinilabs.com` 下载插件。
- 当前 `ELASTICSEARCH_IMAGE` 对应的 8.19.x 补丁还没有匹配的 IK 插件包；初始化脚本会从镜像自身推导 `ES_VERSION`，因此两者不会错配，但插件发布可能晚于 ES 补丁。
- 共享插件/配置卷权限异常。

**处理**：先查看初始化日志：

```bash
docker logs yuki-elasticsearch-plugins
```

日志会打印实际使用的 ES 版本与插件 URL；确认该 patch 的 IK 包已发布。如卷内容损坏，可删除两个初始化卷后重试（不会影响 `elasticsearch-data`）：

```bash
docker compose rm -f elasticsearch-plugins
docker volume rm yuki_elasticsearch-plugins yuki_elasticsearch-ik-config
docker compose up -d elasticsearch
```

如无法访问 Elastic Registry，可在 `.env` 中把 `ELASTICSEARCH_IMAGE` 改成镜像加速地址或私有镜像。若该 8.19.x 补丁尚无匹配的 IK 包，请改用已发布 IK 包的补丁。首次把既有 8.17.x 数据卷切到 8.19.26 时，Elasticsearch 会升级集群元数据；升级前备份 `elasticsearch-data` 卷，升级后的数据卷不能直接回退到旧版本。

### 4.3 外部 Xray 动态黑名单不生效

**现象**：管理后台已发布新的沙箱出网策略，但沙箱仍能访问被拦截的域名/IP，`audit-sink` 也没有 `xray_egress` 审计记录。

**原因**：

- `XRAY_API_ADDR` 为空或指向了错误的 Xray API。
- 上游 Xray 没有开启 gRPC API（`StatsService` / `RoutingService`）。
- 动态规则只作用于 `sandbox-socks-in` / `sandbox-http-in` 入站，但实际 SOCKS 入站的 tag 不同。
- 路由规则的目标出站 tag 不存在；默认要求上游有名为 `block` 的出站。

**处理**：在 `.env` 配置 `XRAY_API_ADDR=<xray-api-ip>:10085`，在上游 Xray 开启 gRPC API 与 SOCKS 入站的 UDP 支持，并把提供沙箱 SOCKS5 的入站标记为 `sandbox-socks-in`（或 `sandbox-http-in`），同时提供 `block` 出站。重启 `api`、`worker` 与 `audit-sink` 后检查日志：

```bash
docker logs yuki-audit-sink 2>&1 | grep -i xray
```

使用普通 SOCKS5 代理时留空 `XRAY_API_ADDR`，此时动态黑名单和 `xray_egress` 审计按设计关闭。
