# Multi-stage Dockerfile for the Tako console (Next.js)
FROM oven/bun:1.5.0-alpine AS deps

WORKDIR /app

COPY package.json bun.lock ./
RUN bun install --frozen-lockfile

FROM oven/bun:1.5.0-alpine AS builder

WORKDIR /app

COPY --from=deps /app/node_modules ./node_modules
COPY . .

ENV NEXT_TELEMETRY_DISABLED=1
RUN bun run build

FROM node:26.15.1-alpine3.25 AS node

# Only the Node binary: npm, yarn and the headers of the node image are not used at runtime.
# Keep this Alpine version the same as the one above, the binary links its libstdc++ and libatomic.
FROM alpine:3.25.1 AS runner

RUN apk add --no-cache libatomic libstdc++
COPY --from=node /usr/local/bin/node /usr/local/bin/node

WORKDIR /app

ENV NODE_ENV=production
ENV NEXT_TELEMETRY_DISABLED=1
ENV PORT=3000
ENV HOSTNAME=0.0.0.0

RUN addgroup -S nodejs && adduser -S nextjs -G nodejs

COPY --from=builder --chown=nextjs:nodejs /app/.next/standalone ./
COPY --from=builder --chown=nextjs:nodejs /app/.next/static ./.next/static
COPY --from=builder --chown=nextjs:nodejs /app/public ./public

USER nextjs

EXPOSE 3000

CMD ["node", "server.js"]
