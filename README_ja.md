<div align="center">
  <img src="assets/logo.svg" alt="Yuki のロゴ" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>次の AI アシスタントは、もっと友だちに近い存在でいい。</strong></p>
  <p>昼寝から目を覚ましてスマホを開くと、いつもの通知に混じって、友だちからのメッセージが届いている。</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="https://yuki.pagefault.app">公式サイト</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="MIT ライセンス" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="バックエンドの CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="管理コンソールの CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Android APK のビルド" /></a>
  </p>
</div>

**Yuki** は、セルフホストできるオープンソースの個人向け AI アシスタントです。アシスタントごとに一つの会話が続き、あなたの好みや取り組んでいることを覚えています。気になりそうな話題があれば自分から声をかけて共有し、ツールの利用やコードの実行、リマインダーの設定もできます。久しぶりに話しかけたときも、前の会話の続きから始められます。

> [!NOTE]
> このプロジェクトは開発初期段階です。不具合を見つけたら [Issues](https://github.com/AspirinMX/yuki/issues) でお知らせください。

---

## スクリーンショット

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="アシスタントがチャットで話題を共有する様子" width="200" />
      <br /><sub>アシスタントからの共有</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="アシスタントの記憶を確認する画面" width="200" />
      <br /><sub>アシスタントの記憶</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="チャットで画像について質問する様子" width="200" />
      <br /><sub>画像について質問</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="今後のリマインダーを表示したカレンダー" width="200" />
      <br /><sub>リマインダー</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="ブラウザーで商品の在庫を確認する様子" width="200" />
      <br /><sub>ブラウザーのサンドボックス</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="管理コンソールでツール呼び出しの詳細を表示した実行トレース" width="320" />
      <br /><sub>実行トレース</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="管理コンソールのセキュリティ監査ログ" width="320" />
      <br /><sub>セキュリティ監査</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="管理コンソールのユーザー単位のリスク管理設定" width="320" />
      <br /><sub>リスク管理ポリシー</sub>
    </td>
  </tr>
</table>

---

## セルフホスティングガイド

> [!NOTE]
> E2B デスクトップ、暗号化バックアップ、noVNC ゲートウェイ、Xray BYOP の設計は [E2B サンドボックス再設計](docs/e2b-sandbox-rearchitecture.md) を参照してください。

Yuki の基本構成にはサンドボックスが不要です。必要に応じてクラウドワークスペースを追加できます。

| 構成 | 利用できる機能 | 追加要件 |
| :--- | :--- | :--- |
| **基本構成** | 継続したチャット、長期記憶、アシスタントからの共有、リマインダー、ウェブ検索、個人用 MCP ツール | なし |
| **基本構成 + クラウドワークスペース** | 分離デスクトップ内の Shell/ファイルツールとブラウザー | E2B Cloud API キー、RustFS バックアップ、YUKI_MASTER_KEY、任意の公開 Xray SOCKS5 |

### 1. 環境変数を設定する

```bash
cp .env.example .env
```

Yuki を外部に公開する前に、`.env` の以下の値を変更してください。

- `JWT_SECRET` と `ENCRYPTION_KEY` には推測しにくいランダムな値を設定します。`ENCRYPTION_KEY` は 64 桁以上の 16 進数文字列が必要です。
- `BOOTSTRAP_ADMIN_EMAIL`、`BOOTSTRAP_ADMIN_PASSWORD` を設定します。
- `RUSTFS_PUBLIC_ENDPOINT` には、画像やファイルの署名付き URL を使うために、外部からアクセスできるオブジェクトストレージのエンドポイントを指定します。
- `CORS_ALLOWED_ORIGINS` には、管理コンソールと Web クライアントのオリジンを指定します。

LLM（OpenAI 互換 API）とウェブ検索（Tavily）の API キーは、`.env` では省略できます。起動後に管理コンソールのプロバイダー設定画面で登録し、接続をテストできます。

### 2. インフラとバックエンドを起動する

```bash
docker compose --profile app up -d
```

このコマンドは共通サービスを起動し、GHCR からビルド済みのバックエンドと管理コンソールのイメージを取得して、データベースのマイグレーションを実行します。`yuki-migrate` が初期管理者を登録して終了した後、残りのサービスが起動します。管理コンソールは `http://localhost:3000` で利用できます。すべてのアプリケーションコンテナは Linux のホストネットワークを使うため、`.env` の `localhost` アドレスをそのまま使えます。

イメージをソースからビルドする場合は、次のコマンドを実行します。

```bash
for service in migrate api worker pipeline; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

独自の名前空間でイメージを公開する場合は、`.env` の `YUKI_IMAGE_PREFIX` と `YUKI_IMAGE_TAG` を変更してください。

Go サービスをホスト上で直接実行する場合は、Compose でインフラだけを起動してから各サービスを起動します。

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API と WebSocket（既定は :8080）
go -C backend run ./cmd/worker     # アシスタントの会話ループ、リマインダー、非同期 L3 要約 worker
go -C backend run ./cmd/pipeline   # オプション。記憶インデクサー + ClickHouse/RustFS 監査シンク
```

`worker` は agent キューと L3 要約キュー（`yuki-summary-queue`）を同じプロセスで実行し、要約生成は非同期のままです。`pipeline` は記憶インデクサーと audit-sink の 2 つの Kafka consumer を同じプロセスで実行します。

### 3. 管理コンソールを設定する

Compose で起動した管理コンソールには `http://localhost:3000` からアクセスできます。`.env` に設定した初期管理者アカウントでログインし、モデルプロバイダーを設定してクレジットを付与します。バックエンド API は、WebSocket のアップグレードに対応したリバースプロキシを通じて、`https://yuki-api.example.com` などの HTTPS URL で公開します。

ローカル開発時や、Compose を使わずに実行する場合は、次のコマンドを使います。

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 4. モバイルアプリを接続する

アプリの既定の接続先は **`https://yuki-api.pagefault.app`** です。セルフホストしたサーバーに接続するには、アプリ内で接続先を変更するか、既定の接続先を変更した APK をビルドします。

#### 方法 A. ビルド済みアプリで接続先を変更する（推奨）

1. [Releases](https://github.com/AspirinMX/yuki/releases) または GitHub Actions の成果物から Android APK をダウンロードしてインストールします。
2. **ログイン画面**の右上にある `•••` メニューをタップし、**サーバーアドレス（服务器地址）**を選びます。
3. バックエンドの URL（例 `https://yuki-api.example.com`）を入力し、**接続テスト（测试连接）**で疎通と応答時間を確認します。問題がなければ **保存** をタップします。接続先はいつでも既定のアドレスに戻せます。

#### 方法 B. カスタム APK をビルドする

- **GitHub Actions でビルド（推奨）**。リポジトリをフォークし、**Actions → Build Android APK → Run workflow** を選びます。
  - 既定の接続先 `api_url`、`build_type`（`release` または `debug`）、対象 ABI を指定できます。既定の ABI は `arm64-v8a` です。
  - 必要に応じてリポジトリの Secrets を設定します。独自のリリース署名には `ANDROID_KEYSTORE_*`、FCM と Expo Push によるバックグラウンド通知には `GOOGLE_SERVICES_JSON_BASE64` と `EXPO_EAS_PROJECT_ID` を使います。
- **ローカルでビルドしてインストール**する場合は、次のコマンドを実行します。

  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # 必要に応じて .env.local に EXPO_PUBLIC_API_URL=https://yuki-api.example.com を設定
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 5. クラウドワークスペースを有効化する（任意）

基本構成のみならこの節は不要です。E2B なしでもチャット、記憶、共有、スケジュール、Web 検索、MCP は利用できますが、Shell・ファイル・ブラウザーツールは使えません。

#### 5.1 E2B デスクトップテンプレートをビルドする

sandbox/e2b で E2B_API_KEY を設定して build.sh を実行します。テンプレートは Ubuntu 24.04、XFCE、Chrome stable、X11VNC/noVNC、LibreOffice、fcitx5 を含み、2 vCPU / 4 GB、15 分で自動 pause します。

#### 5.2 バックエンドを設定する

E2B_API_KEY、E2B_TEMPLATE_ID=yuki-desktop-v1、DESKTOP_PUBLIC_URL、YUKI_MASTER_KEY、RustFS を設定します。pause/destroy は検証済みの restic スナップショットを RustFS に保存します。Xray 監査を使う場合は E2B_EGRESS_PROXY_ADDR/USER/PASS と XRAY_API_ADDR を設定します。

#### 5.3 任意の軽量 JavaScript サンドボックス

`yuki-js-worker` は、ホストの **gVisor `runsc`** 上で隔離された Deno/V8 の子プロセスを実行します。`js` プロファイルを有効にする前に `infra/gvisor/install-runsc.sh` で固定版の `runsc` を登録してください。JSON の結果は `export default` で返し、ログには `console.log` を使います。標準の `import`、`await`、`crypto.subtle`、`TextEncoder`、`TextDecoder` に加えて、`node:crypto`、`node:buffer`、`node:util`、`node:url`、`node:zlib` を利用できます。

イメージには `lodash`、`date-fns`、`decimal.js`、`fast-xml-parser`、`papaparse`、`semver`、`smol-toml`、`yaml`、`zod` が含まれ、パッケージ名でインポートできます。モジュールはオフラインで読み込まれます。スクリプトからネットワーク、ホストのファイル、環境変数にアクセスしたり、子プロセスを起動したりすることはできません。

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<shared-random-token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

`run_code` は `JS_WORKER_ADDR` が設定されている場合にだけ登録されます。既定では最大 4 タスクを同時に実行でき、各タスクの制限は実行時間 30 秒、コードサイズ 128 KiB、V8 ヒープ 256 MiB です。ワーカーのイメージは次のコマンドでソースからビルドできます。

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

ワーカーを設定した上で `AGENT_PTC_MODE=mixed` を指定すると、ツールを直接呼び出す方法と、JavaScript から呼び出す方法を併用できます。`only` では、メインエージェントは PTC 対応ツールを `run_code` 経由で呼び出します。`off` では、ツールの直接呼び出しと計算用の `run_code` が利用できます。PTC を有効にする前に、データベースのマイグレーションを適用し、JS ワーカーを更新してください。

スクリプトでは `await tools.schedule_list({})` や `await tools.core_memory_read_all({})` を使えます。独立した読み取り処理は `Promise.all` で並行実行できます。まとめた結果は `export default` で返し、ユーザーへのメッセージは `await tools.send_message({ content })` で送信します。

ローカルでビルドするには、`backend/js-worker` で `npm ci --ignore-scripts`、`npm run build`、`cargo test --locked` の順に実行します。Rust のビルドには CMake と libclang が必要です。

---

## 関連ドキュメント

- [コントリビューションガイド](CONTRIBUTING.md)
- [モバイルアプリの方針とデザインガイドライン](docs/app/design-and-guidelines.md)
- [管理コンソールのデザインガイドライン](docs/admin/frontend-guidelines.md)
- [REST API 仕様](docs/api/openapi.yaml) · [WebSocket イベント仕様](docs/api/ws-events.yaml)
- [バックエンドのアーキテクチャ](docs/backend-architecture.md)
- [E2B サンドボックス再設計](docs/e2b-sandbox-rearchitecture.md)

---

## 関連リンク

- [Linux.do](https://linux.do/)

---

## コントリビューター

[![Yuki のコントリビューター](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## GitHub スター数の推移

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Yuki の GitHub スター数の推移" />
  </picture>
</a>

---

## ライセンス

MIT License © 2026 **AspirinMX**。詳細は [LICENSE](LICENSE) を参照してください。