# AGENTS.md

## Context Pointers

Load these documents when their trigger branch applies:

- **[CONTRIBUTING.md](CONTRIBUTING.md)** — read before participating in development or creating any git commit (required `docs/` reading, atomic per-feature commits, mandatory multiline commit messages).
- **[docs/backend-architecture.md](docs/backend-architecture.md)** — read before changing backend architecture, module boundaries, database schema, Agent Loop behavior, working memory, or OpenAI Responses API integration.
- **`docs/api/`** — read and keep in sync whenever REST endpoints (`openapi.yaml`) or client WebSocket events (`ws-events.yaml`) change. OpenAPI specs live under `docs/api/`, never under `backend/`.
- **`docs/{phase}/todo.md`** (`m0`, `m1`, `m2`, `m3`, `m4`, `phase2`) — read before every coding round on a phase and update both before and after coding.
- **[frontend/app/AGENTS.md](frontend/app/AGENTS.md)** & **[docs/app/design-and-guidelines.md](docs/app/design-and-guidelines.md)** — read before modifying the Expo client (Android-first Apple aesthetic: floating islands, liquid glass via shared `BlurTargetView`, Reanimated 4 jelly springs, Bento grids, and consumer-only Telegram + MCP + Schedules surface).
- **[frontend/admin/AGENTS.md](frontend/admin/AGENTS.md)** & **[docs/admin/frontend-guidelines.md](docs/admin/frontend-guidelines.md)** — read before modifying the Next.js admin console (Arco Design UI system, zero-code-leak copy rules, self-explanatory UI discipline, and structured settings/risk forms).

## Mandatory Round Workflow

Execute these three steps in order on every development round:

1. **Plan (before editing code)**
   - Read `CONTRIBUTING.md`, the relevant sections of `docs/backend-architecture.md`, and the active `docs/{phase}/todo.md`.
   - Record this round's plan under `docs/{phase}/todo.md` stating the exact features, modules, and files you will build or modify.
   - *Done when*: the new round entry and plan are written to `docs/{phase}/todo.md` before any source file is edited.
2. **Implement (while editing code)**
   - Respect the four-layer dependency direction in `backend/internal/`: `delivery → core ← adapter`, wired exclusively in `app`. Keep `core` free of infrastructure SDKs (`pgx`, `go-redis`, `gin`, `temporal-sdk`, `aws-sdk`).
   - Keep model context assembly/compaction inside `core/agent`; keep `core/memory/` strictly for persistent memory modules (`working`, and Phase 2 `episodic`/`archive`).
   - Enforce the platform invariants below.
3. **Record & Commit (after editing code)**
   - Run relevant build/test verification for every modified package.
   - Update the current round entry in `docs/{phase}/todo.md` with:
     - **本轮改动**：every file/module/behavior added or modified plus verification results.
     - **距离架构设计提案的差距**：every unimplemented requirement, temporary stub, or deviation compared against `docs/backend-architecture.md`.
   - Commit changes strictly following [CONTRIBUTING.md](CONTRIBUTING.md) (atomic per-feature commits with multiline `<type>(<scope>): <summary>` + detailed body paragraph).
   - *Done when*: tests pass, `docs/{phase}/todo.md` reflects both changes and remaining architectural gaps exhaustively, and commits conform to `CONTRIBUTING.md`.

## Platform Invariants (Override Training Defaults)

Follow these exact rules in backend code (`docs/backend-architecture.md` has full details):

1. **`gpt-6.2-astra` limits**: `272,000` max input tokens, `128,000` max output tokens; trigger self-sent synchronous Compact at **80%** (`217,600` tokens).
2. **Reasoning effort enum**: validate all OpenAI models against `none`, `low`, `medium`, `high`, `xhigh`, `max`.
3. **Multimodal inputs**: read images and files from RustFS and pass **Base64 Data URIs** (`data:<mime>;base64,...`) — pass raw Base64, never URLs.
4. **Upstream Responses API transport**: use standard **HTTP POST + SSE** (`stream: true`, `store: false`) with explicit `input` and `prompt_cache_key`. Implement compaction via a regular Responses request — never use OpenAI's compact endpoint, upstream WebSocket mode, or `previous_response_id`.
5. **Encrypted reasoning**: always send `include: ["reasoning.encrypted_content"]`, persist full `reasoning` items, and replay all `encrypted_content` verbatim even after switching models.
6. **User-facing messages**: send messages exclusively through the non-streaming atomic `send_message` tool (prompt the model to send multiple short human-like bubbles); treat raw model `output_text` as internal-only.
7. **Full persistence**: persist every `tool_calls` record and every `system_reminders` record as first-class rows in PostgreSQL alongside `context_items`.
8. **Loop budget & safety**: apply no hard per-turn step cap; inject a `<system-reminder>` warning after `500` steps and force-stop after the configured grace steps (`50` by default). Route high-risk tools through the Review Agent instead of human-in-the-loop approval.
9. **Working memory & access**: store working memory as sections + entries and broadcast only `rev` deltas in `<system-reminder>`. Gate multi-user registration via atomic invite codes (no billing ledger in V1; defer `episodic`/`archive` to Phase 2).
