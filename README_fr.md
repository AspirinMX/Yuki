<div align="center">
  <img src="assets/logo.svg" alt="Yuki Logo" width="88" height="88" style="border-radius: 22px;" />
  <h1>Yuki</h1>
  <p><strong>Un Muse / Grok Bot open source et auto-hébergeable.</strong></p>
  <p>Fini le simple jeu de questions-réponses à la ChatGPT : il accomplit des tâches complexes dans un sandbox cloud, retient vos habitudes et votre contexte, et peut même venir vous parler de lui-même.</p>
  <p>
    <a href="README.md">English</a> ·
    <a href="README_zh-CN.md">简体中文</a> ·
    <a href="README_zh-TW.md">繁體中文</a> ·
    <a href="README_ja.md">日本語</a> ·
    <a href="README_ko.md">한국어</a> ·
    <a href="README_fr.md">Français</a> ·
    <a href="README_de.md">Deutsch</a> ·
    <a href="README_ru.md">Русский</a> ·
    <a href="https://yuki.pagefault.app">Site web</a>
  </p>
  <p>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/Linux.do-Community-1C1C1E?style=flat-square&labelColor=FFB003" alt="Linux.do" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href=".github/workflows/backend.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/backend.yml/badge.svg" alt="Backend CI" /></a>
    <a href=".github/workflows/admin-image.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/admin-image.yml/badge.svg" alt="Admin Console CI" /></a>
    <a href=".github/workflows/android-apk.yml"><img src="https://github.com/AspirinMX/yuki/actions/workflows/android-apk.yml/badge.svg" alt="Build Android APK" /></a>
  </p>
</div>

**Yuki** est un **Muse / Grok Bot** open source et auto-hébergeable. Loin du simple échange question-réponse façon ChatGPT, chaque assistant fonctionne comme un agent personnel persistant : il peut exécuter des commandes shell, piloter un vrai navigateur, lancer du code et appeler vos outils MCP dans un sandbox cloud isolé pour mener à bien des tâches complexes ; il mémorise durablement vos préférences, vos projets et votre contexte ; et grâce aux tâches planifiées et aux webhooks, il peut aussi prendre l'initiative de venir discuter avec vous et vous tenir informé.

> [!NOTE]
> Le projet en est encore à un stade précoce de développement et peut contenir un certain nombre de bugs. Si vous rencontrez un problème, n'hésitez pas à le signaler dans les issues : je ferai de mon mieux pour le corriger.

---

## Captures d'écran

<table>
  <tr>
    <td align="center" valign="top" width="20%">
      <img src="assets/interact.jpg" alt="Yuki partageant un article dans la discussion" width="200" />
      <br /><sub>Partage proactif</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/memory.jpg" alt="Écran de mémoire de l'assistant" width="200" />
      <br /><sub>Mémoire de l'assistant</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/multimodal.jpg" alt="Question-réponse sur image dans la discussion" width="200" />
      <br /><sub>Questions sur images</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/schedule.jpg" alt="Calendrier avec les rappels à venir" width="200" />
      <br /><sub>Rappels planifiés</sub>
    </td>
    <td align="center" valign="top" width="20%">
      <img src="assets/browser_sandbox.jpg" alt="Vérification de disponibilité d'un produit dans un navigateur" width="200" />
      <br /><sub>Sandbox navigateur</sub>
    </td>
  </tr>
</table>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/detail.png" alt="Trace d'exécution admin avec appels d'outils" width="320" />
      <br /><sub>Trace d'exécution</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/audit.png" alt="Journal d'audit de sécurité admin" width="320" />
      <br /><sub>Audit de sécurité</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/policy.png" alt="Paramètres de politique de risque par utilisateur" width="320" />
      <br /><sub>Politiques de risque</sub>
    </td>
  </tr>
</table>

---

## Guide d'auto-hébergement

Yuki propose deux modes de déploiement. Le déploiement de base ne nécessite aucune infrastructure de sandbox ; les espaces de travail cloud sont facultatifs.

| Mode | Ce que vous obtenez | Prérequis supplémentaires |
| :--- | :--- | :--- |
| **Core** | Discussion continue, mémoire vivante, partage proactif, tâches planifiées, recherche web, outils MCP personnels | Aucun |
| **Core + espaces de travail cloud** | Tout ce qui précède, plus les outils shell/fichiers et un navigateur dans un bureau E2B isolé avec sauvegarde chiffrée | Une clé API E2B Cloud ; RustFS pour les sauvegardes ; `YUKI_MASTER_KEY` ; proxy SOCKS5 Xray public (facultatif) |

### 1. Configurer l'environnement

```bash
cp .env.example .env
```

Avant d'exposer Yuki au-delà de `localhost`, mettez à jour ces valeurs dans `.env` :
- `JWT_SECRET` et `ENCRYPTION_KEY` (secrets aléatoires robustes ; `ENCRYPTION_KEY` doit contenir au moins 64 caractères hexadécimaux)
- `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD`
- `RUSTFS_PUBLIC_ENDPOINT` (point d'accès public au stockage objet pour les URL médias signées)
- `CORS_ALLOWED_ORIGINS` (les origines de votre console d'administration / Web)

Les clés LLM (compatibles OpenAI) et de recherche web (Tavily) sont facultatives dans `.env` — vous pouvez les configurer et les tester directement depuis la console d'administration dans la section **Providers**.

### 2. Démarrer l'infrastructure et le backend

```bash
docker compose --profile app up -d
```

Cette commande démarre les services partagés, télécharge les images préconstruites du backend et de la console d'administration depuis GHCR et exécute la migration unique. `yuki-migrate` crée le compte administrateur initial puis se termine ; les autres services démarrent ensuite. La console d'administration est accessible sur `http://localhost:3000`. Tous les conteneurs applicatifs utilisent le réseau hôte (Linux), de sorte que les URL `localhost` dans `.env` continuent de fonctionner.

Pour construire les images depuis les sources au lieu de les télécharger :

```bash
for service in migrate api worker; do
  docker build -f backend/Dockerfile --build-arg SERVICE=$service \
    -t ghcr.io/aspirinmx/yuki-$service:latest ./backend
done
docker build -t ghcr.io/aspirinmx/yuki-admin:latest ./frontend/admin
docker compose --profile app up -d
```

Définissez `YUKI_IMAGE_PREFIX` et `YUKI_IMAGE_TAG` dans `.env` si vous publiez les images sous votre propre espace de noms.

Pour exécuter les services Go directement plutôt que dans des conteneurs, démarrez uniquement l'infrastructure puis lancez-les depuis les sources :

```bash
docker compose up -d

go -C backend run ./cmd/migrate
go -C backend run ./cmd/api        # HTTP API & WebSocket (:8080)
go -C backend run ./cmd/worker     # Agent loop, schedules, L3 summary, ES indexer & RustFS audit archiver
```

`worker` héberge la file d'agents Temporal (`yuki-agent-queue`) ainsi que les pools de workers PostgreSQL en arrière-plan pour la synthèse d'époques L3, l'indexation mémoire Elasticsearch et l'archivage d'audit RustFS dans un seul processus. Utilisez `go -C backend run ./cmd/worker --reindex` pour reconstruire Elasticsearch à partir de PostgreSQL, ou `--retry-failed-outbox` pour relancer les entrées en échec mises en attente dans l'outbox.

### 3. Console d'administration

La console d'administration est déjà en cours d'exécution sur `http://localhost:3000`. Connectez-vous avec votre compte administrateur initial pour configurer les fournisseurs de modèles et attribuer des crédits, puis placez l'API derrière un reverse proxy HTTPS (par ex. `https://yuki-api.example.com`) avec la prise en charge de l'upgrade WebSocket activée.

Pour la développer ou l'exécuter en dehors de Compose :

```bash
cp frontend/admin/.env.example frontend/admin/.env.local
pnpm --dir frontend/admin install
pnpm --dir frontend/admin build
pnpm --dir frontend/admin start
```

### 4. Connecter l'application mobile (changer d'URL dans l'app ou compiler votre propre APK)

Par défaut, l'application pointe vers **`https://yuki-api.pagefault.app`**. Pour les instances auto-hébergées, choisissez l'une des deux options suivantes :

#### Option A : Pointer l'application précompilée vers votre serveur (recommandé)
1. Téléchargez et installez l'APK Android depuis [Releases](https://github.com/AspirinMX/yuki/releases) ou les artefacts GitHub Actions.
2. Sur l'**écran de connexion**, appuyez sur le menu `•••` en haut à droite → **Adresse du serveur (Server Address)**.
3. Saisissez l'URL de votre backend (par ex. `https://yuki-api.example.com`), appuyez sur **Tester la connexion** pour vérifier la latence, puis sur **Enregistrer** (vous pouvez rétablir l'adresse par défaut à tout moment).

#### Option B : Compiler vous-même un APK personnalisé
- **En local** :

  Vous devez installer Android Studio, ou le SDK Android et le NDK Android.

  ```bash
  cp frontend/app/.env.example frontend/app/.env.local
  # Optionally set EXPO_PUBLIC_API_URL=https://yuki-api.example.com in .env.local
  pnpm --dir frontend/app install
  pnpm --dir frontend/app android
  ```

### 5. Activer les espaces de travail cloud (facultatif)

Ignorez cette section pour un déploiement Core uniquement. Sans E2B, les assistants continuent de discuter, mémoriser, partager, planifier des tâches, effectuer des recherches web et appeler des outils MCP ; ils ne peuvent simplement pas utiliser les outils shell, fichiers ou navigateur.

#### 5.1 Construire le modèle de bureau E2B

```bash
cd sandbox/e2b
E2B_API_KEY=<your-e2b-key> ./build.sh
```

Le modèle inclut Ubuntu 24.04 + XFCE + Google Chrome stable + X11VNC/noVNC + LibreOffice + fcitx5. Il est construit sous le nom `yuki-desktop-v1` avec 2 vCPU, 4 Go de RAM et une mise en pause automatique après 15 minutes d'inactivité.

#### 5.2 Configurer le backend

```env
E2B_API_KEY=<your-e2b-key>
E2B_TEMPLATE_ID=yuki-desktop-v1
DESKTOP_PUBLIC_URL=https://yuki-api.example.com
DESKTOP_MAX_RUNTIME=15m
YUKI_MASTER_KEY=<32-byte-base64>
RUSTFS_ENDPOINT=http://rustfs:9000
RUSTFS_BUCKET=yuki-media
```

`YUKI_MASTER_KEY` chiffre la clé DEK de sauvegarde de chaque utilisateur. Les opérations de pause et de destruction créent des instantanés restic vérifiés dans `RUSTFS_BUCKET/desktop-backups` ; conservez cette clé maître inchangée, sinon les anciennes sauvegardes deviendront illisibles.

Pour l'audit du trafic sortant via Xray et le blocage dynamique, configurez une entrée publique SOCKS5 sur TLS et pointez E2B vers celle-ci :

```env
E2B_EGRESS_PROXY_ADDR=xray.example.com:1080
E2B_EGRESS_PROXY_USER=<user-id>
E2B_EGRESS_PROXY_PASS=<socks-password>
E2B_EGRESS_PROXY_TLS=true
E2B_EGRESS_PROXY_SERVER_NAME=xray.example.com
XRAY_API_ADDR=127.0.0.1:10085
```

`docker compose --profile app up -d` redémarre l'API et le worker avec la nouvelle configuration.

#### 5.3 Sandbox JavaScript légère (facultative)

Le service optionnel `yuki-js-worker` exécute des modules ES JavaScript dans des sous-processus Deno/V8 isolés sous le runtime hôte **gVisor `runsc`**. Installez une version épinglée de `runsc` et enregistrez-la auprès de Docker avant d'activer le profil `js` (`infra/gvisor/install-runsc.sh`). Utilisez `export default` pour le résultat JSON et `console.log` pour les journaux. Les primitives standard `import`, `await`, `crypto.subtle`, `TextEncoder` et `TextDecoder` sont disponibles, ainsi que `node:crypto`, `node:buffer`, `node:util`, `node:url` et `node:zlib`.

L'image embarque `lodash`, `date-fns`, `decimal.js`, `fast-xml-parser`, `papaparse`, `semver`, `smol-toml`, `yaml` et `zod`. Importez-les par nom de paquet. Le chargement des modules s'effectue hors ligne et les scripts n'ont aucun accès au réseau, aux fichiers hôtes, à l'environnement ou aux sous-processus.

```env
JS_WORKER_ADDR=127.0.0.1:8090
JS_WORKER_TOKEN=<shared-random-token>
AGENT_PTC_MODE=mixed
```

```bash
docker compose --profile js up -d yuki-js-worker
```

`run_code` n'est enregistré que lorsque `JS_WORKER_ADDR` est non vide. Le worker autorise par défaut quatre exécutions simultanées, un délai maximal de 30 secondes, 128 Kio de code et un tas V8 de 256 Mio par exécution. Construisez l'image du worker depuis les sources avec :

```bash
docker build -f backend/js-worker/Dockerfile -t <registry>/yuki-js-worker:v1 ./backend
```

Une fois le worker configuré, `AGENT_PTC_MODE=mixed` active à la fois les appels d'outils directs et les appels programmatiques depuis JavaScript. Définissez-le sur `only` pour router l'agent principal via `run_code` et son catalogue d'outils programmatiques, ou sur `off` pour réserver `run_code` aux calculs tout en conservant les appels directs. Appliquez les migrations de base de données et mettez à jour le worker JS avant d'activer le mode PTC.

Utilisez `await tools.schedule_list({})` ou `await tools.core_memory_read_all({})` depuis un script. Utilisez `Promise.all` pour les lectures indépendantes, `export default` pour le résultat renvoyé au modèle, et `await tools.send_message({ content })` pour envoyer un message à l'utilisateur.

Pour une compilation locale, exécutez `npm ci --ignore-scripts`, `npm run build` et `cargo test --locked` dans `backend/js-worker`. La compilation Rust nécessite CMake et libclang.

---

## Documentation

- [Guide de contribution](CONTRIBUTING.md)
- [Directives produit et design de l'application mobile](docs/app/design-and-guidelines.md)
- [Directives de la console d'administration](docs/admin/frontend-guidelines.md)
- [Spécification de l'API REST](docs/api/openapi.yaml) · [Protocole d'événements WebSocket](docs/api/ws-events.yaml)

---

## Liens partenaires

- [Linux.do](https://linux.do/)

---

## Contributeurs

[![Yuki contributors](https://contrib.rocks/image?repo=AspirinMX/Yuki)](https://github.com/AspirinMX/Yuki/graphs/contributors)

---

## Historique des étoiles

<a href="https://www.star-history.com/?repos=AspirinMX%2FYuki&amp;type=date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date&amp;theme=dark" />
    <img src="https://api.star-history.com/svg?repos=AspirinMX/Yuki&amp;type=Date" alt="Graphique de l'historique des étoiles GitHub de Yuki" />
  </picture>
</a>

---

## Licence

Licence MIT © 2026 **AspirinMX**. Voir [LICENSE](LICENSE) pour plus de détails.
