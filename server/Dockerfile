# Multi-stage Dockerfile for Tako Server Control Plane
FROM golang:1.27-alpine AS builder

ENV GOTOOLCHAIN=auto

WORKDIR /src

RUN apk add --no-cache git ca-certificates tzdata

# Copy proto and go dependency files for caching
COPY api/proto/ /src/api/proto/
COPY server/go.mod server/go.sum* /src/server/

ENV GOWORK=off
WORKDIR /src/server
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

# Copy full server source
COPY server/ /src/server/

ARG TAKO_COMMIT=""
ARG TAKO_CHANNEL="dev"
ARG TAKO_BUILD_TIME=""
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X gettako.dev/tako/internal/buildinfo.Commit=${TAKO_COMMIT} -X gettako.dev/tako/internal/buildinfo.Channel=${TAKO_CHANNEL} -X gettako.dev/tako/internal/buildinfo.BuildTime=${TAKO_BUILD_TIME}" -o /bin/tako-server ./cmd/server

FROM alpine:3.20 AS runner

RUN apk add --no-cache ca-certificates tzdata curl

WORKDIR /app
COPY --from=builder /bin/tako-server /app/tako-server

RUN mkdir -p /data
VOLUME /data

ENV TAKO_DB_PATH=/data/tako.db
ENV TAKO_HTTP_PORT=8080
ENV TAKO_GRPC_PORT=50051

EXPOSE 8080 50051

ENTRYPOINT ["/app/tako-server"]
