# syntax=docker/dockerfile:1.7

# ===== Stage 1: Install dependencies =====
FROM node:22-bookworm-slim AS deps
WORKDIR /app
RUN npm install --global pnpm@12.25.1
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile

# ===== Stage 2: Build the Next.js app =====
FROM node:22-bookworm-slim AS builder
WORKDIR /app
RUN npm install --global pnpm@12.25.1
COPY --from=deps /app/node_modules ./node_modules
COPY . .
ENV NEXT_TELEMETRY_DISABLED=1
RUN pnpm build

# ===== Stage 3: Minimal standalone runtime =====
FROM node:22-bookworm-slim AS runner
WORKDIR /app
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0

COPY --from=builder /app/public ./public
COPY --from=builder /app/.next/standalone ./
COPY --from=builder /app/.next/static ./.next/static

USER node
EXPOSE 3000
CMD ["node", "server.js"]
