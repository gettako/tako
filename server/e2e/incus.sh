#!/usr/bin/env bash
# Run the e2e suite against the Incus cluster (tako-master) from the host.
# Usage: ADMIN_EMAIL=... ADMIN_PASSWORD=... AGENT_SECRET=... ./e2e/incus.sh [master-name]
set -euo pipefail
MASTER="${1:-tako-master}"
INCUS="incus"; incus list >/dev/null 2>&1 || INCUS="sudo -n incus"
IP="$($INCUS list "$MASTER" -c 4 -f csv | grep -oE '([0-9]{1,3}\.){3}[0-9]{1,3}' | head -1)"
[ -n "$IP" ] || { echo "cannot resolve IP of $MASTER" >&2; exit 1; }
: "${ADMIN_EMAIL:?set ADMIN_EMAIL}" "${ADMIN_PASSWORD:?set ADMIN_PASSWORD}" "${AGENT_SECRET:?set AGENT_SECRET}"
cd "$(dirname "$0")/.."
TAKO_E2E_BASE_URL="http://$IP:${TAKO_HTTP_PORT:-8080}" \
TAKO_E2E_GRPC_ADDR="$IP:${TAKO_GRPC_PORT:-50051}" \
TAKO_E2E_ADMIN_EMAIL="$ADMIN_EMAIL" TAKO_E2E_ADMIN_PASSWORD="$ADMIN_PASSWORD" \
TAKO_E2E_AGENT_SECRET="$AGENT_SECRET" \
  go test -tags e2e ./e2e/ -count=1 -v
