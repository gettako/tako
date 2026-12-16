#!/usr/bin/env bash
# Temporary helper script for managing the local Incus Tako cluster
# Usage:
#   ./incus.sh [all|server|agent|status|logs|start|stop|reset]

set -euo pipefail

MASTER="tako-master"
WORKERS=("tako-worker-1" "tako-worker-2")
ALL_NODES=("$MASTER" "${WORKERS[@]}")

INCUS="incus"
if ! incus list >/dev/null 2>&1; then
  INCUS="sudo incus"
fi

ensure_iptables() {
  if command -v iptables >/dev/null 2>&1; then
    sudo iptables -C DOCKER-USER -i incusbr0 -j ACCEPT 2>/dev/null || \
      sudo iptables -I DOCKER-USER -i incusbr0 -j ACCEPT
    sudo iptables -C DOCKER-USER -o incusbr0 -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT 2>/dev/null || \
      sudo iptables -I DOCKER-USER -o incusbr0 -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
  fi
}

rebuild_node() {
  local node="$1"
  shift
  local services=("$@")
  echo "==> [$node] Rebuilding: ${services[*]}"
  $INCUS exec "$node" -- bash -c "cd /opt/tako && docker compose up -d --build ${services[*]}"
  echo "==> [$node] Done."
}

cmd="${1:-all}"
shift || true

case "$cmd" in
  server)
    rebuild_node "$MASTER" server
    ;;

  agent)
    pids=()
    for n in "${ALL_NODES[@]}"; do
      rebuild_node "$n" agent &
      pids+=($!)
    done
    for pid in "${pids[@]}"; do wait "$pid"; done
    ;;

  all)
    pids=()
    rebuild_node "$MASTER" server agent &
    pids+=($!)
    for w in "${WORKERS[@]}"; do
      rebuild_node "$w" agent &
      pids+=($!)
    done
    for pid in "${pids[@]}"; do wait "$pid"; done
    ;;

  status)
    $INCUS list -c ns4t
    for n in "${ALL_NODES[@]}"; do
      echo -e "\n=== $n ==="
      $INCUS exec "$n" -- bash -c "cd /opt/tako && docker compose ps" 2>/dev/null || echo "(not running)"
    done
    ;;

  logs)
    target="${1:-$MASTER}"
    $INCUS exec "$target" -- bash -c "cd /opt/tako && docker compose logs -f --tail=50"
    ;;

  start)
    ensure_iptables
    $INCUS start "${ALL_NODES[@]}"
    $INCUS list -c ns4
    ;;

  stop)
    $INCUS stop "${ALL_NODES[@]}"
    ;;

  reset)
    for n in "${ALL_NODES[@]}"; do
      echo "==> Restoring $n to snapshot clean-docker..."
      $INCUS snapshot restore "$n" clean-docker
    done
    ;;

  *)
    echo "Usage: $0 {all|server|agent|status|logs [node]|start|stop|reset}"
    exit 1
    ;;
esac
