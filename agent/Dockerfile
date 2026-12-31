# Multi-stage Dockerfile for Tako Agent Daemon
FROM golang:1.27.5-alpine3.25 AS builder

ENV GOTOOLCHAIN=local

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

FROM alpine:3.25.1 AS compose
RUN apk add --no-cache docker-cli-compose

FROM alpine:3.25.1 AS runner

RUN apk add --no-cache ca-certificates tzdata curl git openssh-client-default

# Compose runs on its own. The package would bring the Docker CLI along, which the agent
# does not need: it talks to the Docker socket itself.
COPY --from=compose /usr/libexec/docker/cli-plugins/docker-compose /usr/local/bin/docker-compose

WORKDIR /app
COPY --from=builder /bin/tako-agent /app/tako-agent

RUN mkdir -p /data
VOLUME /data

ENV TAKO_SERVER_ADDR="tako-server:50051"
ENV TAKO_DATA_DIR="/data"
ENV TAKO_METRICS_INTERVAL="3s"

ENTRYPOINT ["/app/tako-agent"]
