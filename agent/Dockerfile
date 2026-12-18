# Multi-stage Dockerfile for Tako Agent Daemon
FROM golang:1.27-alpine AS builder

ENV GOTOOLCHAIN=auto

WORKDIR /src

RUN apk add --no-cache git ca-certificates tzdata

# Copy proto and go dependency files for caching
COPY api/proto/ /src/api/proto/
COPY agent/go.mod agent/go.sum* /src/agent/

ENV GOWORK=off
WORKDIR /src/agent
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

# Copy full agent source
COPY agent/ /src/agent/

ARG TAKO_COMMIT=""
ARG TAKO_CHANNEL="dev"
ARG TAKO_BUILD_TIME=""
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X gettako.dev/tako/agent/internal/buildinfo.Commit=${TAKO_COMMIT} -X gettako.dev/tako/agent/internal/buildinfo.Channel=${TAKO_CHANNEL} -X gettako.dev/tako/agent/internal/buildinfo.BuildTime=${TAKO_BUILD_TIME}" -o /bin/tako-agent ./cmd/agent

FROM alpine:3.20 AS runner

RUN apk add --no-cache ca-certificates tzdata curl docker-cli docker-cli-compose git

WORKDIR /app
COPY --from=builder /bin/tako-agent /app/tako-agent

RUN mkdir -p /data
VOLUME /data

ENV TAKO_SERVER_ADDR="tako-server:50051"
ENV TAKO_DATA_DIR="/data"
ENV TAKO_METRICS_INTERVAL="3s"

ENTRYPOINT ["/app/tako-agent"]
