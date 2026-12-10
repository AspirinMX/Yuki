<div align="center">
  <img src="assets/logo.svg" alt="Yuki 로고" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>오픈 소스 기반의 셀프 호스팅 Muse / Grok Bot.</strong></p>
  <p>ChatGPT처럼 묻고 답하는 대화창을 넘어, 클라우드 샌드박스에서 복잡한 작업을 처리하고, 당신의 취향과 맥락을 기억하며, 먼저 말을 걸어오기도 합니다.</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_ko.md">한국어</a> ·
    <a href="README_fr.md">Français</a> ·
    <a href="README_de.md">Deutsch</a> ·
    <a href="README_ru.md">Русский</a> ·
    <a href="https://yuki.pagefault.app">웹사이트</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki**는 오픈 소스 기반의 셀프 호스팅 **Muse / Grok Bot**입니다. ChatGPT처럼 일회성 대화창에서 한 번 묻고 한 번 답하는 방식이 아니라, 계속 살아 움직이는 개인 에이전트로 동작합니다. 격리된 클라우드 샌드박스 안에서 셸 명령, 브라우저 제어, 코드 실행, 사용자 정의 MCP 도구 호출로 복잡한 작업을 대신 완수하고, 사용자의 취향·진행 중인 프로젝트·맥락을 지속적으로 기억하며, 예약 작업과 Webhook을 통해 적절한 타이밍에 먼저 말을 걸어 대화를 나누고 진행 상황을 알려줍니다.

> [!NOTE]
> 이 프로젝트는 현재 초기 개발 단계에 있으며 일부 버그가 있을 수 있습니다. 문제가 발생하면 이슈로 제보해 주세요. 최선을 다해 수정하겠습니다.

---

## 스크린샷

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="채팅에서 이야기를 먼저 공유하는 Yuki" width="200" />
      <br /><sub>먼저 말 걸기 및 공유</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="어시스턴트 메모리 화면" width="200" />
      <br /><sub>어시스턴트 메모리</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="채팅 내 이미지 질의응답" width="200" />
      <br /><sub>이미지 질문</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="예정된 알림이 표시된 캘린더" width="200" />
      <br /><sub>예약 알림</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="브라우저에서 상품 재고를 확인하는 화면" width="200" />
      <br /><sub>브라우저 샌드박스</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="도구 호출이 포함된 관리자 실행 추적" width="320" />
      <br /><sub>실행 추적</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="관리자 보안 감사 로그" width="320" />
      <br /><sub>보안 감사</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="사용자별 위험 정책 설정" width="320" />
      <br /><sub>위험 정책</sub>
    </td>
  </tr>
</table>

---

## 셀프 호스팅 가이드

Yuki는 두 가지 배포 모드를 제공합니다. 코어(Core) 배포에는 샌드박스 인프라가 필요하지 않으며, 클라우드 워크스페이스는 선택 사항입니다.

| 모드 | 제공 기능 | 추가 요구 사항 |
| :--- | :--- | :--- |
| **코어 (Core)** | 끝없는 대화, 지속 메모리, 먼저 말 걸기 및 공유, 예약 작업, 웹 검색, 개인 MCP 도구 | 없음 |
| **코어 + 클라우드 워크스페이스** | 위 모든 기능 + 암호화 백업이 지원되는 격리된 E2B 데스크톱 내 셸/파일 도구 및 브라우저 | E2B Cloud API 키, 백업용 RustFS, `YUKI_MASTER_KEY`, 선택 사항으로 공개 Xray SOCKS5 |

### 1. 환경 설정

```bash
cp .env.example .env
```

Yuki를 localhost 외부에 노출하기 전에 `.env`에서 다음 값을 변경하세요:
- `JWT_SECRET` 및 `ENCRYPTION_KEY` (강력한 무작위 비밀 값. `ENCRYPTION_KEY`는 최소 64자리 16진수 문자열이어야 합니다)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`
- `RUSTFS_PUBLIC_ENDPOINT` (서명된 미디어 URL을 위해 외부에서 접근 가능한 오브젝트 스토리지 엔드포인트)
- `CORS_ALLOWED_ORIGINS` (관리자 콘솔 / 웹 오리진)

LLM(OpenAI 호환) 및 웹 검색(Tavily) API 키는 `.env`에 필수로 입력하지 않아도 됩니다. 관리자 콘솔의 **Providers** 메뉴에서 직접 설정하고 테스트할 수 있습니다.

### 2. 인프라 및 백엔드 시작

```bash
docker compose --profile app up -d
```

이 명령은 공용 서비스를 시작하고 GHCR에서 사전 빌드된 백엔드 및 관리자 콘솔 이미지를 가져온 뒤 일회성 마이그레이션을 실행합니다. `yuki-migrate`가 초기 관리자 계정을 생성하고 종료하면 나머지 서비스가 시작됩니다. 관리자 콘솔은 `http://localhost:3000`에서 제공됩니다. 모든 애플리케이션 컨테이너는 호스트 네트워킹(Linux)을 사용하므로 `.env`의 `localhost` URL이 그대로 동작합니다.

이미지를 가져오는 대신 소스에서 직접 빌드하려면 다음을 실행하세요:

```bash
for service in migrate api worker; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

자체 네임스페이스로 이미지를 게시하는 경우 `.env`에 `YUKI_IMAGE_PREFIX`와 `YUKI_IMAGE_TAG`를 설정하세요.

컨테이너 대신 Go 서비스를 소스에서 직접 실행하려면 인프라만 먼저 시작한 뒤 각 서비스를 실행합니다:

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API & WebSocket (:8080)
go -C backend run ./cmd/worker     # Agent loop, schedules, L3 summary, ES indexer & RustFS audit archiver
```

`worker`는 단일 프로세스 안에서 Temporal 에이전트 큐(`yuki-agent-queue`)와 함께 L3 에포크 요약, Elasticsearch 메모리 인덱싱, RustFS 감사 로그 아카이빙을 담당하는 PostgreSQL 백그라운드 워커 풀을 실행합니다. PostgreSQL에서 Elasticsearch 인덱스를 재구축하려면 `go -C backend run ./cmd/worker --reindex`를, 보류된 실패 아웃박스 행을 재시도하려면 `--retry-failed-outbox`를 사용하세요.

### 3. 관리자 콘솔

관리자 콘솔은 이미 `http://localhost:3000`에서 실행 중입니다. 부트스트랩 관리자 계정으로 로그인해 모델 공급자를 설정하고 크레딧을 지급한 다음, WebSocket 업그레이드가 활성화된 HTTPS 리버스 프록시(예: `https://yuki-api.example.com`) 뒤에 API를 배치하세요.

Compose 외부에서 개발하거나 실행하려면 다음을 사용하세요:

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 4. 모바일 앱 연결 (앱 내 URL 변경 또는 직접 APK 빌드)

앱의 기본 서버 주소는 **`https://yuki-api.pagefault.app`**입니다. 셀프 호스팅 인스턴스에 연결하려면 아래 두 가지 방법 중 하나를 선택하세요:

#### 방법 A: 사전 빌드된 앱을 자체 서버에 연결 (권장)
1. [Releases](https://github.com/AspirinMX/yuki/releases) 또는 GitHub Actions Artifacts에서 Android APK를 다운로드하여 설치합니다.
2. **로그인 화면**에서 오른쪽 상단의 `•••` 메뉴 → **서버 주소**를 탭합니다.
3. 백엔드 URL(예: `https://yuki-api.example.com`)을 입력하고 **연결 테스트**를 탭해 지연 시간을 확인한 뒤 **저장**을 탭합니다(언제든지 기본 주소로 복원할 수 있습니다).

#### 방법 B: 커스텀 APK 직접 빌드
- **로컬 빌드**:

  Android Studio 또는 Android SDK와 Android NDK가 설치되어 있어야 합니다.

  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # Optionally set EXPO_PUBLIC_API_URL=https://yuki-api.example.com in .env.local
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 5. 클라우드 워크스페이스 활성화 (선택 사항)

코어 기능만 배포하는 경우 이 섹션을 건너뛰세요. E2B가 없어도 어시스턴트는 대화, 메모리, 먼저 말 걸기 및 공유, 예약 작업, 웹 검색, MCP 도구 호출을 모두 수행할 수 있으며, 셸·파일·브라우저 도구만 비활성화됩니다.

#### 5.1 E2B 데스크톱 템플릿 빌드

```bash
cd sandbox/e2b
E2B_API_KEY=<your-e2b-key> ./build.sh
```

이 템플릿은 Ubuntu 24.04 + XFCE + Google Chrome stable + X11VNC/noVNC + LibreOffice + fcitx5로 구성됩니다. 2 vCPU, 4 GB RAM, 15분 자동 일시 중지 타임아웃 사양의 `yuki-desktop-v1`으로 빌드됩니다.

#### 5.2 백엔드 설정

```env
E2B_API_KEY=<your-e2b-key>
E2B_TEMPLATE_ID=yuki-desktop-v1
DESKTOP_PUBLIC_URL=https://yuki-api.example.com
DESKTOP_MAX_RUNTIME=15m
YUKI_MASTER_KEY=<32-byte-base64>
RUSTFS_ENDPOINT=http://rustfs:9000
RUSTFS_BUCKET=yuki-media
```

`YUKI_MASTER_KEY`는 각 사용자의 백업 DEK를 래핑합니다. 일시 중지 및 종료 시 `RUSTFS_BUCKET/desktop-backups`에 검증된 restic 스냅샷이 생성되므로, 마스터 키를 변경하지 말고 안전하게 유지하세요. 키가 바뀌면 기존 백업을 읽을 수 없게 됩니다.

Xray 아웃바운드 감사 및 동적 차단을 사용하려면 공개 TLS SOCKS5 인바운드를 구성하고 E2B가 이를 바라보도록 설정하세요:

```env
E2B_EGRESS_PROXY_ADDR=xray.example.com:1080
E2B_EGRESS_PROXY_USER=<user-id>
E2B_EGRESS_PROXY_PASS=<socks-password>
E2B_EGRESS_PROXY_TLS=true
E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com
XRAY_API_ADDR=127.0.0.1:10085
```

`docker compose --profile app up -d`를 실행하면 새 설정으로 API와 워커가 재시작됩니다.

#### 5.3 경량 JavaScript 샌드박스 (선택 사항)

선택 사항인 `yuki-js-worker`는 호스트의 **gVisor `runsc`** 런타임 아래 격리된 Deno/V8 서브프로세스에서 JavaScript ES 모듈을 실행합니다. `js` 프로필을 활성화하기 전에 고정된 버전의 `runsc`를 설치하고 Docker에 등록하세요(`infra/gvisor/install-runsc.sh`). JSON 결과 반환에는 `export default`를, 로그 출력에는 `console.log`를 사용합니다. 표준 `import`, `await`, `crypto.subtle`, `TextEncoder`, `TextDecoder`와 함께 `node:crypto`, `node:buffer`, `node:util`, `node:url`, `node:zlib`를 사용할 수 있습니다.

이미지에는 `lodash`, `date-fns`, `decimal.js`, `fast-xml-parser`, `papaparse`, `semver`, `smol-toml`, `yaml`, `zod`가 기본 번들되어 있으며 패키지 이름으로 바로 import할 수 있습니다. 모듈 로딩은 오프라인으로 동작하며 스크립트는 네트워크, 호스트 파일, 환경 변수 또는 서브프로세스에 접근할 수 없습니다.

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<shared-random-token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

`run_code`는 `JS_WORKER_ADDR`가 비어 있지 않을 때만 등록됩니다. 워커의 기본 제한은 동시 실행 4개, 실행 제한 시간 30초, 코드 크기 128 KiB, 실행당 V8 힙 256 MiB입니다. 워커 이미지를 소스에서 빌드하려면 다음을 실행하세요:

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

워커가 설정된 상태에서 `AGENT_PTC_MODE=mixed`를 지정하면 직접 도구 호출과 JavaScript 내 프로그래밍 방식 호출을 모두 활성화합니다. 메인 에이전트가 `run_code` 및 프로그래밍 방식 도구 카탈로그를 통해 동작하도록 하려면 `only`로 설정하고, 직접 도구 호출과 함께 순수 연산용으로만 `run_code`를 유지하려면 `off`로 설정하세요. PTC를 활성화하기 전에 데이터베이스 마이그레이션을 적용하고 JS 워커를 업데이트해야 합니다.

스크립트에서는 `await tools.schedule_list({})` 또는 `await tools.core_memory_read_all({})`처럼 호출할 수 있습니다. 독립적인 읽기 작업에는 `Promise.all`을, 모델에 결과를 전달할 때는 `export default`를, 사용자에게 메시지를 보낼 때는 `await tools.send_message({ content })`를 사용하세요.

로컬 빌드는 `backend/js-worker` 디렉터리에서 `npm ci --ignore-scripts`, `npm run build`, `cargo test --locked`를 실행합니다. Rust 빌드에는 CMake와 libclang이 필요합니다.

---

## 문서

- [기여 가이드](CONTRIBUTING.md)
- [모바일 앱 제품 및 디자인 가이드라인](docs/app/design-and-guidelines.md)
- [관리자 콘솔 가이드라인](docs/admin/frontend-guidelines.md)
- [REST API 명세](docs/api/openapi.yaml) · [WebSocket 이벤트 프로토콜](docs/api/ws-events.yaml)

---

## 관련 링크

- [Linux.do](https://linux.do/)

---

## 기여자

[![Yuki contributors](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## Star History

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Yuki GitHub star history chart" />
  </picture>
</a>

---

## 라이선스

MIT License © 2026 **AspirinMX**. 자세한 내용은 [LICENSE](LICENSE)를 참고하세요.
