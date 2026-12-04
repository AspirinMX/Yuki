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

### 3.1 网关地址不可达

**现象**：沙箱内 `curl https://example.com` 超时；`169.254.1.1:10808`、`169.254.68.5:10808`、`192.168.0.1:10808` 均连接失败。

**原因**：

- `169.254.1.1` 在当前 CubeSandbox 版本中不是有效宿主地址。
- `169.254.68.5` 是沙箱网关，但宿主机没有该地址，宿主服务收不到包。
- `192.168.0.1` 是 cube-dev 的宿主 IP；CubeVS 只把发往网关的流量转给宿主，普通私有地址仍按策略处理。

**处理**：模板使用宿主机节点 IP，并放行该 CIDR：

```bash
cubemastercli tpl create-from-image \
  --image <registry>/yuki-sandbox-base:v1 \
  --writable-layer-size 8G \
  --expose-port 49983 \
  --expose-port 49990 \
  --probe 49983 \
  --probe-path /health \
  --allow-out-cidr <node-public-ip>/32 \
  --env SANDBOX_HOST_XRAY_IP=<node-public-ip>
```

`--env` 覆盖镜像 ENV，无需为此重建镜像。沙箱内确认：

```bash
cat /var/log/tun-setup.log
# [yuki-sandbox] TUN egress kill-switch active -> <node-public-ip>:10808
```

### 3.2 ufw 拦截沙箱到宿主

**现象**：模板与策略已配置，沙箱连接宿主 `:10808` 超时。

**原因**：ufw 默认 deny incoming，sandbox bridge 的流量被丢弃。

**处理**：

```bash
ufw allow in on cube-dev to any port 10808 proto tcp
ufw allow from 192.168.0.0/18 to any port 10808 proto tcp
ufw allow from 169.254.68.0/24 to any port 10808 proto tcp
```

不要使用 `ufw allow 10808/tcp` 对公网开放 SOCKS 端口。

### 3.3 CubeVS 默认拒绝私有 CIDR

`10.0.0.0/8`、`169.254.0.0/16`、`172.16.0.0/12`、`192.168.0.0/16` 默认拒绝。`--allow-out-cidr` 添加的 CIDR 必须与实际访问地址完全一致；使用 `/32` 时不要写成网段。

## 4. 现有栈

### 4.1 ClickHouse 一直 unhealthy

**现象**：`yuki-clickhouse` 为 `Up (unhealthy)`，容器内 `wget http://127.0.0.1:8123/ping` 正常。

**原因**：compose healthcheck 使用 `localhost`，容器内解析到 `::1`；ClickHouse 只监听 IPv4（宿主禁用了 IPv6）。

**处理**：healthcheck 改为 `http://127.0.0.1:8123/ping`。

### 4.2 `docker compose pull` 对本地构建服务失败

`yuki-elasticsearch` 在 compose 中有 `build:`，没有远端镜像，`pull` 报 `pull access denied`。直接执行 `docker compose up -d` 由 Compose 本地构建。

### 4.3 `infra/xray/Dockerfile` 构建失败

**现象**：

```
open /etc/xray/config.json: permission denied
```

**原因**：`ghcr.io/xtls/xray-core` 以非 root 运行，构建阶段的 `xray -test` 无法读取 COPY 进镜像的配置。

**处理**：先构建 geodata 阶段，再用官方镜像挂载配置和数据集运行：

```bash
cd infra/xray
docker build --target geodata -t yuki-xray-geodata .
mkdir -p /opt/yuki-xray-assets
cid=$(docker create yuki-xray-geodata)
docker cp $cid:/assets/. /opt/yuki-xray-assets/
docker rm $cid

docker run -d --name yuki-xray-egress --restart unless-stopped --network host --user 0:0 \
  -e XRAY_LOCATION_ASSET=/usr/local/share/xray \
  -v /opt/yuki-xray-assets:/usr/local/share/xray:ro \
  -v /opt/yuki/infra/xray/sandbox-egress.json:/etc/xray/config.json:ro \
  --entrypoint /usr/local/bin/xray ghcr.io/xtls/xray-core:latest run -c /etc/xray/config.json
```
