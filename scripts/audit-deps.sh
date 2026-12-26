#!/usr/bin/env bash
# Scans the dependencies for known vulnerabilities and lists every pin that is behind the latest
# stable release. Exits 1 when there is something to do. Needs Go, Bun, curl and python3.
set -uo pipefail
cd "$(dirname "$0")/.."
todo=0

section() { printf '\n## %s\n\n' "$1"; }

# pinned FILE PATTERN: every different version the pattern's group finds in the file.
pinned() { sed -nE "s#.*$2.*#\1#p" "$1" | sort -u | paste -sd " " -; }

# compare NAME PINNED LATEST
compare() {
  if [ -z "$2" ] || [ -z "$3" ]; then
    echo "- $1: could not be checked (pinned '$2', latest '$3')"
    todo=1
  elif [ "$2" = "$3" ]; then
    echo "- $1 $2"
  else
    echo "- $1 $2, latest is $3"
    todo=1
  fi
}

github_latest() {
  curl -fsSL ${GITHUB_TOKEN:+-H "Authorization: Bearer $GITHUB_TOKEN"} \
    "https://api.github.com/repos/$1/releases/latest" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["tag_name"])'
}

section "Known vulnerabilities"
for module in server agent; do
  echo "### $module"
  (cd "$module" && GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@latest ./...) || todo=1
done
echo "### console"
(cd console && bun audit) || todo=1

section "Runtimes and base images"
go_latest=$(curl -fsSL 'https://go.dev/dl/?mode=json' | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["version"][2:])')
alpine_latest=$(curl -fsSL https://dl-cdn.alpinelinux.org/alpine/latest-stable/releases/x86_64/latest-releases.yaml | sed -n 's/^ *version: //p' | head -1)
node_latest=$(curl -fsSL https://nodejs.org/dist/index.json | python3 -c 'import json,sys; print(next(r["version"][1:] for r in json.load(sys.stdin) if r["lts"]))')
compare "Go in go.work" "$(pinned go.work '^go ([0-9.]+)')" "$go_latest"
for f in server agent; do
  compare "Go in $f/Dockerfile" "$(pinned "$f/Dockerfile" 'golang:([0-9.]+)-')" "$go_latest"
done
for f in server agent console; do
  compare "Alpine in $f/Dockerfile" "$(pinned "$f/Dockerfile" '^FROM alpine:([0-9.]+)')" "$alpine_latest"
done
images=agent/internal/docker/images.go
compare "Go in $images" "$(pinned $images '"golang:([0-9.]+)-')" "$go_latest"
compare "Alpine in $images" "$(pinned $images '"alpine:([0-9.]+)"')" "$alpine_latest"
compare "Node LTS in $images" "$(pinned $images '"node:([0-9.]+)-')" "$node_latest"
compare "Node LTS in console/Dockerfile" "$(pinned console/Dockerfile 'node:([0-9.]+)-')" "$node_latest"
compare "Bun in console/Dockerfile" "bun-v$(pinned console/Dockerfile 'oven/bun:([0-9.]+)-')" "$(github_latest oven-sh/bun)"
compare "Traefik in install.sh" "$(pinned install.sh 'image: traefik:(v[0-9.]+)')" "$(github_latest traefik/traefik)"

section "Direct dependencies that are behind"
behind=""
for module in server agent api/proto; do
  direct=$(cd "$module" && go mod edit -json | python3 -c '
import json, sys
mod = json.load(sys.stdin)
local = {r["Old"]["Path"] for r in mod.get("Replace") or []}
print(*(r["Path"] for r in mod["Require"] if not r.get("Indirect") and r["Path"] not in local))')
  # shellcheck disable=SC2086
  if ! lines=$(cd "$module" && GOWORK=off go list -m -u -f '{{if .Update}}- '"$module"': {{.Path}} {{.Version}}, latest is {{.Update.Version}}{{end}}' $direct); then
    lines="- $module: could not be checked"
  fi
  [ -z "$lines" ] || behind+="$lines"$'\n'
done
behind+=$(cd console && NO_COLOR=1 bun outdated | grep '^| ' || true)
if [ -n "$behind" ]; then
  echo "$behind"
  todo=1
else
  echo "None."
fi

exit $todo
