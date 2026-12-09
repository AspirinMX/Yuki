<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>你需要的下一位 AI 助理，可以更像朋友。</strong></p>
  <p>午睡醒來打開手機，除了平常的通知，還有朋友傳訊息來找你聊聊。</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">簡體中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="https://yuki.pagefault.app">官網</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** 是一款可自行部署的開源個人 AI 助理。每位助理都像一位長期聯絡的朋友。你們的對話一直延續，助理記得你的偏好和手邊正在做的事，也會主動跟你聊天，分享你感興趣的話題。助理還能呼叫工具、執行程式碼，以及設定定時提醒。

> [!NOTE]
> 專案仍在開發初期。遇到問題時，歡迎到 [Issues](https://github.com/AspirinMX/yuki/issues) 回報。

---

## 實機畫面

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="助理主動分享話題" width="200" />
      <br /><sub>主動分享</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="助理記憶頁面" width="200" />
      <br /><sub>助理記憶</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="聊天裡的圖片問答" width="200" />
      <br /><sub>圖片問答</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="顯示待辦提醒的行事曆" width="200" />
      <br /><sub>定時提醒</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="透過瀏覽器查詢商品庫存" width="200" />
      <br /><sub>瀏覽器沙箱</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="管理後台執行追蹤詳情" width="320" />
      <br /><sub>執行追蹤</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="管理後台資安稽核日誌" width="320" />
      <br /><sub>資安稽核</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="管理後台的個別使用者風險控管設定" width="320" />
      <br /><sub>風險控管策略</sub>
    </td>
  </tr>
</table>

---

## 自行部署指南

> [!NOTE]
> 伺服器、PVM 核心、CubeSandbox、沙箱範本、反向代理與防火牆的完整設定見[沙箱部署說明](docs/sandbox-setup.md)。

Yuki 的核心版不需要沙箱基礎設施。你可以依需要啟用雲端工作區。

| 模式 | 能力 | 額外要求 |
| :--- | :--- | :--- |
| **核心版** | 無限聊天、長期記憶、主動分享、定時提醒、網路搜尋、個人 MCP | 無 |
| **核心版 + 雲端工作區** | 在此基礎上增加隔離 VM 內執行腳本、處理文件/表格與匯出成品檔案 | 支援 KVM 或 PVM 的 CubeSandbox 主機、8 GB 以上記憶體、`/data/cubelet` 需掛載 XFS 且至少 50 GB |

### 第一步：準備設定

```bash
cp .env.example .env
```

將 Yuki 對外公開前，請先修改 `.env` 裡的下列設定。

- `JWT_SECRET` 和 `ENCRYPTION_KEY` 請使用難以猜測的隨機值。`ENCRYPTION_KEY` 至少要有 64 個十六進位字元。
- `BOOTSTRAP_ADMIN_EMAIL`、`BOOTSTRAP_ADMIN_PASSWORD`、`BOOTSTRAP_INVITE_CODE`
- `RUSTFS_PUBLIC_ENDPOINT`（設為外部可存取的物件儲存位址，用於圖片與檔案預先簽署下載）
- `CORS_ALLOWED_ORIGINS`（填入你的管理後台與 Web 網域）

大型語言模型（OpenAI 相容 API）和網路搜尋（Tavily）的 API 金鑰可以先留空。服務啟動後，可到管理後台的模型供應商頁面設定金鑰並測試連線。

### 第二步：啟動基礎設施與後端

```bash
docker compose --profile app up -d
```

這個指令會啟動共用服務、從 GHCR 下載預先建置的後端與管理後台映像檔，並執行一次資料庫遷移。`yuki-migrate` 建立初始管理員和邀請碼後結束，其餘服務會在遷移完成後啟動。管理後台位於 `http://localhost:3000`。應用程式容器使用 Linux 的 host 網路，因此可直接使用 `.env` 裡的 `localhost` 位址，也能連線至主機上的 CubeSandbox。

如需從原始碼建置映像檔：

```bash
for service in migrate api worker indexer summarizer audit-sink; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

如果在自己的命名空間發布映像檔，修改 `.env` 中的 `YUKI_IMAGE_PREFIX` 與 `YUKI_IMAGE_TAG`。

如不使用容器執行後端，可以只啟動基礎設施，再直接跑 Go 服務：

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API & WebSocket（預設 :8080）
go -C backend run ./cmd/worker     # 助理對話迴圈、定時提醒與主動聊天
go -C backend run ./cmd/indexer    # 選用：長期記憶與 L3 摘要檢索索引器
go -C backend run ./cmd/summarizer # L3 階段摘要 Temporal worker
go -C backend run ./cmd/audit-sink # 選用：儲存稽核紀錄至 ClickHouse 並同步風險控管設定
```

### 第三步：管理後台

開啟 `http://localhost:3000`，用 `.env` 裡的初始管理員帳號登入管理後台，設定模型供應商並產生邀請碼。透過支援 WebSocket 升級的反向代理，以 HTTPS 公開後端 API，例如 `https://yuki-api.example.com`。

本機開發或脫離 Compose 執行時：

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 第四步：將 App 連線到你的後端

App 預設連線至 **`https://yuki-api.pagefault.app`**。你可以直接在 App 裡修改位址，或自行建置指定預設位址的 APK。

#### 方式一：直接在 App 內切換伺服器位址（推薦，免編譯）
1. 從本儲存庫的 [Releases](https://github.com/AspirinMX/yuki/releases) 或 GitHub Actions Artifacts 下載安裝 Android APK。
2. 開啟 App，在**登入頁右上角點選 `•••` 選單 →「伺服器位址」**。
3. 輸入自行部署的後端位址（例如 `https://yuki-api.example.com`），點選 **「測試連線」** 確認能連上伺服器，再點選 **「儲存」**。你隨時可以選擇 **「還原預設位址」**。

#### 方式二：自行建置自訂 APK

- **透過 GitHub Actions 建置（推薦）**。Fork 儲存庫後，選擇 **Actions → Build Android APK → Run workflow**。
  - 可以指定預設連線位址 `api_url`、`build_type`（`release` 或 `debug`）與目標 ABI。預設的 ABI 是 `arm64-v8a`。
  - 可依需要設定儲存庫的 Secrets。若要使用自訂的發行簽署金鑰，設定 `ANDROID_KEYSTORE_*`。若要啟用 Android 的背景推播，設定 `GOOGLE_SERVICES_JSON_BASE64` 和 `EXPO_EAS_PROJECT_ID`。
- **在本機建置並安裝**。
  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # 按需在 frontend/app/.env.local 中設定 EXPO_PUBLIC_API_URL=https://yuki-api.example.com
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

在支援多語言的 Android APK 中，App 預設會跟隨系統語言。如果系統的偏好語言皆不受支援，App 會顯示英文。前往 **我的 → 偏好設定 → 語言**，即可選擇 **繁體中文**。Android 13 以上會開啟系統的 App 語言設定，Android 12 可在 App 內切換。

### 第五步：啟用雲端工作區（選用）

只使用核心版時，可以跳過本節。核心版包含聊天、長期記憶、主動分享、定時提醒、網路搜尋與個人 MCP。若要在隔離環境執行程式碼、操作瀏覽器或匯出產生的檔案，請部署 CubeSandbox。

#### 5.1 部署 CubeSandbox

> 從裸機、PVM 核心、XFS、CubeSandbox 安裝到範本註冊、Nginx 和防火牆的完整步驟與注意事項，見 [沙箱部署說明](docs/sandbox-setup.md)。

CubeSandbox 用硬體隔離的 microVM 執行每個沙箱，需要宿主機有 `/dev/kvm`，或在普通 x86_64 雲伺服器上安裝 **PVM** 宿主核心（PVM 不支援 ARM64）。使用 PVM 時請參考騰訊雲官方部署文件：

- 簡體中文：<https://cubesandbox.com/zh/guide/pvm-deploy.html>
- English: <https://cubesandbox.com/guide/pvm-deploy.html>

通用要求：root 權限、8 GB 以上記憶體、`/data/cubelet` 掛載 XFS 且至少 50 GB 可用空間（計劃保留多個範本時建議 200 GB 以上）。

#### 5.2 建置並註冊 Yuki 範本

基礎映像檔內建 `yuki-sandboxd`（`:49990`）、CubeSandbox 的 `envd`（`:49983`）和 Obscura 無頭瀏覽器。在儲存庫根目錄建置並註冊範本。

```bash
docker build -f sandbox/images/base/Dockerfile \
  -t <registry>/yuki-sandbox-base:v2 .
docker push <registry>/yuki-sandbox-base:v2

cubemastercli tpl create-from-image \
  --image <registry>/yuki-sandbox-base:v2 \
  --writable-layer-size 2G \
  --expose-port 49983 \
  --expose-port 49990 \
  --probe 49983 \
  --probe-path /health
```

記下指令傳回的 `template_id`。沙箱使用 CubeSandbox 提供的預設 IPv4 路由和 DNS。客體防火牆會封鎖前往私有網路、保留位址、雲端中繼資料服務和高風險連接埠的流量。

#### 5.3 設定後端與沙箱出網

```env
CUBESANDBOX_API_URL=http://<cubesandbox-api>:3000
CUBESANDBOX_PROXY_URL=http://<cubesandbox-proxy>:8088
CUBESANDBOX_API_KEY=<your-cubesandbox-api-key>
CUBESANDBOX_TEMPLATE_ID=<template-id>
```

若工作區透過預先簽署 URL 匯入或匯出檔案，請將 `RUSTFS_PUBLIC_ENDPOINT` 指向公網可達的 HTTPS 位址。

```bash
docker compose --profile app up -d
```

用新範本 ID 重啟 `api` 和 `worker`。新建工作區使用新映像檔，舊執行個體與快照沿用建立時的網路設定。重建舊執行個體前請先匯出需要保留的檔案。

`audit-sink` 中的 Xray 整合仍可處理經過 Xray 的流量。已有部署如果依賴 Xray 動態攔截和流量稽核，需先把這些控制遷移到宿主機出口，再切換到新範本。

#### 5.4 選用的輕量 JavaScript 沙箱

選用的 `yuki-js-worker` 在隔離的 Deno/V8 子行程中執行 JavaScript ES 模組。用 `export default` 傳回 JSON 結果，用 `console.log` 紀錄日誌。支援標準 `import`、`await`、`crypto.subtle`、`TextEncoder`、`TextDecoder`，以及 `node:crypto`、`node:buffer`、`node:util`、`node:url` 和 `node:zlib`。

映像檔內建 `lodash`、`date-fns`、`decimal.js`、`fast-xml-parser`、`papaparse`、`semver`、`smol-toml`、`yaml` 和 `zod`，以套件名稱匯入即可。模組離線載入，腳本無法存取網路、宿主檔案或環境變數，也無法啟動子行程。

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<共享隨機 token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

只有 `JS_WORKER_ADDR` 非空白時才會註冊 `run_code`。Worker 預設支援 4 個並行任務，每個任務限時 30 秒，程式碼上限 128 KiB，V8 堆上限 256 MiB。可用以下指令從原始碼建置映像檔。

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

設定 Worker 後，`AGENT_PTC_MODE=mixed` 預設允許直調和透過 JS 編排工具。設為 `only` 時，模型只透過 `run_code` 呼叫支援 PTC 的工具。設為 `off` 可保留純計算的 `run_code` 和現有直調。啟用 PTC 之前先執行資料庫遷移並升級 JS Worker。

在腳本中使用 `await tools.schedule_list({})` 或 `await tools.core_memory_read_all({})`。可以用 `Promise.all` 並行執行只讀查詢。用 `export default` 傳回整理後的結果，用 `await tools.send_message({ content })` 向使用者傳送訊息。

本機開發時，在 `backend/js-worker` 中依次執行 `npm ci --ignore-scripts`、`npm run build` 和 `cargo test --locked`。Rust 建置需要 CMake 和 libclang。

---

## 更多文件

- [貢獻指南](CONTRIBUTING.md)
- [行動 App產品定位與設計規範](docs/app/design-and-guidelines.md)
- [管理後台設計規範](docs/admin/frontend-guidelines.md)
- [REST 介面規範](docs/api/openapi.yaml) · [WebSocket 事件協定](docs/api/ws-events.yaml)
- [技術架構設計](docs/backend-architecture.md)
- [沙箱部署說明](docs/sandbox-setup.md)

---

## 相關連結

- [Linux.do](https://linux.do/)

---

## 貢獻者

[![Yuki 貢獻者](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## GitHub 星號數趨勢

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Yuki 的 GitHub GitHub 星號數趨勢圖" />
  </picture>
</a>

---

## 開源授權

本專案採用 [MIT License](LICENSE) 開源 © 2026 **AspirinMX**。
