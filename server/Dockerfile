# Multi-stage Dockerfile for Tako Server Control Plane
FROM golang:1.27.5-alpine3.25 AS builder

ENV GOTOOLCHAIN=local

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
ARG TAKO_VERSION=""
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X gettako.dev/tako/internal/buildinfo.Commit=${TAKO_COMMIT} -X gettako.dev/tako/internal/buildinfo.Channel=${TAKO_CHANNEL} -X gettako.dev/tako/internal/buildinfo.BuildTime=${TAKO_BUILD_TIME} -X gettako.dev/tako/internal/buildinfo.Version=${TAKO_VERSION}" -o /bin/tako-server ./cmd/server

# Country and network (ASN) databases (DB-IP Lite, CC BY 4.0). Fetched while the
# image is built, never at runtime. The newest published month is used; if none
# can be fetched the image still builds and the feature reports itself as
# unavailable. Pass --build-arg GEOIP_MONTH=$(date +%Y-%m) to refresh the layer.
FROM alpine:3.25.1 AS geoip
ARG GEOIP_MONTH=""
RUN apk add --no-cache curl && mkdir -p /geoip && \
    now=$(date -u +%s) && \
    for db in country asn; do \
      for ts in "$now" "$((now - 2678400))" "$((now - 5356800))"; do \
        month=$(date -u -d "@$ts" +%Y-%m); \
        if curl -fsSL --retry 2 -o /tmp/db.gz "https://download.db-ip.com/free/dbip-${db}-lite-${month}.mmdb.gz" && gunzip -c /tmp/db.gz > "/geoip/${db}.mmdb"; then break; fi; \
        rm -f "/geoip/${db}.mmdb"; \
      done; \
    done; true

FROM alpine:3.25.1 AS runner

RUN apk add --no-cache ca-certificates tzdata curl

WORKDIR /app
COPY --from=builder /bin/tako-server /app/tako-server
COPY --from=geoip /geoip /app/geoip

RUN mkdir -p /data
VOLUME /data

ENV TAKO_DB_PATH=/data/tako.db
ENV TAKO_HTTP_PORT=8080
ENV TAKO_GRPC_PORT=50051

EXPOSE 8080 50051

ENTRYPOINT ["/app/tako-server"]
