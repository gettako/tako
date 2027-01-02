#!/usr/bin/env bash
# ==============================================================================
# Tako PaaS Universal Installer Script (stable images, or nightly from source)
# https://gettako.dev
#
# Usage:
#   Master Node:
#     curl -fsSL https://gettako.dev/install.sh | bash
#     # Or when running from a cloned repo:
#     ./install.sh
#
#   Channels (a node stays on the channel it was installed with):
#     stable (default)  pulls the published images of the latest release; --version vX.Y.Z pins one
#     --nightly         clones the repository, builds on the node and follows main
#     A checkout run as ./install.sh, or --branch, also installs nightly.
#
#   Worker Node:
#     curl -fsSL https://gettako.dev/install.sh | bash -s -- --agent --token <TOKEN> --ca-fingerprint <SHA256> --master <MASTER_IP:50051>
#
#   Let agents on other servers connect to an installed master:
#     curl -fsSL https://gettako.dev/install.sh | bash -s -- --expose-grpc
#
#   Uninstall (master or worker, auto-detected; keeps data unless --purge):
#     curl -fsSL https://gettako.dev/install.sh | bash -s -- --uninstall [--purge] [--yes] [--dry-run]
# ==============================================================================

set -euo pipefail

# Color styling
BOLD='\033[1m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
YELLOW='\033[0;33m'
CYAN='\033[0;36m'
RED='\033[0;31m'
NC='\033[0m' # No Color

normalize_bind_spec() {
  local val="$1"
  local def_port="$2"
  if [[ "$val" != *:* ]]; then
    echo "${val}:${def_port}"
  else
    echo "$val"
  fi
}

extract_bind_port() {
  local spec="$1"
  local def_port="$2"
  if [[ "$spec" == *:* ]]; then
    echo "${spec##*:}"
  else
    echo "$def_port"
  fi
}

check_port_listener() {
  local port="$1"
  local match=""
  if command -v ss &>/dev/null; then
    match="$(ss -tlnp "sport = :${port}" 2>/dev/null | awk 'NR>1 && NF>0')"
  elif command -v lsof &>/dev/null; then
    match="$(lsof -nP -iTCP:"${port}" -sTCP:LISTEN 2>/dev/null | awk 'NR>1 && NF>0')"
  elif command -v netstat &>/dev/null; then
    match="$(netstat -tlnp 2>/dev/null | awk -v p=":${port}" 'NR>2 && $4 ~ p"$"')"
  fi
  printf '%s' "$match"
}

# True when the Traefik that Tako runs on this worker has the port: enrolling it again keeps that
# container. Not on a master, where the worker install would replace the compose file of the master.
own_traefik_has_port() {
  [[ "${IS_AGENT:-0}" == "1" ]] || return 1
  ! docker inspect tako-server &>/dev/null || return 1
  [[ "$(docker port tako-traefik 2>/dev/null)"$'\n' == *":$1"$'\n'* ]]
}

preflight_port_check() {
  local conflicts=0
  local port listener
  for port in "$@"; do
    [[ -z "$port" ]] && continue
    listener="$(check_port_listener "$port")"
    if [[ -n "$listener" ]] && ! own_traefik_has_port "$port"; then
      if [[ $conflicts -eq 0 ]]; then
        echo -e "${RED}[ERROR] Preflight port check failed. Required ports are already in use:${NC}" >&2
      fi
      conflicts=$((conflicts + 1))
      echo -e "${RED}  - Port ${port} is already in use by:${NC}" >&2
      while IFS= read -r line; do
        echo "      ${line}" >&2
      done <<<"$listener"
    fi
  done

  if [[ $conflicts -gt 0 ]]; then
    if [[ "${IS_AGENT:-0}" == "1" ]]; then
      echo -e "${YELLOW}Another proxy owns these ports. To join this host as a worker without Traefik, re-run with --no-traefik.${NC}" >&2
      echo -e "${YELLOW}The node enrolls and deploys normally; domains and HTTPS are not routed on it until you enable Traefik (install.sh --enable-traefik).${NC}" >&2
    else
      echo -e "${YELLOW}Stop the conflicting service(s) above before installing Tako, or set TAKO_SKIP_PORT_CHECK=1 (--skip-port-check) if upgrading an existing Tako installation.${NC}" >&2
    fi
    return 1
  fi
  return 0
}

# A worker that cannot open the gRPC port of the master never enrolls, so say why before anything starts.
check_master_reachable() {
  local spec="${1#*://}" host port
  spec="${spec%%/*}"
  port="$(extract_bind_port "$spec" 50051)"
  host="${spec%:"$port"}"
  host="${host#[}"
  host="${host%]}"
  # shellcheck disable=SC2016
  if timeout 5 bash -c 'exec 3<>"/dev/tcp/$1/$2"' _ "$host" "$port" 2>/dev/null; then
    return 0
  fi
  echo -e "${RED}[ERROR] This server cannot connect to the master on ${host}:${port}.${NC}" >&2
  echo "A master accepts connections only from itself until you open that port. On the master, run:" >&2
  echo "  curl -fsSL https://gettako.dev/install.sh | sudo bash -s -- --expose-grpc" >&2
  echo "If the provider of the master has a firewall, allow ${port}/tcp there. Then run this command again." >&2
  return 1
}

# The compose file of an install in $1. One that is there keeps its name. The agents of releases up to
# v0.8 know only docker-compose.yml.
compose_file() {
  if [[ ! -f "$1/compose.yaml" ]] && { [[ -f "$1/docker-compose.yml" ]] ||
    [[ "${CHANNEL:-}" == "stable" && "${TAKO_VERSION_TAG:-}" =~ ^v0\.[0-8]\. ]]; }; then
    printf '%s/docker-compose.yml' "$1"
  else
    printf '%s/compose.yaml' "$1"
  fi
}

# Changes the address of the gRPC port in the compose file and the .env of an installed master.
set_grpc_bind() {
  local dir="$1" bind="$2" compose
  compose="$(compose_file "$dir")"
  sed "s|^\( *- \"\).*:50051\"\$|\1${bind}:50051\"|" "$compose" | write_private "$compose"
  {
    grep -v '^TAKO_GRPC_BIND=' "${dir}/.env" || true
    env_line TAKO_GRPC_BIND "$bind"
  } | write_private "${dir}/.env"
}

# Traefik service of a worker compose file (indented for the top-level services: map).
traefik_service_block() {
  cat <<'EOF'
  traefik:
    image: traefik:v3.8.3
    container_name: tako-traefik
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - /etc/tako/traefik/traefik.yml:/etc/traefik/traefik.yml:ro
      - /etc/tako/traefik/dynamic:/etc/traefik/dynamic
      - /etc/tako/traefik/acme.json:/acme.json
    environment:
      - TAKO_ACME_EMAIL=${TAKO_ACME_EMAIL:-admin@gettako.dev}
      - TRAEFIK_CERTIFICATESRESOLVERS_LETSENCRYPT_ACME_EMAIL=${TAKO_ACME_EMAIL:-admin@gettako.dev}
    networks:
      - tako-network
EOF
}

# Turns a --no-traefik worker compose file into one with Traefik, keeping the agent service as is.
add_traefik_to_compose() {
  local compose="$1" block
  block="$(traefik_service_block)"
  awk -v blk="$block" '{ print } /^services:/ && !done { print blk; done = 1 }' "$compose" | sed '/TAKO_INGRESS=disabled/d' >"${compose}.new" &&
    mv "${compose}.new" "$compose"
}

# Writes the console route file Traefik mounts. The server fills in the router once a console domain is
# set, so a file that is already there may hold that domain and is kept.
write_console_route() {
  [[ -f "$1" ]] && return 0
  cat <<'EOF' >"$1"
http:
  services:
    tako-console:
      loadBalancer:
        servers:
          - url: "http://tako-console:3000"
EOF
}

# Prints how to open the console. Traefik answers 404 on the bare IP, so a loopback bind needs a tunnel.
print_console_address() {
  local ip="$1" bind="$2" port="${2##*:}"
  case "$bind" in
  127.* | localhost:* | "[::1]:"*)
    echo -e "Console Dashboard : ${BOLD}http://localhost:${port}${NC}, through an SSH tunnel from your computer:"
    echo -e "                    ${BOLD}ssh -L ${port}:${bind} ${SUDO_USER:-root}@${ip}${NC}"
    echo -e "                    To open it without the tunnel, set a domain in Settings > Cluster Domain."
    ;;
  0.0.0.0:* | "[::]:"*)
    echo -e "Console Dashboard : ${BOLD}http://${ip}:${port}${NC}"
    ;;
  *)
    echo -e "Console Dashboard : ${BOLD}http://${bind}${NC}"
    ;;
  esac
}

# Waits for tako-traefik to stay up; Traefik that cannot bind 80/443 restarts forever.
verify_traefik_running() {
  local i state
  for i in 1 2 3; do
    sleep 3
    state="$(docker inspect -f '{{.State.Status}}' tako-traefik 2>/dev/null || echo missing)"
    [[ "$state" == "running" ]] || break
  done
  if [[ "$state" != "running" ]]; then
    echo -e "${RED}[ERROR] tako-traefik is ${state}; this node has no working ingress.${NC}" >&2
    docker logs --tail 15 tako-traefik 2>&1 | sed 's/^/    /' >&2 || true
    return 1
  fi
}

# Writes the compose file of a worker. Without Traefik (NO_TRAEFIK=1) the agent reports ingress as disabled.
write_agent_compose() {
  local out="$1" traefik_block="" ingress_env=""
  if [[ "${NO_TRAEFIK:-0}" == "1" ]]; then
    ingress_env="      - TAKO_INGRESS=disabled"
  else
    traefik_block="$(traefik_service_block)"
  fi
  write_private "$out" <<EOF
services:
${traefik_block}

  agent:
$(tako_image_lines agent agent/Dockerfile "${TAKO_SRC_DIR:-}")
    container_name: tako-agent
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    stop_grace_period: 6m
    restart: unless-stopped
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /etc/os-release:/etc/os-release:ro
      - /etc/tako/traefik/dynamic:/etc/tako/traefik/dynamic
      - ./data/agent:/data
      - /proc/sysrq-trigger:/host-sysrq-trigger
    environment:
      - TAKO_SERVER_ADDR=\${TAKO_SERVER_ADDR:-\${TAKO_MASTER_URL:-${MASTER_URL}}}
      - TAKO_MASTER_URL=\${TAKO_MASTER_URL:-\${TAKO_SERVER_ADDR:-${MASTER_URL}}}
      - TAKO_ENROLL_TOKEN=\${TAKO_ENROLL_TOKEN:-\${TAKO_AGENT_TOKEN:-}}
      - TAKO_CA_FINGERPRINT=\${TAKO_CA_FINGERPRINT:-${CA_FINGERPRINT}}
      - TAKO_NODE_NAME=\${TAKO_NODE_NAME:-${NODE_NAME}}
      - TAKO_NODE_ROLE=\${TAKO_NODE_ROLE:-worker}
      - TAKO_PUBLIC_IP=\${TAKO_PUBLIC_IP:-${NODE_IP}}
      - TAKO_IP_ADDRESS=\${TAKO_IP_ADDRESS:-\${TAKO_PRIVATE_IP:-${NODE_PRIVATE_IP}}}
      - TAKO_STATE_FILE=/data/agent.json
      - TAKO_METRICS_INTERVAL=\${TAKO_METRICS_INTERVAL:-3s}
      - TAKO_TRAEFIK_DYNAMIC_DIR=/etc/tako/traefik/dynamic
${ingress_env}
    networks:
      - tako-network

networks:
  tako-network:
    external: true
EOF
}

# ==============================================================================
# Channels. stable pulls the images published for a release tag; nightly builds the
# repository on the node. CHANNEL is resolved from the flags and the recorded state;
# a caller that has not resolved it gets the source build.
# ==============================================================================
TAKO_IMAGE_PREFIX="${TAKO_IMAGE_PREFIX:-ghcr.io/gettako/tako}"
TAKO_RELEASES_API="${TAKO_RELEASES_API:-https://api.github.com/repos/gettako/tako/releases?per_page=5}"
TAKO_NIGHTLY_API="${TAKO_NIGHTLY_API:-https://api.github.com/repos/gettako/tako/actions/workflows/nightly.yml/runs?branch=main&status=success&per_page=1}"

# The image or build lines of one Tako service in a compose file.
tako_image_lines() {
  local name="$1" dockerfile="$2" context="$3"
  if [[ "${CHANNEL:-nightly}" == "stable" ]]; then
    printf '    image: %s-%s:%s\n' "$TAKO_IMAGE_PREFIX" "$name" "$TAKO_VERSION_TAG"
  else
    printf '    build:\n      context: %s\n      dockerfile: %s\n    image: tako-%s:local\n' "$context" "$dockerfile" "$name"
  fi
}

# The newest release tag in a GitHub releases listing on stdin, pre-releases included.
first_release_tag() {
  grep -o '"tag_name": *"v[0-9][^"]*"' | head -n 1 | sed 's/.*"\(v[^"]*\)"/\1/'
}

valid_version_tag() {
  [[ "$1" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]
}

# The channel this directory was installed with: the state file, else nightly for an
# install that predates it and has a source checkout, else nothing.
recorded_channel() {
  local dir="$1"
  if [[ -f "${dir}/channel" ]]; then
    sed -n 's/^channel=//p' "${dir}/channel" | head -n 1
  elif [[ -d "${dir}/src/.git" ]]; then
    echo nightly
  fi
}

# Gets the images of the given services: pulled at the release tag on stable, and at the commit of
# the checkout on nightly, which is built when it has no images. A failed pull stops the install; it never falls back to a source build.
fetch_tako_images() {
  if [[ "$CHANNEL" == "stable" ]]; then
    local svc
    echo -e "\n${YELLOW}Pulling Tako ${TAKO_VERSION_TAG} images...${NC}"
    for svc in "$@"; do
      if ! docker pull "${TAKO_IMAGE_PREFIX}-${svc}:${TAKO_VERSION_TAG}"; then
        echo -e "${RED}[ERROR] Could not pull ${TAKO_IMAGE_PREFIX}-${svc}:${TAKO_VERSION_TAG}.${NC}" >&2
        echo "The release may not have images yet, or GHCR is unreachable. Try again later, pin another release with --version, or install from source with --nightly." >&2
        exit 1
      fi
    done
    record_channel "$TAKO_DIR" stable "$TAKO_VERSION_TAG"
  else
    local commit
    commit="$(git -C "${TAKO_SRC_DIR}" rev-parse HEAD 2>/dev/null || true)"
    if pull_nightly_images "$commit" "$@"; then
      record_channel "$TAKO_DIR" nightly
      return
    fi
    echo -e "\n${YELLOW}Building Tako containers from source code...${NC}"
    (cd "${TAKO_DIR}" && docker compose build --build-arg "TAKO_COMMIT=${commit}" --build-arg "TAKO_CHANNEL=nightly" --build-arg "TAKO_BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)")
    record_channel "$TAKO_DIR" nightly
  fi
}

# Gets the images that were built for a commit, under the names of the compose file. It fails when
# there are none, or when the checkout has changes of its own.
pull_nightly_images() {
  local commit="$1" svc
  shift
  [[ -n "$commit" && -z "$(git -C "$TAKO_SRC_DIR" status --porcelain 2>/dev/null)" ]] || return 1
  echo -e "\n${YELLOW}Pulling Tako nightly images...${NC}"
  for svc in "$@"; do
    docker pull "${TAKO_IMAGE_PREFIX}-${svc}:nightly-${commit}" || return 1
  done
  for svc in "$@"; do
    docker tag "${TAKO_IMAGE_PREFIX}-${svc}:nightly-${commit}" "tako-${svc}:local" || return 1
    docker image rm "${TAKO_IMAGE_PREFIX}-${svc}:nightly-${commit}" >/dev/null || true
  done
}

# The commit in a GitHub listing of workflow runs on stdin.
first_head_sha() {
  grep -oE '"head_sha": *"[0-9a-f]{40}"' | head -n 1 | grep -oE '[0-9a-f]{40}'
}

record_channel() {
  local dir="$1" channel="$2" version="${3:-}"
  {
    echo "channel=${channel}"
    [[ -z "$version" ]] || echo "version=${version}"
  } >"${dir}/channel"
}

# ==============================================================================
# Uninstaller (install.sh --uninstall [--purge] [--yes] [--dry-run])
# Works for master and worker. Default keeps data so a reinstall restores the node;
# --purge removes everything, including the database and CA on a master.
# ==============================================================================
TAKO_CLI_PATH="${TAKO_CLI_PATH:-/usr/local/bin/tako}"
TAKO_CLI_MARK="# managed by the Tako installer"

# Installs `tako`, a thin wrapper that runs tako-server's subcommands inside the master container.
install_tako_cli() {
  cat >"$TAKO_CLI_PATH" <<'CLI'
#!/usr/bin/env bash
# managed by the Tako installer
exec docker exec -it tako-server /app/tako-server "$@"
CLI
  chmod 755 "$TAKO_CLI_PATH"
}

UNINSTALL=0
PURGE=0
ASSUME_YES=0
DRY_RUN=0
TAKO_TRAEFIK_ROOT="${TAKO_TRAEFIK_ROOT:-/etc/tako/traefik}"
TAKO_CONTAINERS=(tako-server tako-console tako-agent tako-traefik tako-fugu tako-fugu-next tako-fugu-crowdsec tako-fugu-crowdsec-next tako-fugu-crowdsec-former tako-pro)

uninstall_run() {
  if [[ "$DRY_RUN" == "1" ]]; then
    echo "  [dry-run] $*"
    return 0
  fi
  "$@"
}

# Refuse to rm -rf anything that does not look like a Tako directory.
safe_rm_dir() {
  local dir="${1%/}"
  if [[ -z "$dir" || "$dir" != /* || "$(awk -F/ '{print NF-1}' <<<"$dir")" -lt 2 || "$dir" != *tako* ]]; then
    echo -e "${RED}[ERROR] Refusing to delete suspicious path: '${1}'${NC}" >&2
    return 1
  fi
  uninstall_run rm -rf -- "$dir"
}

detect_install_mode() {
  local compose
  compose="$(compose_file "$TAKO_DIR")"
  if [[ -f "$compose" ]] && grep -q 'container_name: tako-server' "$compose"; then
    echo master
    return
  fi
  if [[ -f "$compose" ]] && grep -q 'container_name: tako-agent' "$compose"; then
    echo worker
    return
  fi
  local names
  names="$(docker ps -a --format '{{.Names}}' 2>/dev/null || true)"
  if grep -qx 'tako-server' <<<"$names"; then
    echo master
    return
  fi
  if grep -qx 'tako-agent' <<<"$names"; then
    echo worker
    return
  fi
  echo none
}

# Containers created by deployments (labelled by the agent, or named tako-app-*).
list_app_containers() {
  {
    docker ps -a --filter 'label=tako.service.id' --format '{{.Names}}' 2>/dev/null || true
    docker ps -a --filter 'name=^tako-app-' --format '{{.Names}}' 2>/dev/null || true
  } | awk 'NF' | sort -u
}

# Named volumes mounted by the given containers (only these are ever purged).
list_app_volumes() {
  local c
  for c in "$@"; do
    docker inspect -f '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{"\n"}}{{end}}{{end}}' "$c" 2>/dev/null || true
  done | awk 'NF' | sort -u
}

# The images that Tako publishes, under the names of both channels. One that was downloaded by its
# digest has no tag, and Docker shows it only with -a.
list_tako_images() {
  local ref digest name
  while IFS= read -r ref; do
    digest="${ref##*@}"
    ref="${ref%@*}"
    name="${ref%:*}"
    case "$name" in
      tako-server | tako-console | tako-agent | tako-fugu) ;;
      "${TAKO_IMAGE_PREFIX}"-server | "${TAKO_IMAGE_PREFIX}"-console | "${TAKO_IMAGE_PREFIX}"-agent) ;;
      "${TAKO_IMAGE_PREFIX}"-pro | "${TAKO_IMAGE_PREFIX%/*}"/fugu) ;;
      *) continue ;;
    esac
    if [[ "$ref" != *":<none>" ]]; then
      echo "$ref"
    elif [[ "$digest" != "<none>" ]]; then
      echo "${name}@${digest}"
    fi
  done < <(docker image ls -a --digests --format '{{.Repository}}:{{.Tag}}@{{.Digest}}' 2>/dev/null || true)
}

confirm_uninstall() {
  [[ "$ASSUME_YES" == "1" || "$DRY_RUN" == "1" ]] && return 0
  local want="uninstall" answer=""
  [[ "$PURGE" == "1" ]] && want="delete all data"
  if ! { : </dev/tty; } 2>/dev/null; then
    echo -e "${RED}[ERROR] No terminal to confirm on. Re-run with --yes to proceed non-interactively.${NC}" >&2
    return 1
  fi
  echo -ne "Type ${BOLD}${want}${NC} to continue: " >/dev/tty
  read -r answer </dev/tty || true
  if [[ "$answer" != "$want" ]]; then
    echo "Aborted. Nothing was changed."
    return 1
  fi
}

tako_uninstall() {
  local mode
  mode="$(detect_install_mode)"
  if [[ "$mode" == "none" ]]; then
    echo -e "${GREEN}No Tako installation found (looked in ${TAKO_DIR} and Docker). Nothing to do.${NC}"
    return 0
  fi

  local -a apps=() volumes=() present=() images=()
  local c
  while IFS= read -r c; do [[ -n "$c" ]] && apps+=("$c"); done < <(list_app_containers)
  for c in "${TAKO_CONTAINERS[@]}"; do
    docker inspect "$c" >/dev/null 2>&1 && present+=("$c")
  done
  while IFS= read -r c; do [[ -n "$c" ]] && images+=("$c"); done < <(list_tako_images)
  if [[ "$PURGE" == "1" && ${#apps[@]} -gt 0 ]]; then
    while IFS= read -r c; do [[ -n "$c" ]] && volumes+=("$c"); done < <(list_app_volumes "${apps[@]}")
  fi

  echo -e "${BOLD}Tako ${mode} uninstall${NC}$([[ "$DRY_RUN" == "1" ]] && echo ' (dry run)')"
  echo "  Will remove:"
  echo "    - Tako containers: ${present[*]:-none running}"
  echo "    - Deployed service containers: ${#apps[@]}${apps[*]:+ (${apps[*]})}"
  echo "    - Tako images: ${images[*]:-none}"
  echo "    - Network tako-network, generated Traefik routes, ${TAKO_DIR}/src and compose file"
  if [[ "$PURGE" == "1" ]]; then
    echo -e "    - ${RED}PURGE:${NC} ${TAKO_DIR} (config, secrets$([[ "$mode" == "master" ]] && echo ', database and CA')), ${TAKO_TRAEFIK_ROOT} (incl. TLS certs), ${#volumes[@]} service volume(s)${volumes[*]:+ (${volumes[*]})}"
  else
    echo "  Will keep (re-run without --purge restores this node on reinstall):"
    echo "    - ${TAKO_DIR}/data and ${TAKO_DIR}/.env, TLS certs in ${TAKO_TRAEFIK_ROOT}/acme.json, service volumes"
  fi
  if [[ "$mode" == "master" ]]; then
    echo -e "  ${YELLOW}Workers enrolled to this master keep running but can no longer connect.${NC}"
    echo -e "  ${YELLOW}Remove them from the console first (Nodes > Remove node) or run this uninstaller on each worker.${NC}"
    [[ "$PURGE" == "1" ]] && echo -e "  ${YELLOW}Consider a snapshot backup first: the database and CA cannot be recovered after --purge.${NC}"
  fi

  confirm_uninstall || return 1

  echo "Removing deployed service containers..."
  for c in "${apps[@]}"; do
    uninstall_run docker rm -f "$c" >/dev/null || echo -e "${YELLOW}  warning: could not remove ${c}${NC}"
  done

  echo "Stopping Tako..."
  local compose
  compose="$(compose_file "$TAKO_DIR")"
  if [[ -f "$compose" ]]; then
    uninstall_run docker compose -f "$compose" --project-directory "${TAKO_DIR}" down --remove-orphans || true
  fi
  for c in "${present[@]}"; do
    uninstall_run docker rm -f -v "$c" >/dev/null 2>&1 || true
  done
  uninstall_run docker network rm tako-network >/dev/null 2>&1 || true
  for c in "${images[@]}"; do
    uninstall_run docker rmi -f "$c" >/dev/null || echo -e "${YELLOW}  warning: could not remove image ${c}${NC}"
  done

  # Derived state: routes point at containers that no longer exist.
  if [[ -d "${TAKO_TRAEFIK_ROOT}/dynamic" ]]; then
    uninstall_run find "${TAKO_TRAEFIK_ROOT}/dynamic" -mindepth 1 -delete
  fi
  uninstall_run rm -f -- "${TAKO_TRAEFIK_ROOT}/tako.yml"

  if [[ "$PURGE" == "1" ]]; then
    uninstall_run docker volume rm -f tako-fugu-policy tako-fugu-crowdsec tako-pro >/dev/null 2>&1 || true
    for c in "${volumes[@]}"; do
      uninstall_run docker volume rm -f "$c" >/dev/null 2>&1 || echo -e "${YELLOW}  warning: could not remove volume ${c}${NC}"
    done
    safe_rm_dir "$TAKO_TRAEFIK_ROOT"
    safe_rm_dir "$TAKO_DIR"
    [[ "$DRY_RUN" == "1" ]] || rmdir /etc/tako 2>/dev/null || true
  else
    safe_rm_dir "${TAKO_DIR}/src"
    uninstall_run rm -f -- "$compose"
  fi

  if [[ "$mode" == "master" ]] && grep -qs "$TAKO_CLI_MARK" "$TAKO_CLI_PATH" 2>/dev/null; then
    uninstall_run rm -f -- "$TAKO_CLI_PATH"
  fi

  echo -e "${GREEN}${BOLD}✓ Tako ${mode} uninstalled.${NC}"
  if [[ "$mode" == "worker" ]]; then
    echo "The node still appears offline in the console; remove it there (Nodes > Remove node)."
  fi
  [[ "$PURGE" == "1" ]] || echo "Data kept in ${TAKO_DIR}. Re-run the installer to bring this node back, or add --purge to delete it."
}

# Interactive Helpers
# True when a terminal can really be opened. [[ -c /dev/tty ]] is true without one (curl | bash
# from cron, CI or ssh without -t), and opening it then fails.
have_tty() { { : </dev/tty; } 2>/dev/null; }

prompt_input() {
  local prompt_text="$1"
  local default_val="$2"
  local var_name="$3"
  local input=""

  if have_tty; then
    echo -en "${BOLD}${prompt_text} [${default_val}]: ${NC}" >/dev/tty
    read -r input </dev/tty || true
  fi

  if [[ -z "$input" ]]; then
    input="$default_val"
  fi
  printf -v "$var_name" '%s' "$input"
}

prompt_secret() {
  local prompt_text="$1"
  local default_val="$2"
  local var_name="$3"
  local input=""

  if have_tty; then
    echo -en "${BOLD}${prompt_text}: ${NC}" >/dev/tty
    IFS= read -rs input </dev/tty || true
    echo "" >/dev/tty
  fi

  if [[ -z "$input" ]]; then
    input="$default_val"
  fi
  printf -v "$var_name" '%s' "$input"
}

# The server takes no shorter password for the first admin, MinPasswordLength there. With a database it
# has its admin already and does not use this one.
admin_password_ok() {
  [[ ${#1} -ge 10 || (-n "$1" && -f "${TAKO_DIR}/data/sqlite/tako.db") ]]
}

# One line of a .env file. Compose expands $ and ends a value at " or # unless they are escaped.
env_line() {
  local value="$2"
  if [[ ! "$value" =~ ^[A-Za-z0-9@%+=:,./_-]*$ ]]; then
    value="${value//\\/\\\\}"
    value="${value//\"/\\\"}"
    value="${value//\$/\\\$}"
    value="\"${value}\""
  fi
  printf '%s=%s\n' "$1" "$value"
}

# Reads back what env_line wrote. Prints nothing when the file or the key is not there.
env_value() {
  local value
  value="$(grep -m1 "^$2=" "$1" 2>/dev/null | cut -d= -f2- || true)"
  if [[ "$value" == \"*\" ]]; then
    value="${value:1:${#value}-2}"
    value="$(printf '%s' "$value" | sed 's/\\\(.\)/\1/g')"
  fi
  printf '%s' "$value"
}

# Writes stdin to a file only root can read, also when the file is there with other permissions.
write_private() {
  (umask 077 && cat >"$1.new")
  mv "$1.new" "$1"
}

write_server_env() {
  {
    env_line TAKO_AUTH_SECRET "$AUTH_SECRET"
    env_line TAKO_INITIAL_ADMIN_EMAIL "$ADMIN_EMAIL"
    env_line TAKO_INITIAL_ADMIN_PASSWORD "$ADMIN_PASSWORD"
    env_line TAKO_PUBLIC_IP "$SERVER_IP"
    env_line TAKO_PRIVATE_IP "$SERVER_PRIVATE_IP"
    env_line TAKO_CONSOLE_BIND "$CONSOLE_BIND"
    env_line TAKO_HTTP_BIND "$HTTP_BIND"
    env_line TAKO_GRPC_BIND "$GRPC_BIND"
  } | write_private "$1"
}

write_agent_env() {
  {
    env_line TAKO_MASTER_URL "$MASTER_URL"
    env_line TAKO_AGENT_TOKEN "$AGENT_TOKEN"
    env_line TAKO_CA_FINGERPRINT "$CA_FINGERPRINT"
    env_line TAKO_NODE_NAME "$NODE_NAME"
    env_line TAKO_PUBLIC_IP "$NODE_IP"
    env_line TAKO_PRIVATE_IP "$NODE_PRIVATE_IP"
  } | write_private "$1"
}

# Writes the compose file of the master. Its secrets stay in .env, next to it.
write_server_compose() {
  write_private "$1" <<EOF
services:
  server:
$(tako_image_lines server server/Dockerfile "${TAKO_SRC_DIR:-}")
    container_name: tako-server
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    restart: unless-stopped
    ports:
      - "${GRPC_BIND}:50051"
      - "${HTTP_BIND}:8080"
    volumes:
      - ./data/sqlite:/data
      - ./data/bootstrap:/bootstrap
      - /etc/tako/traefik:/etc/tako/traefik
    environment:
      - TAKO_HTTP_PORT=8080
      - TAKO_GRPC_PORT=50051
      - TAKO_DB_PATH=/data/tako.db
      - TAKO_AUTH_SECRET=\${TAKO_AUTH_SECRET:?is missing in .env}
      - TAKO_INITIAL_ADMIN_EMAIL=\${TAKO_INITIAL_ADMIN_EMAIL:-}
      - TAKO_INITIAL_ADMIN_PASSWORD=\${TAKO_INITIAL_ADMIN_PASSWORD:-}
      - TAKO_NODE_NAME=tako-master-01
      - TAKO_BOOTSTRAP_DIR=/bootstrap
    networks:
      - tako-network

  console:
$(tako_image_lines console Dockerfile "${TAKO_SRC_DIR:-}/console")
    container_name: tako-console
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    restart: unless-stopped
    ports:
      - "${CONSOLE_BIND}:3000"
    environment:
      - TAKO_SERVER_URL=http://tako-server:8080
    depends_on:
      - server
    networks:
      - tako-network

  traefik:
    image: traefik:v3.8.3
    container_name: tako-traefik
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - /etc/tako/traefik/traefik.yml:/etc/traefik/traefik.yml:ro
      - /etc/tako/traefik/tako.yml:/etc/traefik/dynamic/tako.yml:ro
      - /etc/tako/traefik/dynamic:/etc/traefik/dynamic
      - /etc/tako/traefik/acme.json:/acme.json
    environment:
      - TAKO_ACME_EMAIL=\${TAKO_INITIAL_ADMIN_EMAIL:-}
    networks:
      - tako-network

  agent:
$(tako_image_lines agent agent/Dockerfile "${TAKO_SRC_DIR:-}")
    container_name: tako-agent
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    stop_grace_period: 6m
    restart: unless-stopped
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /etc/os-release:/etc/os-release:ro
      - /etc/tako/traefik/dynamic:/etc/tako/traefik/dynamic
      - ./data/agent:/data
      - ./data/bootstrap:/bootstrap:ro
      - /proc/sysrq-trigger:/host-sysrq-trigger
    environment:
      - TAKO_SERVER_ADDR=\${TAKO_SERVER_ADDR:-\${TAKO_MASTER_URL:-tako-server:50051}}
      - TAKO_MASTER_URL=\${TAKO_MASTER_URL:-\${TAKO_SERVER_ADDR:-tako-server:50051}}
      - TAKO_BOOTSTRAP_DIR=/bootstrap
      - TAKO_NODE_NAME=\${TAKO_NODE_NAME:-tako-master-01}
      - TAKO_NODE_ROLE=\${TAKO_NODE_ROLE:-leader}
      - TAKO_PUBLIC_IP=\${TAKO_PUBLIC_IP:-${SERVER_IP}}
      - TAKO_IP_ADDRESS=\${TAKO_IP_ADDRESS:-\${TAKO_PRIVATE_IP:-${SERVER_PRIVATE_IP}}}
      - TAKO_STATE_FILE=/data/agent.json
      - TAKO_METRICS_INTERVAL=\${TAKO_METRICS_INTERVAL:-3s}
      - TAKO_TRAEFIK_DYNAMIC_DIR=/etc/tako/traefik/dynamic
    networks:
      - tako-network

networks:
  tako-network:
    external: true
EOF
}

if [[ "${TAKO_INSTALLER_LIB_ONLY:-0}" == "1" ]]; then
  return 0 2>/dev/null || exit 0
fi

TAKO_REPO="${TAKO_REPO:-https://github.com/gettako/tako.git}"
TAKO_BRANCH="${TAKO_BRANCH:-main}"
TAKO_DIR="${TAKO_DIR:-/opt/tako}"
IS_AGENT=0
if [[ "${TAKO_MODE:-}" == "agent" || "${0:-}" =~ agent ]]; then
  IS_AGENT=1
fi
AGENT_TOKEN="${TAKO_AGENT_TOKEN:-${TAKO_ENROLLMENT_TOKEN:-${TAKO_TOKEN:-}}}"
CA_FINGERPRINT="${TAKO_CA_FINGERPRINT:-}"
MASTER_URL="${TAKO_MASTER_URL:-${TAKO_SERVER_URL:-${TAKO_MASTER:-}}}"
ADMIN_EMAIL="${TAKO_EMAIL:-}"
ADMIN_PASSWORD="${TAKO_PASSWORD:-}"
TAKO_CONSOLE_BIND="${TAKO_CONSOLE_BIND:-127.0.0.1:3000}"
TAKO_HTTP_BIND="${TAKO_HTTP_BIND:-127.0.0.1:8080}"
TAKO_GRPC_BIND="${TAKO_GRPC_BIND:-}"
EXPOSE_GRPC=0
SKIP_PORT_CHECK="${TAKO_SKIP_PORT_CHECK:-0}"
NO_TRAEFIK="${TAKO_NO_TRAEFIK:-0}"
ENABLE_TRAEFIK=0
REQUESTED_CHANNEL="${TAKO_CHANNEL:-}"
TAKO_VERSION_TAG="${TAKO_VERSION:-}"

# Parse command line flags
while [[ $# -gt 0 ]]; do
  case "$1" in
  --agent | -a)
    IS_AGENT=1
    shift
    ;;
  --token | -t)
    AGENT_TOKEN="$2"
    shift 2
    ;;
  --ca-fingerprint)
    CA_FINGERPRINT="$2"
    shift 2
    ;;
  --master | -m)
    MASTER_URL="$2"
    shift 2
    ;;
  --branch | -b)
    TAKO_BRANCH="$2"
    REQUESTED_CHANNEL=nightly
    shift 2
    ;;
  --nightly)
    REQUESTED_CHANNEL=nightly
    shift
    ;;
  --version)
    TAKO_VERSION_TAG="$2"
    shift 2
    ;;
  --repo | -r)
    TAKO_REPO="$2"
    shift 2
    ;;
  --dir | -d)
    TAKO_DIR="$2"
    shift 2
    ;;
  --email | -e)
    ADMIN_EMAIL="$2"
    shift 2
    ;;
  --password | -p)
    ADMIN_PASSWORD="$2"
    shift 2
    ;;
  --expose-grpc)
    EXPOSE_GRPC=1
    shift
    ;;
  --skip-port-check)
    SKIP_PORT_CHECK=1
    shift
    ;;
  --no-traefik)
    NO_TRAEFIK=1
    shift
    ;;
  --enable-traefik)
    ENABLE_TRAEFIK=1
    IS_AGENT=1
    shift
    ;;
  --uninstall)
    UNINSTALL=1
    shift
    ;;
  --purge)
    PURGE=1
    shift
    ;;
  --yes | -y)
    ASSUME_YES=1
    shift
    ;;
  --dry-run)
    DRY_RUN=1
    shift
    ;;
  *)
    shift
    ;;
  esac
done

if [[ "$UNINSTALL" == "1" ]]; then
  if [[ $EUID -ne 0 && "$DRY_RUN" != "1" ]]; then
    echo -e "${RED}[ERROR] The uninstaller must be run as root (or via sudo).${NC}" >&2
    exit 1
  fi
  command -v docker &>/dev/null || {
    echo -e "${RED}[ERROR] Docker is not installed; nothing to uninstall.${NC}" >&2
    exit 1
  }
  tako_uninstall
  exit $?
fi

if [[ "$NO_TRAEFIK" == "1" && $IS_AGENT -ne 1 ]]; then
  echo -e "${RED}[ERROR] --no-traefik is only for worker nodes (--agent). The master always runs Traefik.${NC}" >&2
  exit 1
fi
if [[ $IS_AGENT -ne 1 && -n "$ADMIN_PASSWORD" ]] && ! admin_password_ok "$ADMIN_PASSWORD"; then
  echo -e "${RED}[ERROR] The admin password needs at least 10 characters.${NC}" >&2
  exit 1
fi
if [[ "$NO_TRAEFIK" == "1" && "$ENABLE_TRAEFIK" == "1" ]]; then
  echo -e "${RED}[ERROR] --no-traefik and --enable-traefik cannot be used together.${NC}" >&2
  exit 1
fi

# Resolve the channel. A node keeps the channel it was installed with: asking for the
# other one is refused, because switching needs the schema checks the installer cannot do.
if [[ -n "$REQUESTED_CHANNEL" && "$REQUESTED_CHANNEL" != "stable" && "$REQUESTED_CHANNEL" != "nightly" ]]; then
  echo -e "${RED}[ERROR] TAKO_CHANNEL must be stable or nightly, not '${REQUESTED_CHANNEL}'.${NC}" >&2
  exit 1
fi
if [[ -n "$TAKO_VERSION_TAG" ]]; then
  if [[ "$REQUESTED_CHANNEL" == "nightly" ]]; then
    echo -e "${RED}[ERROR] --version pins a stable release; it cannot be combined with --nightly or --branch.${NC}" >&2
    exit 1
  fi
  if ! valid_version_tag "$TAKO_VERSION_TAG"; then
    echo -e "${RED}[ERROR] --version must look like v1.2.3, not '${TAKO_VERSION_TAG}'.${NC}" >&2
    exit 1
  fi
  REQUESTED_CHANNEL=stable
fi
RECORDED_CHANNEL="$(recorded_channel "$TAKO_DIR")"
if [[ -n "$REQUESTED_CHANNEL" && -n "$RECORDED_CHANNEL" && "$REQUESTED_CHANNEL" != "$RECORDED_CHANNEL" ]]; then
  echo -e "${RED}[ERROR] ${TAKO_DIR} runs the ${RECORDED_CHANNEL} channel; this installer will not switch it to ${REQUESTED_CHANNEL}.${NC}" >&2
  echo "To move the cluster to the other channel, open Settings, then Update Tako Platform Core, in the console: it takes a snapshot, checks that the other channel can read this cluster's data, and moves every node together." >&2
  echo "To start over on the other channel instead, uninstall with --purge (this deletes the data)." >&2
  exit 1
fi
if [[ -n "$REQUESTED_CHANNEL" ]]; then
  CHANNEL="$REQUESTED_CHANNEL"
elif [[ -n "$RECORDED_CHANNEL" ]]; then
  CHANNEL="$RECORDED_CHANNEL"
elif [[ -f "./server/Dockerfile" && -f "./console/Dockerfile" ]]; then
  CHANNEL=nightly
else
  CHANNEL=stable
fi
# A stable reinstall stays on the release it runs unless told otherwise.
if [[ "$CHANNEL" == "stable" && -z "$TAKO_VERSION_TAG" && -f "${TAKO_DIR}/channel" && "$RECORDED_CHANNEL" == "stable" ]]; then
  TAKO_VERSION_TAG="$(sed -n 's/^version=//p' "${TAKO_DIR}/channel" | head -n 1)"
fi

CONSOLE_BIND="$(normalize_bind_spec "$TAKO_CONSOLE_BIND" 3000)"
HTTP_BIND="$(normalize_bind_spec "$TAKO_HTTP_BIND" 8080)"
# Installing again must not close the port that the workers use.
TAKO_GRPC_BIND="${TAKO_GRPC_BIND:-$(env_value "${TAKO_DIR}/.env" TAKO_GRPC_BIND)}"
GRPC_BIND="$(normalize_bind_spec "${TAKO_GRPC_BIND:-127.0.0.1:50051}" 50051)"
if [[ $EXPOSE_GRPC -eq 1 && "$GRPC_BIND" == 127.* ]]; then
  GRPC_BIND="0.0.0.0:${GRPC_BIND##*:}"
fi
CONSOLE_PORT="$(extract_bind_port "$CONSOLE_BIND" 3000)"
HTTP_PORT="$(extract_bind_port "$HTTP_BIND" 8080)"
GRPC_PORT="$(extract_bind_port "$GRPC_BIND" 50051)"

echo -e "${BLUE}${BOLD}"
echo "  _____     _       "
echo " |_   _|_ _| | _____ "
echo "   | |/ _\` | |/ / _ \\"
echo "   | | (_| |   < (_) |"
echo "   |_|\\__,_|_|\\_\\___/ "
echo -e "${NC}"
if [[ "$CHANNEL" == "stable" ]]; then
  echo -e "${BOLD}Tako PaaS Installer (stable release images)${NC}"
  echo "Channel: stable | Target Directory: ${TAKO_DIR}"
else
  echo -e "${BOLD}Tako PaaS Installer (nightly, source clone & local build)${NC}"
  echo "Channel: nightly | Branch: ${TAKO_BRANCH} | Target Directory: ${TAKO_DIR}"
fi
echo "--------------------------------------------------"

# 1. Root & OS Verification
if [[ $EUID -ne 0 ]]; then
  echo -e "${RED}[ERROR] This installer must be run as root (or via sudo).${NC}"
  exit 1
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$ARCH" in
x86_64) ARCH="amd64" ;;
aarch64 | arm64) ARCH="arm64" ;;
*)
  echo -e "${RED}[ERROR] Unsupported architecture: $ARCH${NC}"
  exit 1
  ;;
esac

echo -e "${GREEN}✓ Host detected:${NC} OS=$OS, Arch=$ARCH"

# 1a. Enable Traefik on an existing worker (no enrollment token needed: the agent keeps its identity).
if [[ "$ENABLE_TRAEFIK" == "1" ]]; then
  command -v docker &>/dev/null || {
    echo -e "${RED}[ERROR] Docker is not installed.${NC}" >&2
    exit 1
  }
  WORKER_COMPOSE="$(compose_file "$TAKO_DIR")"
  if ! grep -qs 'container_name: tako-agent' "$WORKER_COMPOSE"; then
    echo -e "${RED}[ERROR] No worker install found in ${TAKO_DIR}. Install the worker first (with --no-traefik if ports 80/443 are taken).${NC}" >&2
    exit 1
  fi
  if grep -q 'container_name: tako-traefik' "$WORKER_COMPOSE"; then
    echo -e "${GREEN}Traefik is already part of this worker.${NC}"
    exit 0
  fi
  if [[ "$SKIP_PORT_CHECK" != "1" ]]; then
    preflight_port_check 80 443 || exit 1
  fi
  add_traefik_to_compose "$WORKER_COMPOSE"
  docker network inspect tako-network >/dev/null 2>&1 || docker network create --driver bridge tako-network
  (cd "${TAKO_DIR}" && docker compose up -d)
  if ! verify_traefik_running; then
    echo -e "${YELLOW}Free ports 80/443 and run this command again. The agent stays connected meanwhile.${NC}" >&2
    exit 1
  fi
  echo -e "${GREEN}${BOLD}✓ Traefik enabled on this worker.${NC} The node reports ingress as active within a few seconds."
  exit 0
fi

# 1b. Open the gRPC port of a master that is already installed.
if [[ $EXPOSE_GRPC -eq 1 && $IS_AGENT -ne 1 && "$SKIP_PORT_CHECK" != "1" ]] && grep -qs 'container_name: tako-server' "$(compose_file "$TAKO_DIR")"; then
  set_grpc_bind "$TAKO_DIR" "$GRPC_BIND"
  (cd "${TAKO_DIR}" && docker compose up -d --no-deps server)
  echo -e "${GREEN}${BOLD}✓ Agents can connect to this master on ${GRPC_BIND}.${NC} If your provider has a firewall, allow ${GRPC_PORT}/tcp there."
  echo "Mutual TLS protects the port. To limit who can connect as well: https://docs.gettako.dev/guides/security#the-agent-port"
  exit 0
fi

# 1c. Early Port Preflight Check (before installing/building/starting containers)
if [[ "$SKIP_PORT_CHECK" != "1" && "$NO_TRAEFIK" != "1" ]]; then
  if [[ $IS_AGENT -eq 1 ]]; then
    preflight_port_check 80 443 || exit 1
  else
    preflight_port_check 80 443 "$CONSOLE_PORT" "$HTTP_PORT" "$GRPC_PORT" || exit 1
  fi
  echo -e "${GREEN}✓ Port preflight check passed.${NC}"
fi

# 2. Git Check & Auto-Installation (nightly builds from a clone; stable only pulls images)
if [[ "$CHANNEL" == "stable" ]]; then
  command -v curl &>/dev/null || {
    echo -e "${RED}[ERROR] curl is required to find the latest release. Install it, or pass --version vX.Y.Z.${NC}"
    exit 1
  }
elif ! command -v git &>/dev/null; then
  echo -e "${YELLOW}Git not found. Installing git...${NC}"
  if command -v apt-get &>/dev/null; then
    apt-get update -qq && apt-get install -y -qq git
  elif command -v yum &>/dev/null; then
    yum install -y git
  elif command -v dnf &>/dev/null; then
    dnf install -y git
  elif command -v pacman &>/dev/null; then
    pacman -Sy --noconfirm git
  elif command -v apk &>/dev/null; then
    apk add --no-cache git
  else
    echo -e "${RED}[ERROR] Please install git manually on your system.${NC}"
    exit 1
  fi
  echo -e "${GREEN}✓ Git installed successfully.${NC}"
else
  echo -e "${GREEN}✓ Git is already installed.${NC}"
fi

# 3. Docker Check & Auto-Installation
if ! command -v docker &>/dev/null; then
  echo -e "${YELLOW}Docker not found. Installing Docker engine...${NC}"
  curl -fsSL https://get.docker.com | sh
  if command -v systemctl &>/dev/null; then
    systemctl enable --now docker
  fi
  echo -e "${GREEN}✓ Docker engine installed successfully.${NC}"
else
  echo -e "${GREEN}✓ Docker engine is already installed.${NC}"
fi

# Ensure docker compose plugin is available
if ! docker compose version &>/dev/null; then
  echo -e "${RED}[ERROR] Docker Compose v2 plugin is required.${NC}"
  exit 1
fi
echo -e "${GREEN}✓ Docker Compose v2 verified.${NC}"

# 4. Detect Host IPs (Public & Private)
detect_public_ip() {
  local ip=""
  if [[ -n "${TAKO_PUBLIC_IP:-}" ]]; then
    echo "$TAKO_PUBLIC_IP"
    return
  fi
  ip=$(curl -s -4 --connect-timeout 2 https://ifconfig.co 2>/dev/null) || true
  if [[ -z "$ip" ]]; then
    ip=$(curl -s -4 --connect-timeout 2 https://api.ipify.org 2>/dev/null) || true
  fi
  if [[ -z "$ip" ]]; then
    ip=$(curl -s -4 --connect-timeout 2 https://icanhazip.com 2>/dev/null) || true
  fi
  if [[ -z "$ip" ]]; then
    ip=$(hostname -I 2>/dev/null | awk '{print $1}') || true
  fi
  if [[ -z "$ip" ]]; then
    ip="127.0.0.1"
  fi
  echo "$ip" | tr -d '\n '
}

detect_private_ip() {
  local ip=""
  if [[ -n "${TAKO_PRIVATE_IP:-}" ]]; then
    echo "$TAKO_PRIVATE_IP"
    return
  fi
  ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") print $(i+1)}') || true
  if [[ -z "$ip" ]]; then
    ip=$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") print $(i+1)}') || true
  fi
  if [[ -z "$ip" ]]; then
    for cand in $(hostname -I 2>/dev/null); do
      if [[ ! "$cand" =~ ^127\. ]] && [[ ! "$cand" =~ ^172\.(1[6-9]|2[0-9]|3[0-1])\. ]] && [[ ! "$cand" =~ ^10\.0\.0\. ]]; then
        ip="$cand"
        break
      fi
    done
  fi
  if [[ -z "$ip" ]]; then
    ip="127.0.0.1"
  fi
  echo "$ip" | tr -d '\n '
}

PUBLIC_IP="$(detect_public_ip)"
PRIVATE_IP="$(detect_private_ip)"

# Cryptographically Secure Random String Generator
generate_random_secret() {
  local len="${1:-32}"
  if command -v openssl &>/dev/null; then
    openssl rand -base64 48 | tr -dc 'a-zA-Z0-9' | head -c "$len"
  else
    head -c 64 /dev/urandom | base64 | tr -dc 'a-zA-Z0-9' | head -c "$len"
  fi
}

# 5. Setup Source Code Directory (Clone or Reuse Existing Working Directory)
mkdir -p "${TAKO_DIR}/data"
mkdir -p /etc/tako/traefik/dynamic

TAKO_SRC_DIR=""
if [[ "$CHANNEL" == "stable" ]]; then
  if [[ -z "$TAKO_VERSION_TAG" ]]; then
    TAKO_VERSION_TAG="$(curl -fsSL --max-time 20 "$TAKO_RELEASES_API" | first_release_tag || true)"
  fi
  if ! valid_version_tag "$TAKO_VERSION_TAG"; then
    echo -e "${RED}[ERROR] Could not find the latest release (GitHub unreachable or rate limited).${NC}" >&2
    echo "Pin one with --version vX.Y.Z, or install the nightly channel from source with --nightly." >&2
    exit 1
  fi
  echo -e "${GREEN}✓ Stable release:${NC} ${TAKO_VERSION_TAG}"
elif [[ -f "./server/Dockerfile" ]] && [[ -f "./console/Dockerfile" ]]; then
  TAKO_SRC_DIR="$(pwd)"
  echo -e "${GREEN}✓ Using existing local repository directory:${NC} ${TAKO_SRC_DIR}"
else
  TAKO_SRC_DIR="${TAKO_DIR}/src"
  if [[ ! -d "${TAKO_SRC_DIR}/.git" ]]; then
    echo -e "${YELLOW}Cloning Tako repository (${TAKO_REPO} @ ${TAKO_BRANCH})...${NC}"
    mkdir -p "${TAKO_DIR}"
    git clone --depth 1 -b "${TAKO_BRANCH}" "${TAKO_REPO}" "${TAKO_SRC_DIR}"
  else
    echo -e "${YELLOW}Updating repository source code in ${TAKO_SRC_DIR}...${NC}"
    (cd "${TAKO_SRC_DIR}" && git fetch origin "${TAKO_BRANCH}" && git reset --hard "origin/${TAKO_BRANCH}")
  fi
  # The newest commit of main with images. A later one, such as of the docs, would be built here.
  if [[ "$TAKO_BRANCH" == main ]]; then
    NIGHTLY_COMMIT="$(curl -fsSL --max-time 10 "$TAKO_NIGHTLY_API" 2>/dev/null | first_head_sha || true)"
    if [[ -n "$NIGHTLY_COMMIT" ]] && git -C "$TAKO_SRC_DIR" fetch -q --depth 1 origin "$NIGHTLY_COMMIT" 2>/dev/null; then
      git -C "$TAKO_SRC_DIR" reset -q --hard "$NIGHTLY_COMMIT"
    fi
  fi
fi

# Write Traefik baseline config
cat <<'EOF' >/etc/tako/traefik/traefik.yml
global:
  checkNewVersion: false
  sendAnonymousUsage: false

accessLog:
  format: json

api:
  dashboard: false

providers:
  docker:
    exposedByDefault: false
    network: tako-network
    watch: true
  file:
    directory: /etc/traefik/dynamic
    watch: true

entryPoints:
  web:
    address: ":80"
  websecure:
    address: ":443"

certificatesResolvers:
  letsencrypt:
    acme:
      email: "admin@gettako.dev"
      storage: "/acme.json"
      httpChallenge:
        entryPoint: web
EOF

touch /etc/tako/traefik/acme.json
chmod 600 /etc/tako/traefik/acme.json

# Create docker network if not exists
docker network inspect tako-network >/dev/null 2>&1 || docker network create --driver bridge tako-network

# ==============================================================================
# MODE: WORKER AGENT
# ==============================================================================
if [[ $IS_AGENT -eq 1 ]]; then
  echo -e "\n${BOLD}=== Configure Tako Worker Node ===${NC}\n"

  NODE_NAME="${TAKO_NODE_NAME:-$(hostname)}"
  NODE_IP="${TAKO_PUBLIC_IP:-$PUBLIC_IP}"
  NODE_PRIVATE_IP="${TAKO_PRIVATE_IP:-$PRIVATE_IP}"

  if [[ -z "$MASTER_URL" ]] && ! have_tty; then
    echo -e "${RED}[ERROR] No terminal to ask for the master address. Pass --master <MASTER_IP:50051>, or copy the full install command from the console (Nodes > Add node).${NC}" >&2
    exit 1
  fi
  if [[ -z "$MASTER_URL" ]]; then
    prompt_input "Enter Master gRPC URL (<master-ip>:50051)" "${PUBLIC_IP}:50051" MASTER_URL
  fi

  if [[ -z "$AGENT_TOKEN" ]]; then
    prompt_secret "Enter Enrollment Token from Master Server" "" AGENT_TOKEN
    if [[ -z "$AGENT_TOKEN" ]]; then
      echo -e "${RED}[ERROR] Enrollment Token is required for worker node: pass --token <TOKEN> (or set TAKO_AGENT_TOKEN) when there is no terminal to ask on.${NC}"
      exit 1
    fi
  fi

  if [[ -z "$CA_FINGERPRINT" ]]; then
    echo -e "${RED}[ERROR] --ca-fingerprint is required: copy the full install command from the console (Nodes > Add node).${NC}"
    exit 1
  fi

  if [[ "$SKIP_PORT_CHECK" != "1" ]]; then
    check_master_reachable "$MASTER_URL" || exit 1
  fi

  if [[ -z "${TAKO_PUBLIC_IP:-}" ]]; then
    prompt_input "Enter Node Public IP" "$NODE_IP" NODE_IP
  fi

  if [[ -z "${TAKO_PRIVATE_IP:-}" ]]; then
    prompt_input "Enter Node Private IP" "$NODE_PRIVATE_IP" NODE_PRIVATE_IP
  fi

  write_agent_env "${TAKO_DIR}/.env"

  write_agent_compose "$(compose_file "$TAKO_DIR")"

  fetch_tako_images agent

  echo -e "\n${YELLOW}Starting Tako Worker Agent...${NC}"
  (cd "${TAKO_DIR}" && docker compose up -d)

  if [[ "$NO_TRAEFIK" != "1" ]] && ! verify_traefik_running; then
    echo -e "${RED}${BOLD}Tako Worker Agent is running, but Traefik failed to start, so this node cannot route domains or HTTPS.${NC}" >&2
    echo -e "Usually ports 80/443 are taken. Free them and run: ${BOLD}install.sh --enable-traefik${NC}, or reinstall the worker with ${BOLD}--no-traefik${NC}." >&2
    exit 1
  fi

  echo -e "\n--------------------------------------------------"
  echo -e "${GREEN}${BOLD}✓ Tako Worker Agent installed successfully!${NC}"
  echo -e "--------------------------------------------------"
  echo -e "Node Name        : ${BOLD}${NODE_NAME}${NC}"
  echo -e "Connected to     : ${BOLD}${MASTER_URL}${NC}"
  echo -e "Working Dir      : ${BOLD}${TAKO_DIR}${NC}"
  echo -e "--------------------------------------------------"
  echo -e "Service Control (Docker Compose):"
  echo -e "  Status : ${BOLD}cd ${TAKO_DIR} && docker compose ps${NC}"
  echo -e "  Logs   : ${BOLD}cd ${TAKO_DIR} && docker compose logs -f${NC}"
  if [[ "$NO_TRAEFIK" == "1" ]]; then
    echo -e "${YELLOW}${BOLD}Ingress is OFF on this node (--no-traefik).${NC}"
    echo -e "${YELLOW}Domains and HTTPS are NOT routed to services on this node yet.${NC}"
    echo -e "To turn it on after the other proxy released ports 80/443 (the node is not enrolled again):"
    if [[ -n "$TAKO_SRC_DIR" ]]; then
      echo -e "  ${BOLD}sudo TAKO_DIR=${TAKO_DIR} bash ${TAKO_SRC_DIR}/install.sh --enable-traefik${NC}"
    else
      echo -e "  ${BOLD}curl -fsSL https://gettako.dev/install.sh | sudo TAKO_DIR=${TAKO_DIR} bash -s -- --enable-traefik${NC}"
    fi
  fi
  echo -e "--------------------------------------------------"
  exit 0
fi

# ==============================================================================
# MODE: MASTER SERVER
# ==============================================================================
echo -e "\n${BOLD}=== Configure Tako Master Server ===${NC}\n"

# Security Hardening: Generate Strong Default Secrets
# A kept data dir is encrypted with the old secret (database secrets, CA key): reuse it on reinstall.
EXISTING_AUTH_SECRET="$(env_value "${TAKO_DIR}/.env" TAKO_AUTH_SECRET)"
AUTH_SECRET="${TAKO_AUTH_SECRET:-${EXISTING_AUTH_SECRET:-$(generate_random_secret 32)}}"
DEFAULT_ADMIN_PASS="$(generate_random_secret 16)"

SERVER_IP="${TAKO_PUBLIC_IP:-$PUBLIC_IP}"
SERVER_PRIVATE_IP="${TAKO_PRIVATE_IP:-$PRIVATE_IP}"

if [[ -z "$ADMIN_EMAIL" ]]; then
  prompt_input "Enter Admin Email" "admin@gettako.dev" ADMIN_EMAIL
fi

while ! admin_password_ok "$ADMIN_PASSWORD"; do
  prompt_secret "Enter Admin Password, at least 10 characters (Press Enter to use secure random password)" "$DEFAULT_ADMIN_PASS" ADMIN_PASSWORD
done

if [[ -z "${TAKO_PUBLIC_IP:-}" ]]; then
  prompt_input "Enter Server Public IP" "$SERVER_IP" SERVER_IP
fi

if [[ -z "${TAKO_PRIVATE_IP:-}" ]]; then
  prompt_input "Enter Server Private IP" "$SERVER_PRIVATE_IP" SERVER_PRIVATE_IP
fi

write_console_route /etc/tako/traefik/tako.yml

write_server_env "${TAKO_DIR}/.env"

if [[ $EXPOSE_GRPC -eq 1 || "${GRPC_BIND}" == 0.0.0.0:* ]]; then
  echo -e "${YELLOW}Agents on other servers can connect on ${GRPC_BIND}.${NC} Mutual TLS protects the port. To limit who can connect as well: https://docs.gettako.dev/guides/security#the-agent-port"
fi

write_server_compose "$(compose_file "$TAKO_DIR")"

fetch_tako_images server console agent

echo -e "\n${YELLOW}Starting Tako Master stack...${NC}"
(cd "${TAKO_DIR}" && docker compose up -d)

install_tako_cli || echo -e "${YELLOW}Could not install ${TAKO_CLI_PATH}; run: docker exec -it tako-server /app/tako-server user reset-password <email>${NC}"

echo -e "\n=================================================="
if [[ "$CHANNEL" == "stable" ]]; then
  echo -e "${GREEN}${BOLD}✓ Tako Master ${TAKO_VERSION_TAG} Installed Successfully!${NC}"
else
  echo -e "${GREEN}${BOLD}✓ Tako Master Installed Successfully from Source (nightly)!${NC}"
fi
echo -e "=================================================="
print_console_address "$SERVER_IP" "$CONSOLE_BIND"
echo -e "Admin Email       : ${BOLD}${ADMIN_EMAIL}${NC}"
printf 'Admin Password    : %b%s%b\n' "${YELLOW}${BOLD}" "$ADMIN_PASSWORD" "${NC}  ${RED}(Save this password!)${NC}"
echo -e "Working Dir       : ${BOLD}${TAKO_DIR}${NC}"
echo -e "Credentials File  : ${BOLD}${TAKO_DIR}/.env (chmod 600)${NC}"
echo -e "--------------------------------------------------"
echo -e "Reset a password : ${BOLD}tako user reset-password <email>${NC}"
echo -e "Service Control (Docker Compose):"
echo -e "  Status : ${BOLD}cd ${TAKO_DIR} && docker compose ps${NC}"
echo -e "  Logs   : ${BOLD}cd ${TAKO_DIR} && docker compose logs -f${NC}"
echo -e "--------------------------------------------------"
if [[ "${GRPC_BIND}" == 127.0.0.1:* ]]; then
  echo -e "${YELLOW}Note (Multi-Node Workers):${NC} Console (${CONSOLE_BIND}), HTTP API (${HTTP_BIND}), and gRPC (${GRPC_BIND}) are bound to localhost by default."
  echo -e "Before you add a worker node, run ${BOLD}curl -fsSL https://gettako.dev/install.sh | sudo bash -s -- --expose-grpc${NC} here."
fi
echo -e "To add a Worker Node, open the console (Nodes > Add node) and run the generated install command on the worker."
echo -e "Agent traffic is mutual TLS; the install command pins this master's CA fingerprint, so serve the console over HTTPS before using it from a public network."
echo -e "=================================================="
