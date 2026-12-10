<div align="center">
  <img src="assets/logo.svg" alt="Логотип Yuki" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>Muse / Grok Bot с открытым исходным кодом и поддержкой self-hosting.</strong></p>
  <p>Больше никакого формата «вопрос — ответ» как в ChatGPT: он выполняет сложные задачи в облачной песочнице, запоминает ваш контекст и привычки и умеет сам писать вам первым.</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_ko.md">한국어</a> ·
    <a href="README_fr.md">Français</a> ·
    <a href="README_de.md">Deutsch</a> ·
    <a href="README_ru.md">Русский</a> ·
    <a href="https://yuki.pagefault.app">Сайт</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** — это **Muse / Grok Bot** с открытым исходным кодом и поддержкой самостоятельного развёртывания (self-hosting). Вместо привычного для ChatGPT диалога «вопрос — ответ» в одноразовой сессии каждый ассистент здесь работает как постоянный персональный агент: он умеет выполнять сложные задачи в изолированной облачной песочнице с помощью shell, настоящего браузера, кода и ваших MCP-инструментов, непрерывно помнит ваши предпочтения, проекты и контекст, а благодаря расписанию и вебхукам может сам написать вам первым, поделиться новостями и сообщить о результатах.

> [!NOTE]
> Проект находится на ранней стадии разработки и может содержать ошибки. Если вы столкнётесь с проблемами, пожалуйста, сообщите о них в Issues — я постараюсь исправить их как можно скорее.

---

## Скриншоты

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="Yuki делится интересной историей в чате" width="200" />
      <br /><sub>Инициативные сообщения</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="Экран памяти ассистента" width="200" />
      <br /><sub>Память ассистента</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="Вопросы по изображениям в чате" width="200" />
      <br /><sub>Вопросы по изображениям</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="Календарь с предстоящими напоминаниями" width="200" />
      <br /><sub>Задачи по расписанию</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="Проверка наличия товара в браузере" width="200" />
      <br /><sub>Браузерная песочница</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="Трассировка запуска с вызовами инструментов в панели администратора" width="320" />
      <br /><sub>Трассировка запусков</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="Журнал аудита безопасности в панели администратора" width="320" />
      <br /><sub>Аудит безопасности</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="Настройки политик риска для пользователей" width="320" />
      <br /><sub>Политики риска</sub>
    </td>
  </tr>
</table>

---

## Руководство по самостоятельному развёртыванию

Yuki поддерживает два режима развёртывания. Базовая конфигурация не требует инфраструктуры песочниц; облачные рабочие пространства подключаются по желанию.

| Режим | Что включено | Дополнительные требования |
| :--- | :--- | :--- |
| **Базовый (Core)** | Непрерывный чат, живая память, инициативные сообщения, расписание, поиск в интернете, персональные MCP-инструменты | Нет |
| **Базовый + облачные рабочие пространства** | Всё перечисленное выше, плюс инструменты оболочки/файлов и браузер внутри изолированного рабочего стола E2B с зашифрованным резервным копированием | API-ключ E2B Cloud; RustFS для резервных копий; `YUKI_MASTER_KEY`; опционально публичный Xray SOCKS5 |

### 1. Настройка окружения

```bash
cp .env.example .env
```

Перед тем как открывать доступ к Yuki за пределами localhost, обновите следующие значения в `.env`:
- `JWT_SECRET` и `ENCRYPTION_KEY` (надёжные случайные секреты; `ENCRYPTION_KEY` должен содержать не менее 64 шестнадцатеричных символов)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`
- `RUSTFS_PUBLIC_ENDPOINT` (публично доступный endpoint объектного хранилища для подписанных URL медиафайлов)
- `CORS_ALLOWED_ORIGINS` (домены вашей панели администратора и веб-клиента)

Ключи LLM (OpenAI-совместимые) и веб-поиска (Tavily) указывать в `.env` необязательно — их можно настроить и протестировать прямо в панели администратора в разделе **Providers**.

### 2. Запуск инфраструктуры и бэкенда

```bash
docker compose --profile app up -d
```

Эта команда запускает общие сервисы, загружает готовые образы бэкенда и панели администратора из GHCR и выполняет разовую миграцию. `yuki-migrate` создаёт начальную учётную запись администратора и завершается, после чего запускаются остальные сервисы. Панель администратора доступна по адресу `http://localhost:3000`. Все контейнеры приложения используют сетевой режим `host` (Linux), поэтому адреса `localhost` в `.env` продолжают работать.

Чтобы собрать образы из исходного кода вместо загрузки готовых:

```bash
for service in migrate api worker; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

Укажите `YUKI_IMAGE_PREFIX` и `YUKI_IMAGE_TAG` в `.env`, если публикуете образы в собственном пространстве имён.

Чтобы запускать Go-сервисы напрямую, а не в контейнерах, поднимите только инфраструктуру и запустите их из исходников:

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API и WebSocket (:8080)
go -C backend run ./cmd/worker     # Цикл агента, расписание, L3-сводки, индексатор ES и архиватор аудита RustFS
```

`worker` в одном процессе обслуживает очередь агентов Temporal (`yuki-agent-queue`) вместе с фоновыми пулами воркеров PostgreSQL для суммирования L3-эпох, индексации памяти в Elasticsearch и архивирования аудита в RustFS. Используйте `go -C backend run ./cmd/worker --reindex` для пересборки индекса Elasticsearch из PostgreSQL или `--retry-failed-outbox` для повторной обработки отложенных ошибочных записей outbox.

### 3. Панель администратора

Панель администратора уже запущена на `http://localhost:3000`. Войдите под начальной учётной записью администратора, чтобы настроить провайдеров моделей и начислить кредиты, а затем разместите API за HTTPS обратным прокси (например, `https://yuki-api.example.com`) с включённой поддержкой WebSocket-соединений (`Upgrade`).

Для разработки или запуска отдельно от Compose:

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 4. Подключение мобильного приложения (смена URL в приложении или сборка собственного APK)

По умолчанию приложение подключается к **`https://yuki-api.pagefault.app`**. Для собственного сервера выберите один из вариантов:

#### Вариант A: указать свой сервер в готовом приложении (рекомендуется)
1. Скачайте и установите Android APK со страницы [Releases](https://github.com/AspirinMX/yuki/releases) или из артефактов GitHub Actions.
2. На **экране входа** нажмите меню `•••` в правом верхнем углу → **Адрес сервера (Server Address)**.
3. Введите URL вашего бэкенда (например, `https://yuki-api.example.com`), нажмите **Проверить подключение**, чтобы убедиться в отклике, и нажмите **Сохранить** (при желании адрес всегда можно сбросить на значение по умолчанию).

#### Вариант B: собрать собственный APK вручную
- **Локально**:

  Потребуется установить Android Studio либо Android SDK и Android NDK.

  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # При необходимости задайте EXPO_PUBLIC_API_URL=https://yuki-api.example.com в .env.local
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 5. Подключение облачных рабочих пространств (опционально)

Пропустите этот раздел, если вам достаточно базового развёртывания. Без E2B ассистенты по-прежнему общаются, запоминают контекст, делятся новостями, работают по расписанию, ищут в интернете и вызывают MCP-инструменты — недоступны будут только инструменты оболочки, работы с файлами и браузер.

#### 5.1 Сборка шаблона рабочего стола E2B

```bash
cd sandbox/e2b
E2B_API_KEY=<your-e2b-key> ./build.sh
```

Шаблон включает Ubuntu 24.04 + XFCE + Google Chrome stable + X11VNC/noVNC + LibreOffice + fcitx5. Он собирается под именем `yuki-desktop-v1` с 2 vCPU, 4 ГБ ОЗУ и таймаутом автопаузы 15 минут.

#### 5.2 Настройка бэкенда

```env
E2B_API_KEY=<your-e2b-key>
E2B_TEMPLATE_ID=yuki-desktop-v1
DESKTOP_PUBLIC_URL=https://yuki-api.example.com
DESKTOP_MAX_RUNTIME=15m
YUKI_MASTER_KEY=<32-byte-base64>
RUSTFS_ENDPOINT=http://rustfs:9000
RUSTFS_BUCKET=yuki-media
```

`YUKI_MASTER_KEY` шифрует ключ резервного копирования (DEK) каждого пользователя. При постановке на паузу и остановке создаются проверенные снимки restic в `RUSTFS_BUCKET/desktop-backups`; не меняйте мастер-ключ, иначе старые резервные копии станут нечитаемыми.

Для аудита исходящего трафика через Xray и динамической блокировки настройте публичный TLS SOCKS5 inbound и укажите его для E2B:

```env
E2B_EGRESS_PROXY_ADDR=xray.example.com:1080
E2B_EGRESS_PROXY_USER=<user-id>
E2B_EGRESS_PROXY_PASS=<socks-password>
E2B_EGRESS_PROXY_TLS=true
E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com
XRAY_API_ADDR=127.0.0.1:10085
```

Выполните `docker compose --profile app up -d`, чтобы перезапустить API и воркер с новой конфигурацией.

#### 5.3 Опциональная лёгкая JavaScript-песочница

Опциональный сервис `yuki-js-worker` выполняет JavaScript ES-модули в изолированных подпроцессах Deno/V8 под средой выполнения **gVisor `runsc`** на хосте. Перед включением профиля `js` установите закреплённую версию `runsc` и зарегистрируйте её в Docker (`infra/gvisor/install-runsc.sh`). Используйте `export default` для возврата JSON-результата и `console.log` для вывода логов. Доступны стандартные `import`, `await`, `crypto.subtle`, `TextEncoder` и `TextDecoder`, а также `node:crypto`, `node:buffer`, `node:util`, `node:url` и `node:zlib`.

В образ предварительно включены пакеты `lodash`, `date-fns`, `decimal.js`, `fast-xml-parser`, `papaparse`, `semver`, `smol-toml`, `yaml` и `zod` — импортируйте их по имени пакета. Загрузка модулей выполняется офлайн; скрипты не имеют доступа к сети, файлам хоста, переменным окружения или подпроцессам.

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<shared-random-token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

Инструмент `run_code` регистрируется только при непустом `JS_WORKER_ADDR`. По умолчанию воркер допускает до 4 одновременных выполнений, лимит времени — 30 секунд, размер кода — до 128 КиБ и куча V8 — до 256 МиБ на выполнение. Собрать образ воркера из исходного кода можно командой:

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

При настроенном воркере значение `AGENT_PTC_MODE=mixed` включает как прямые вызовы инструментов, так и программные вызовы из JavaScript. Укажите `only`, чтобы направлять основного агента исключительно через `run_code` и его программный каталог инструментов, или `off`, чтобы использовать `run_code` только для вычислений наряду с прямыми вызовами. Перед включением PTC примените миграции базы данных и обновите JS-воркер.

Внутри скрипта можно вызывать `await tools.schedule_list({})` или `await tools.core_memory_read_all({})`. Используйте `Promise.all` для независимых операций чтения, `export default` для передачи результата модели и `await tools.send_message({ content })` для отправки сообщения пользователю.

Для локальной сборки выполните `npm ci --ignore-scripts`, `npm run build` и `cargo test --locked` в каталоге `backend/js-worker`. Для сборки Rust требуются CMake и libclang.

---

## Документация

- [Руководство для контрибьюторов](CONTRIBUTING.md)
- [Руководство по продукту и дизайну мобильного приложения](docs/app/design-and-guidelines.md)
- [Руководство по фронтенду панели администратора](docs/admin/frontend-guidelines.md)
- [Спецификация REST API](docs/api/openapi.yaml) · [Протокол событий WebSocket](docs/api/ws-events.yaml)

---

## Дружественные ссылки

- [Linux.do](https://linux.do/)

---

## Участники

[![Yuki contributors](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## История звёзд

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="График истории звёзд Yuki на GitHub" />
  </picture>
</a>

---

## Лицензия

Лицензия MIT © 2026 **AspirinMX**. Подробности см. в [LICENSE](LICENSE).
