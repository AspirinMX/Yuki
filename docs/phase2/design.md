# Yuki Phase 2 架构设计文档：混合检索记忆（ES + Debezium + Kafka）与云端沙箱（KVM/PVM + CubeSandbox + `yuki-sandboxd`）

> **衔接基线**：基于已完成并通过全量 `-race` 验证的 V1 后端（M0–M4），严格遵守 [AGENTS.md](../../AGENTS.md) 四层依赖倒置（`delivery → core ← adapter`，`app` 唯一装配）与 9 条平台红线。  
> **目标规模**：10 万用户 × 10 助手（100 万助手）、单助手 1 万条消息 + 1,000 个文件/网页快照的横向可扩展架构。

---

## 第一部分：L2 情景记忆（`episodic`）与 L3 归档知识库（`archive`）

### 1.1 职责边界与调用原则

- **上下文窗口（L0）** 归属 `core/agent`，**持久化记忆（`core/memory/`）** 分为三层：
  1. **`working`（L1 · 已落地）**：常驻活跃便签（20–50 条），通过 Step 2 `<system-reminder>` 仅推 `rev` 增量。
  2. **`episodic`（L2 · 情景/事实记忆）**：提炼后的极简原子事实与经历，支持双时间覆盖演化（`valid_from` / `valid_to` / `superseded_by`）。
  3. **`archive`（L3 · 全量归档知识库）**：无损、只追加的原文与证据切片库（历史对话、上传文档、网页快照、图片/PDF 派生提取文本）。
- **严格工具按需检索原则**：**L2 与 L3 均绝不自动塞入上下文**（不启用 Step 2 自动预召回），全部由主 Agent 按需通过工具调用检索，最大化保护 OpenAI Prompt Prefix KV Cache 命中率。

### 1.2 10 万用户级存储与同步架构（PG17 + Outbox + Debezium + Kafka + ES）

```text
PG17 事务 (写权威表 episodic_memories / archive_chunks + 写 memory_outbox_events)
  ──(wal_level=logical, max_slot_wal_keep_size)──► Debezium PostgreSQL Connector (Outbox EventRouter)
  ──(Partition Key = user_id)──► Kafka (KRaft 无 ZooKeeper)
      ├── yuki.memory.index.v1   (主索引流)
      └── yuki.memory.index.dlq  (失败死信队列，支持告警与重放)
  ──► Yuki Go Indexer (cmd/indexer, franz-go 纯 Go 零 CGO)
      ├── 攒批消费 (≤64 条或 200ms)
      ├── 仅正文/tags 变化时批量调用 OpenAI Embeddings (text-embedding-3-small, dimensions=512)
      ├── 状态变更 (valid_to/superseded_by) 直接走 ES partial update，零 Embedding 费用
      └── ES _bulk (routing=user_id, 版本/幂等控制)
  ──► Elasticsearch (analysis-ik + 真 BM25 + 512d int8_hnsw/bbq kNN)
```

- **PostgreSQL 17 仅做权威事实源**：`episodic_memories`、`archive_documents`、`archive_chunks` 均**不建向量与大 GIN 索引**，主键/组合索引均以 `user_id` 打头，为按 `user_id` 分区/分库留好基础。
- **Elasticsearch 索引策略**：
  - 独立双索引：`yuki_episodic_v1` 与 `yuki_archive_v1`；
  - 强制 `routing = user_id`（单用户查询只打 1 个 Shard）；
  - 中文分词采用 `analysis-ik`：**索引时 `ik_max_word` + 查询时 `ik_smart`**，并配套 `keyword` / 代码标识符切词；
  - 向量采用 `text-embedding-3-small` 512 维截断（`dimensions=512`）+ ES 量化 kNN（`int8_hnsw` / `bbq_hnsw`），内存占用较 `float32 1536d` 降低 12–96 倍；
  - 混合检索：ES BM25（`tags^2 + content^1`）+ ES kNN 向量召回 → Go 侧分通道归一化至 `[0, 1]`（BM25 零锚定最大值归一化 + 向量余弦零点锚定与噪声底保护归一化）后线性加权融合（保留 RRF $k=60$ 兼容原语）；L3 支持按 `(doc_id, chunk_index ± 1)` 批量回读邻居切片（Neighbor Expansion）。
- **增量与全量闭环**：增量走 `Outbox → Debezium → Kafka → cmd/indexer`；修改 ES Mapping 时通过 `cmd/indexer --reindex` 按 `user_id` 扫 PG 权威表重放重建。

### 1.3 精简后的 L2 情景记忆模型（`core/memory/episodic`）

- 去掉写死的 `kind` 枚举、`title`、`confidence`、`importance` 等冗余字段，仅保留：
  - `id`, `user_id`, `assistant_id`, `scope`（`assistant` | `global_personal`，严格限定同一 `user_id`）
  - `content`（1–3 句自包含记忆正文）
  - `tags TEXT[]`（自由标签，入库规范化去重；写入时向 Curator 提供当前助手 Top-30 高频标签引导复用收敛；**检索时不作硬过滤 `WHERE`，仅作为 ES BM25 高权重加分字段与 UI 浏览归类**）
  - `event_at`（可选事件时间）
  - `valid_from`, `valid_to`, `superseded_by`（双时间覆盖演进链）
  - `source_run_id`, `source_seq_start`, `source_seq_end`（溯源对话）
- **统一异步 Curator**：复用现有 `CurateWorkingMemoryActivity`，轮末检索 Top-5 相似活跃 L2 记忆 + Top-30 已有标签，协同维护 L1 `working` 与 L2 `episodic`（`add` / `supersede` / `invalidate`）。

### 1.4 L3 归档知识库与 PDF/图片统一多模态管道（`core/memory/archive`）

- **四类归档来源**（音视频媒体转写本阶段不做）：
  1. `timeline_segment`：轮末增量归档（推进 `assistants.archived_until_seq`）+ Step 3 80% Compact 前强制兜底归档，保留 `seq_start..seq_end`；
  2. `uploaded_file` / `note`：纯文本/Markdown/代码/CSV/JSON 结构感知分块（~600 tokens + 80 overlap）；
  3. `web_snapshot`：`web_extract(urls, save_to_archive=true)` 抓回正文按 URL + checksum 幂等入库；
  4. `visual_document`（**图片 + PDF 统一处理**）：由于 OpenAI Responses API 原生同时支持图片（`input_image`）与 PDF（`input_file`）的 **Base64 Data URI** 输入，两者统一经 `MediaExtractor` 调用 `gpt-6.2-astra`（`reasoning_effort=low` + RustFS Base64 Data URI）提取结构化正文/OCR 摘要后分块入 L3，并保留 `asset_id` 关联。
- **原件按需重读（`media_inspect` 工具）**：
  - 主 Agent 在 L3 命中带 `asset_id` 的图片/PDF 切片后，可调用 `media_inspect(asset_id)`；
  - 工具校验 `user_id` 归属及 MIME（仅允许 `image/*` 与 `application/pdf`），通过 `ToolResult.InspectAssets` 在 Step 6 写入一条仅含轻量 `asset_id` 的 `context_items`；
  - 下一 Step 1 由现有 `hydrateContentParts` 自动从 RustFS（带 Redis 缓存）水合为严格 `data:<mime>;base64,...` 送入 OpenAI Responses API（严守平台红线 #3）。

---

## 第二部分：云端沙箱子系统（KVM/PVM + CubeSandbox + `yuki-sandboxd` + Xray/TUN + SELinux）

### 2.1 总体架构与安全隔离

- **虚拟化底座**：KVM / PagetableVM（PVM，兼容无嵌套虚拟化的普通云主机）+ **CubeSandbox**（`CubeMaster`/`CubeAPI` 控制面 + `CubeProxy` 数据面 + `CubeCoW` 快照池）。
- **OCI 基础镜像**（`sandbox/images/base/Dockerfile`）：
  - Debian Bookworm Slim + Node.js 22 LTS（`npm`/`pnpm`/`tsx`）+ Python 3.12（`uv`/`pip`/常用科学计算与文档库）+ `git`、`ripgrep`、`jq`、`curl`、`zip/unzip`、`sqlite3`；
  - 保留 `envd`（`:49983`）兼容 CubeSandbox 模板构建与探活；
  - 打包自研静态 Go 二进制 **`yuki-sandboxd`**（`CGO_ENABLED=0`，监听 `:49990`）。
- **最小权限 + SELinux 加固（绝不用 root，不开 sudo）**：
  - 清除镜像内 `sudo` 与非必要 SUID/SGID 位；
  - `yuki-sandboxd` 以受限专用控制账号 `sandboxd`（`UID 999`）运行，仅在内存持有每沙箱随机 256-bit `SANDBOX_AUTH_TOKEN`；
  - 所有 Shell 会话与用户代码均降权至非 root 账号 `workspace`（`UID 1000`），并在 `exec` 前清洗环境变量，阻断凭据泄漏；
  - 配套 SELinux Type Enforcement 策略（`sandbox/selinux/yuki_sandbox.te` + `yuki_sandbox.fc`）：严格分离 `yuki_sandboxd_t`、`yuki_workspace_t` 与 `yuki_tun_t` 三个安全域，禁止 `yuki_workspace_t` 访问 `yuki_sandboxd_t` 的 `/proc`、修改 `/etc`/`/usr`/TUN 路由与网络配置、执行 `ptrace` 或加载内核模块，将写权限严格收敛至 `/workspace` 与 `/tmp`。

### 2.1.1 微虚拟机内的 Playwright 脚本

主 Agent 使用单个 `playwright` 工具提交自定义异步 JavaScript 函数体。每次执行提供新的 Chromium `browser`、`context` 和 `page`。在一次脚本内可以打开多个标签页和维持登录状态。脚本以工作区 UID 1000 在助手的微虚拟机内执行，使用原生 Playwright API。审核 Agent 审核整段脚本。出站继续经 TUN 策略，浏览器进程沿用 `:49990` 的鉴权入口。依赖使用 pnpm 锁文件。

```js
await page.goto('https://example.org');
console.log(await page.title());
await screenshot(page);
```

工具返回 `console.log` 输出和截图资产。单次最多导出三张 PNG，每张上限 8 MiB。Agent 可以用 `media_inspect` 查看 `screenshots[].asset_id`，或将它传给 `send_message.attachment_ids`。消息复用现有的 `image` 类型。脚本间可以通过工作区文件显式保存需要复用的状态。

**模板发布**

1. 从仓库根目录构建 `podman build -f sandbox/images/base/Dockerfile -t <registry>/yuki-sandbox:<tag> .`，发布到 CubeMaster 可访问的 OCI registry。
2. 创建模板时声明 `--expose-port 49990`，并以独立低权限身份启动 envd，清除其环境里的 `SANDBOX_AUTH_TOKEN`。可信启动阶段运行 `yuki-tun-setup`，随后启动 Xray（UID 998）及 `yuki-sandboxd --browser-worker /opt/yuki-browser/worker.mjs`（UID 999、GID 1000）。验收二进制文件能力 `cap_setuid,cap_setgid,cap_kill=ep`、工作区共享组、Chromium 用户命名空间和 Guest SELinux 策略。出站规则生效后应存在只读的 `/run/yuki-tun/ready`。 [CubeSandbox 模板文档](https://docs.cubesandbox.com/guide/tutorials/template-from-image.html)
3. 配置 API 和 Worker 的 `CUBESANDBOX_TEMPLATE_ID`。验证 `CUBESANDBOX_PROXY_URL` 能到达 `/sandbox/<id>/49990/v1/browser`，再用新助手执行测试脚本、导出截图并在 App 内预览。已有沙箱继续使用其原模板，切换模板前按需导出工作区文件。

### 2.2 网络出站治理（沙箱内 TUN + 宿主机 Xray 黑名单）

- **策略目标**：放行正常公网（`pip`/`npm`/`git` 等），**彻底拦截一切内网、云元数据、有害域名、有害 IP 以及 BT/P2P/垃圾邮件等高危协议**，同时定向放行 RustFS 预签名服务端点供 `yuki-sandboxd` 导入/导出文件。
- **沙箱内 TUN 配置**（`sandbox/network/tun-setup.sh` + `sandbox/network/guest-xray-tun.json`）：
  - 沙箱内通过受限域 `yuki_tun_t` 拉起轻量 TUN 设备（`tun0`）与策略路由，将所有非本地/非 `CubeProxy` 控制面的出站 TCP/UDP 流量透明封装转发至宿主机 Xray 代理入口（`HOST_XRAY_ADDR`），确保沙箱内任何进程无法绕过黑名单直连内网。
- **宿主机 Xray 黑名单配置**（`infra/xray/sandbox-egress.json`）：
  - 开启 `sniffing`（`http`、`tls`、`quic`、`fakedns` + `bittorrent`）；
  - 路由按优先级匹配：
    1. **显式放行 RustFS 预签名目标**（如配置变量替换后的 RustFS host:port）→ `direct-rustfs`；
    2. **拦截内网与云元数据**（`geoip:private`、`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、`127.0.0.0/8`、`169.254.0.0/16`、`100.64.0.0/10`、`fc00::/7`、`fe80::/10`）→ `blackhole`；
    3. **拦截有害协议与滥用端口**（`protocol: ["bittorrent"]`、P2P/DHT/常见矿池端口与 SMTP `25/465/587`）→ `blackhole`；
    4. **拦截有害域名与有害 IP**（`geosite:category-malware`、`geosite:category-cryptominers`、`ext:yuki_blacklist.dat:blocked-domains` + 自定义恶意域名/IP 列表）→ `blackhole`；
    5. **放行其余正常公网流量** → `freedom`。

### 2.3 Go Guest Agent（`yuki-sandboxd`）能力规范

独立源码位于 `backend/internal/sandboxd/` 与 `backend/cmd/sandboxd/`，通过 `:49990` 暴露受 Bearer Token 保护的 HTTP/JSON API：

1. **持久化、可复用、同步/异步双模式 Shell 会话**：
   - 每个 `session_id` 绑定独立 PTY + 独立进程组（`Setsid: true`，降权 `workspace` UID 1000）运行持久 `/bin/bash --noprofile --norc`，跨命令完整保留 `cwd`、环境变量、`venv`/`nvm` 激活状态与后台作业；
   - **零干扰边界协议**：将命令写入临时脚本再在持久 bash 内 `source`，结束后打印带加密随机 token 的哨兵行 `__YUKI_SENTINEL_<hex>__:<exit_code>:<cwd>`，彻底避免多行脚本/引号/heredoc 错乱与回显误判；
   - **同步自动转异步**：`mode="sync"` 在 `timeout_ms`（默认 30s）内完成直接返回完整输出与 `exit_code`；超时不杀进程，自动切换为 `running` 并返回 `exec_id`、`output_so_far`、`next_offset`；
   - **异步管理**：支持 `mode="async"` 立即返回、`poll(offset, wait_ms)` 长轮询增量输出（内存 256 KB RingBuffer + 16 MB 滚动日志防 OOM）、`input` 发交互输入、`signal` 向整个进程组 `-pgid` 发 `SIGINT`/`SIGTERM`/`SIGKILL` 清理子进程树、`close` 彻底回收会话。
2. **文件管理与零密钥 RustFS 进出**：
   - 统一经 `safePath` + `EvalSymlinks` 校验防路径穿越；
   - `read`（支持行区间、二进制嗅探、64 KB 单次上限、返回 `sha256`）、`list`（目录/glob、自动忽略 `.git`/`node_modules`）、`write`（原子 `.tmp` + `fsync` + `rename`）、`edit`（唯一匹配局部替换 + 可选 `expected_sha256` 乐观锁）；
   - `import`（接收后端签发的短时效 RustFS Presigned GET URL，流式下载校验 `max_bytes` 与 `sha256` 后原子落盘）；
   - `export`（接收后端签发的短时效 RustFS Presigned PUT URL，流式上传并返回 `sha256`/`size_bytes`/`mime`，后端 `HeadObject` 验真后入库 `media_assets`）。

### 2.4 沙箱三态生命周期与后端集成

- 每个 `(user_id, assistant_id)` 拥有最多 1 个活跃沙箱记录（`assistant_sandboxes` 表，`auth_token_enc` 走 AES-256-GCM 加密）；
- 首次调用工具按需创建或从 CubeSandbox `snapshot_id` 唤醒（`Cold/Paused → Running`），空闲超时自动 `Pause/Snapshot` 释放 CPU 与内存；
- Worker 每 30 秒通过同一个 Temporal Schedule 巡检。按助手加 PostgreSQL 事务锁，重新检查活动时间和运行中的 Guest 请求，再暂停实例。CubeSandbox 控制面确认实例已消失时，下次使用先尝试已有快照，再按需创建。
- 新实例使用 CubeSandbox 的超时暂停策略。巡检或工具首次接触旧实例时接管其超时配置，避免默认销毁策略清除手动暂停的工作区。
- 暴露 10 个高内聚内置工具（`sandbox_shell_open/exec/poll/interact`、`sandbox_file_read/list/write/edit/import/export`），全部落库 `tool_calls`；
- 同步新增用户端沙箱状态查看 / 手动休眠 / 手动重置 REST API 并更新 [docs/api/openapi.yaml](../api/openapi.yaml)。

---

## 第三部分：数据库迁移与包目录规划

- **数据库迁移**：`backend/migrations/00002_phase2_memory_and_sandbox.sql`
  - `assistants` 新增 `archived_until_seq BIGINT NOT NULL DEFAULT 0`
  - `episodic_memories`（精简结构，主索引 `(user_id, assistant_id)`）
  - `archive_documents`、`archive_chunks`（权威纯文本，主索引以 `user_id` 打头）
  - `memory_outbox_events`（Debezium WAL 监听专用 Outbox 表）
  - `assistant_sandboxes`（CubeSandbox 生命周期与加密鉴权元数据）
- **新增后端模块（严守四层依赖方向）**：
  - `backend/internal/core/memory/search/`（纯 Go 分块器、RRF 融合与检索端口）
  - `backend/internal/core/memory/episodic/`（精简 L2 服务、双时间覆盖、自由标签收敛）
  - `backend/internal/core/memory/archive/`（L3 对话/文档/网页/图片+PDF 统一管道、邻居切片扩展）
  - `backend/internal/core/sandbox/`（三态生命周期、RustFS Presign 编排与接口端口）
  - `backend/internal/core/agent/tools/{memory,sandbox}.go`（记忆工具、`media_inspect` 与沙箱工具）
  - `backend/internal/adapter/openai/embeddings.go`（OpenAI Embeddings 批量客户端 + Redis 24h 查询缓存 + 指数退避）
  - `backend/internal/adapter/elasticsearch/`（ES REST/Bulk/Search 客户端，`routing=user_id` + IK + BM25 + 512d kNN）
  - `backend/internal/adapter/kafka/`（`franz-go` Kafka 消费者与 DLQ 生产者 + Debezium Outbox 事件解析）
  - `backend/internal/adapter/cubesandbox/`（CubeAPI 控制面 + CubeProxy 数据面）
  - `backend/internal/adapter/postgres/{episodic_repo,archive_repo,sandbox_repo}.go`
  - `backend/internal/sandboxd/` + `backend/cmd/sandboxd/`（沙箱内 Go Guest Agent）
  - `backend/cmd/indexer/`（Kafka → OpenAI Embed → ES 批处理索引器与 `--reindex` 回填入口）
  - `backend/internal/delivery/httpapi/{memory,sandbox}.go`（REST 观测/管理端点）
- **新增基础设施与安全配置**：
  - `docker-compose.yaml`（PG 开启 `wal_level=logical` + `max_slot_wal_keep_size`；新增 Elasticsearch + IK Dockerfile、Kafka KRaft、Debezium Connect）
  - `infra/elasticsearch/{Dockerfile,mappings/episodic.json,mappings/archive.json}`
  - `infra/debezium/register-memory-outbox.json`
  - `infra/xray/sandbox-egress.json`
  - `sandbox/images/base/Dockerfile`
  - `sandbox/network/{tun-setup.sh,guest-xray-tun.json}`
  - `sandbox/selinux/{yuki_sandbox.te,yuki_sandbox.fc,README.md}`

---

## 第四部分：日志审计数据湖（Outbox + Kafka + ClickHouse / RustFS）与风控策略下发

### 4.1 分层审计存储职责（不污染 Elasticsearch、不打爆 PG 主库）

- **Elasticsearch**：专注 L2/L3 记忆检索，不写入巨型原始模型 JSON 或海量访问日志。
- **PostgreSQL 17（低频强安全控制面审计 + 版本化风控策略）**：
  - `audit_events`：只追加、带哈希链（`prev_hash` + `event_hash = sha256(...)`）记录登录/封禁/改配置/邀请码变更/管理员查阅 Run Trace/风控策略下发，专供 Admin 后台做低频精确检索（`GET /api/v1/admin/audit-logs`）。
  - `risk_policies`：版本化风控策略权威表（单调递增 `version`）。
  - `audit_outbox_events`：Debezium 专用 Outbox 表，路由至 Kafka `yuki.audit.events.v1` 与 `yuki.risk.policy.v1`（compacted）。
- **ClickHouse（`github.com/ClickHouse/clickhouse-go/v2`，列式 OLAP 热分析，ZSTD 压缩 + 90 天 TTL）+ RustFS（365 天不可变冷归档）**：
  - 全量高频原始日志统一经 `Outbox → Debezium → Kafka (yuki.audit.events.v1) → cmd/audit-sink` 攒批双写至 ClickHouse（`audit_logs`、`llm_request_logs`）与 RustFS（`audit/archive/yyyy/mm/dd/part-*.jsonl.gz`）。

### 4.2 五类核心日志采集规范

1. **模型原始请求/响应 JSON（`llm_raw_request`，Claim-Check 模式）**：
   - 在 `adapter/openai` 捕获发往 `/v1/responses` 的原始请求 JSON 与响应摘要，**入库前强制剥离所有内联 `data:<mime>;base64,...`**（替换为轻量摘要 `[base64_redacted mime=... sha256=... bytes=...]`，避免巨型图片/PDF 重复膨胀与突破 Kafka 1MB 上限），脱敏凭证后 gzip 存入 RustFS（`audit/llm-raw/...json.gz`），仅将指针 `payload_rustfs_key` 与 Token/耗时元数据经 Outbox/Kafka 写入 ClickHouse `llm_request_logs`。
2. **Xray API 出站统计与拦截审计（`xray_egress`）**：
   - 宿主机 `infra/xray/sandbox-egress.json` 开启内置 gRPC API（`127.0.0.1:10085`，含 `StatsService`、`RoutingService`、`HandlerService`）与 `stats` 计数器；
   - `adapter/xray` 通过轻量 gRPC 客户端定时拉取 Xray `StatsService/QueryStats` 出站与 `block` 命中指标写入 `yuki.audit.events.v1`。
3. **沙箱调用审计（`sandbox_call`）**：
   - 每次 `sandbox_shell_*` / `sandbox_file_*` / `import` / `export` 记录结构化审计事件入 Outbox/Kafka。
4. **SELinux AVC 审计（`selinux_avc`）**：
   - Worker 通过鉴权接口轮询运行中的 Guest，解析 `avc: denied` 日志并以实例和日志内容推导稳定事件 ID，在 PostgreSQL Outbox 去重。开启 `auto_kill_on_avc` 时，实际拒绝会重置产生该记录的实例，permissive 记录仅写审计。
5. **Tool Call AVC（`tool_call_avc`）**：
   - Agent Loop Step 5 接入可热更新的静态风控 `ToolAVC` 层（全局禁用工具、危险参数正则拦截、单轮调用上限、强制转 Review Agent），连同 Review Agent 的 `allow`/`deny` 决策全部输出 `tool_call_avc` 审计事件。

### 4.3 基于 Kafka 的风控策略下发（取代 Redis Pub/Sub）

- Redis Pub/Sub 仅保留给瞬态在线客户端 WebSocket 推送；风控策略下发严格走 **PG `risk_policies` + `audit_outbox_events` → Debezium → Kafka `yuki.risk.policy.v1`（单分区 compacted Topic）**：
  - `api` / `worker` 启动时读取 PG 权威活跃策略快照，随后独立订阅 `yuki.risk.policy.v1`，按 `version > localVersion` 幂等热更新内存策略，断线重连自动追平不丢单；
  - `cmd/audit-sink` 内独立消费组 `yuki-risk-xray-sync` 订阅 `yuki.risk.policy.v1`，将 `sandbox_egress` 黑名单规则幂等推送至宿主机 Xray `RoutingService` gRPC API。
- 管理后台新增接口（同步更新 `docs/api/openapi.yaml`）：
  - `GET /api/v1/admin/audit-logs`（仅查 PG 低频控制面安全审计）
  - `GET /api/v1/admin/risk-policies`（查当前生效策略与版本历史）
  - `POST /api/v1/admin/risk-policies/dispatch`（发布并经 Kafka 下发新版本风控策略）
