<!-- BEGIN:nextjs-agent-rules -->

## This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->

## Yuki Admin Console Guidelines

Before modifying or adding any page, component, form, or copy in `frontend/admin/`, you MUST read **[docs/admin/frontend-guidelines.md](../../docs/admin/frontend-guidelines.md)** and enforce all mandatory rules:

- Use **Arco Design (`@arco-design/web-react`)** exclusively for the admin console UI (including `@arco-design/web-react/es/_util/react-19-adapter` for React 19 compatibility).
- Never leak backend implementation details, UUIDs, raw JSON editors, HTTP status codes, or untranslated enums into the default UI.
- Keep UI self-explanatory: do not add redundant explanatory paragraphs when the component label, control, unit, or status already communicates the meaning (except concise impact warnings for dangerous actions).
