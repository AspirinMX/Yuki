<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>Ein Open-Source-, selbst hostbarer Muse / Grok Bot.</strong></p>
  <p>Kein bloßes Frage-und-Antwort-Spiel wie bei ChatGPT: Er erledigt komplexe Aufgaben in einer Cloud-Sandbox, merkt sich dauerhaft deinen Kontext und meldet sich sogar von selbst zum Chatten.</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_ko.md">한국어</a> ·
    <a href="README_fr.md">Français</a> ·
    <a href="README_de.md">Deutsch</a> ·
    <a href="README_ru.md">Русский</a> ·
    <a href="https://yuki.pagefault.app">Website</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** ist ein Open-Source-, selbst hostbarer **Muse / Grok Bot**. Statt wie bei ChatGPT in einem kurzlebigen Frage-Antwort-Fenster stehen zu bleiben, läuft jeder Assistent als dauerhafter persönlicher Agent: Er führt Shell-Befehle aus, steuert einen echten Browser, startet Code und nutzt eigene MCP-Werkzeuge in einer isolierten Cloud-Sandbox für komplexe Aufgaben, merkt sich fortlaufend deine Vorlieben, laufenden Projekte und Zusammenhänge und kann sich über Zeitpläne und Webhooks auch eigenständig bei dir melden, Updates teilen und mit dir chatten.

> [!NOTE]
> Das Projekt befindet sich derzeit in einem frühen Entwicklungsstadium und kann noch verschiedene Fehler enthalten. Wenn du auf Probleme stößt, melde sie bitte in den Issues – ich gebe mein Bestes, sie zu beheben.

---

## Screenshots

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="Yuki teilt eine Geschichte im Chat" width="200" />
      <br /><sub>Proaktives Teilen</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="Ansicht für das Gedächtnis des Assistenten" width="200" />
      <br /><sub>Assistenten-Gedächtnis</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="Fragen und Antworten zu Bildern im Chat" width="200" />
      <br /><sub>Bildfragen</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="Kalender mit anstehenden Erinnerungen" width="200" />
      <br /><sub>Geplante Erinnerungen</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="Produktverfügbarkeit im Browser geprüft" width="200" />
      <br /><sub>Browser-Sandbox</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="Admin-Ausführungsprotokoll mit Tool-Aufrufen" width="320" />
      <br /><sub>Ausführungs-Trace</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="Admin-Sicherheitsaudit-Protokoll" width="320" />
      <br /><sub>Sicherheitsaudit</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="Benutzerspezifische Risikorichtlinien" width="320" />
      <br /><sub>Risikorichtlinien</sub>
    </td>
  </tr>
</table>

---

## Anleitung zum Self-Hosting

Yuki unterstützt zwei Betriebsmodi. Der Kernbetrieb benötigt keine Sandbox-Infrastruktur; Cloud-Arbeitsbereiche sind optional.

| Modus | Funktionsumfang | Zusätzliche Anforderungen |
| :--- | :--- | :--- |
| **Core** | Endloser Chat, lebendiges Gedächtnis, proaktives Teilen, Zeitpläne, Websuche, persönliche MCP-Tools | Keine |
| **Core + Cloud-Arbeitsbereiche** | Alles oben Genannte sowie Shell-/Datei-Tools und ein Browser in einem isolierten E2B-Desktop mit verschlüsseltem Backup | Ein E2B-Cloud-API-Key; RustFS für Backups; `YUKI_MASTER_KEY`; optional ein öffentlicher Xray-SOCKS5-Proxy |

### 1. Umgebung konfigurieren

```bash
cp .env.example .env
```

Bevor du Yuki über `localhost` hinaus erreichbar machst, passe diese Werte in `.env` an:
- `JWT_SECRET` und `ENCRYPTION_KEY` (starke Zufallsschlüssel; `ENCRYPTION_KEY` muss mindestens 64 Hex-Zeichen lang sein)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`
- `RUSTFS_PUBLIC_ENDPOINT` (öffentlich erreichbarer Object-Storage-Endpunkt für signierte Medien-URLs)
- `CORS_ALLOWED_ORIGINS` (deine Admin-Console- / Web-Origins)

Schlüssel für LLM (OpenAI-kompatibel) und Websuche (Tavily) sind in `.env` optional – du kannst sie direkt in der Admin Console unter **Providers** konfigurieren und testen.

### 2. Infrastruktur & Backend starten

```bash
docker compose --profile app up -d
```

Dadurch werden die gemeinsamen Dienste gestartet, die vorgefertigten Backend- und Admin-Console-Images aus GHCR gezogen und die einmalige Migration ausgeführt. `yuki-migrate` legt den initialen Admin-Account an und beendet sich danach; die übrigen Dienste starten im Anschluss. Die Admin Console ist unter `http://localhost:3000` erreichbar. Alle Anwendungscontainer verwenden Host-Networking (Linux), sodass die `localhost`-URLs in `.env` weiterhin funktionieren.

Wenn du die Images lieber selbst aus dem Quellcode bauen möchtest, statt sie herunterzuladen:

```bash
for service in migrate api worker; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

Setze `YUKI_IMAGE_PREFIX` und `YUKI_IMAGE_TAG` in `.env`, falls du die Images unter deinem eigenen Namespace veröffentlichst.

Um die Go-Dienste direkt statt in Containern auszuführen, starte nur die Infrastruktur und führe sie aus dem Quellcode aus:

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP-API & WebSocket (:8080)
go -C backend run ./cmd/worker     # Agent-Loop, Zeitpläne, L3-Zusammenfassung, ES-Indexer & RustFS-Audit-Archivierer
```

`worker` betreibt die Temporal-Agent-Queue (`yuki-agent-queue`) zusammen mit PostgreSQL-Hintergrund-Worker-Pools für L3-Epochen-Zusammenfassungen, Elasticsearch-Gedächtnisindexierung und RustFS-Audit-Archivierung in einem einzigen Prozess. Nutze `go -C backend run ./cmd/worker --reindex`, um Elasticsearch aus PostgreSQL neu aufzubauen, oder `--retry-failed-outbox`, um zurückgestellte fehlgeschlagene Outbox-Einträge erneut zu verarbeiten.

### 3. Admin Console

Die Admin Console läuft bereits unter `http://localhost:3000`. Melde dich mit deinem Bootstrap-Admin-Konto an, um Modellanbieter zu konfigurieren und Credits zuzuweisen, und stelle die API hinter einen HTTPS-Reverse-Proxy (z. B. `https://yuki-api.example.com`) mit aktivierter WebSocket-Upgrade-Unterstützung.

Für die Entwicklung oder Ausführung außerhalb von Compose:

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 4. Mobile App verbinden (URL in der App wechseln oder eigene APK bauen)

Standardmäßig verbindet sich die App mit **`https://yuki-api.pagefault.app`**. Für selbst gehostete Instanzen hast du zwei Möglichkeiten:

#### Option A: Vorgefertigte App auf deinen Server umstellen (Empfohlen)
1. Lade die Android-APK aus den [Releases](https://github.com/AspirinMX/yuki/releases) oder den GitHub-Actions-Artifacts herunter und installiere sie.
2. Tippe auf dem **Anmeldebildschirm** oben rechts auf das `•••`-Menü → **Serveradresse**.
3. Gib deine Backend-URL ein (z. B. `https://yuki-api.example.com`), tippe auf **Verbindung testen**, um die Latenz zu prüfen, und tippe auf **Speichern** (du kannst jederzeit zur Standardadresse zurückkehren).

#### Option B: Eigene APK selbst bauen
- **Lokal**:

  Du benötigst Android Studio oder das Android SDK und Android NDK.

  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # Optional EXPO_PUBLIC_API_URL=https://yuki-api.example.com in .env.local setzen
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 5. Cloud-Arbeitsbereiche aktivieren (Optional)

Überspringe diesen Abschnitt, wenn du nur den Kernbetrieb nutzen möchtest. Ohne E2B können Assistenten weiterhin chatten, sich erinnern, Inhalte teilen, Aufgaben planen, im Web suchen und MCP-Tools aufrufen; lediglich Shell-, Datei- und Browser-Tools stehen dann nicht zur Verfügung.

#### 5.1 E2B-Desktop-Template erstellen

```bash
cd sandbox/e2b
E2B_API_KEY=<your-e2b-key> ./build.sh
```

Das Template umfasst Ubuntu 24.04 + XFCE + Google Chrome Stable + X11VNC/noVNC + LibreOffice + fcitx5. Es wird als `yuki-desktop-v1` mit 2 vCPU, 4 GB RAM und einem Auto-Pause-Timeout von 15 Minuten gebaut.

#### 5.2 Backend konfigurieren

```env
E2B_API_KEY=<your-e2b-key>
E2B_TEMPLATE_ID=yuki-desktop-v1
DESKTOP_PUBLIC_URL=https://yuki-api.example.com
DESKTOP_MAX_RUNTIME=15m
YUKI_MASTER_KEY=<32-byte-base64>
RUSTFS_ENDPOINT=http://rustfs:9000
RUSTFS_BUCKET=yuki-media
```

`YUKI_MASTER_KEY` verschlüsselt den Backup-DEK jedes Nutzers. Beim Pausieren und Beenden werden verifizierte restic-Snapshots in `RUSTFS_BUCKET/desktop-backups` erstellt – halte den Master-Key unbedingt konstant, da ältere Backups sonst unlesbar werden.

Für Xray-Egress-Auditing und dynamische Sperrungen konfiguriere einen öffentlichen TLS-SOCKS5-Inbound und verweise E2B darauf:

```env
E2B_EGRESS_PROXY_ADDR=xray.example.com:1080
E2B_EGRESS_PROXY_USER=<user-id>
E2B_EGRESS_PROXY_PASS=<socks-password>
E2B_EGRESS_PROXY_TLS=true
E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com
XRAY_API_ADDR=127.0.0.1:10085
```

`docker compose --profile app up -d` startet API und Worker mit der neuen Konfiguration neu.

#### 5.3 Optionale leichtgewichtige JavaScript-Sandbox

Der optionale `yuki-js-worker` führt JavaScript-ES-Module in isolierten Deno/V8-Subprozessen unter der **gVisor `runsc`**-Runtime des Hosts aus. Installiere eine gepinnte Version von `runsc` und registriere sie bei Docker, bevor du das `js`-Profil aktivierst (`infra/gvisor/install-runsc.sh`). Verwende `export default` für das JSON-Ergebnis und `console.log` für Logs. Standard-`import`, `await`, `crypto.subtle`, `TextEncoder` und `TextDecoder` stehen ebenso zur Verfügung wie `node:crypto`, `node:buffer`, `node:util`, `node:url` und `node:zlib`.

Das Image enthält bereits `lodash`, `date-fns`, `decimal.js`, `fast-xml-parser`, `papaparse`, `semver`, `smol-toml`, `yaml` und `zod`, die direkt über ihren Paketnamen importiert werden können. Das Laden von Modulen erfolgt vollständig offline, und Skripte haben keinen Zugriff auf Netzwerk, Host-Dateien, Umgebungsvariablen oder Subprozesse.

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<shared-random-token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

`run_code` wird nur registriert, wenn `JS_WORKER_ADDR` nicht leer ist. Standardmäßig erlaubt der Worker vier gleichzeitige Ausführungen, ein Zeitlimit von 30 Sekunden, 128 KiB Codegröße und einen 256 MiB V8-Heap pro Ausführung. So baust du das Worker-Image aus dem Quellcode:

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

Bei konfiguriertem Worker aktiviert `AGENT_PTC_MODE=mixed` sowohl direkte Tool-Aufrufe als auch programmatische Aufrufe aus JavaScript. Setze ihn auf `only`, um den Haupt-Agenten über `run_code` und dessen programmatischen Tool-Katalog laufen zu lassen, oder auf `off`, um `run_code` ausschließlich für Berechnungen neben direkten Aufrufen bereitzustellen. Führe die Datenbankmigrationen aus und aktualisiere den JS-Worker, bevor du PTC aktivierst.

Nutze `await tools.schedule_list({})` oder `await tools.core_memory_read_all({})` innerhalb eines Skripts. Verwende `Promise.all` für unabhängige Lesezugriffe, `export default` für das an das Modell zurückgegebene Ergebnis und `await tools.send_message({ content })`, um eine Nachricht an den Nutzer zu senden.

Für einen lokalen Build führe `npm ci --ignore-scripts`, `npm run build` und `cargo test --locked` in `backend/js-worker` aus. Für den Rust-Build werden CMake und libclang benötigt.

---

## Dokumentation

- [Leitfaden zum Mitwirken](CONTRIBUTING.md)
- [Produkt- & Designrichtlinien der Mobile App](docs/app/design-and-guidelines.md)
- [Richtlinien für die Admin Console](docs/admin/frontend-guidelines.md)
- [REST-API-Spezifikation](docs/api/openapi.yaml) · [WebSocket-Ereignisprotokoll](docs/api/ws-events.yaml)

---

## Empfohlene Links

- [Linux.do](https://linux.do/)

---

## Mitwirkende

[![Yuki contributors](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## Star History

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Yuki GitHub Star-History-Diagramm" />
  </picture>
</a>

---

## Lizenz

MIT License © 2026 **AspirinMX**. Siehe [LICENSE](LICENSE) für Details.
