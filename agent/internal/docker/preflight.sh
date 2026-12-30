#!/bin/sh
# Checks that this node can take an update before anything is touched. Prints "ok", or the reason
# and exits 1.
DIR=${TAKO_DIR:-/opt/tako}
MIN_KB=${OTA_MIN_FREE_KB:-3145728} # three images plus layers

fail() {
  echo "$1"
  exit 1
}

# The channel the installer recorded; an install that predates the record and has a checkout is nightly.
CHANNEL=$(sed -n 's/^channel=//p' "$DIR/channel" 2>/dev/null | head -n 1)
[ -n "$CHANNEL" ] || { [ -d "$DIR/src/.git" ] && CHANNEL=nightly; }
[ -n "$CHANNEL" ] || fail "cannot tell which channel this node runs: no $DIR/channel and no git checkout at $DIR/src"
# WANT is the channel the update is for when it moves the node; it then needs what that channel
# fetches from, not what the node's own channel does.
WANT=${WANT:-$CHANNEL}
[ -f "$DIR/compose.yaml" ] || [ -f "$DIR/docker-compose.yml" ] || fail "$DIR/compose.yaml is missing"
command -v docker >/dev/null 2>&1 || fail "docker is not installed on the host"
docker info >/dev/null 2>&1 || fail "the docker daemon does not answer"
docker compose version >/dev/null 2>&1 || fail "docker compose is not available on the host"

T=""
command -v timeout >/dev/null 2>&1 && T="timeout 25"
if [ "$WANT" = stable ]; then
  # Any HTTP answer from the registry means it is reachable; the pull itself needs no login.
  command -v curl >/dev/null 2>&1 || fail "curl is not installed on the host"
  curl -s -o /dev/null --max-time 15 https://ghcr.io/v2/ || fail "cannot reach ghcr.io to pull the release images"
else
  command -v git >/dev/null 2>&1 || fail "git is not installed on the host"
  if [ -d "$DIR/src/.git" ]; then
    $T git -C "$DIR/src" ls-remote --exit-code origin HEAD >/dev/null 2>&1 ||
      fail "cannot reach origin from $DIR/src (network, credentials or the remote changed)"
  elif [ "$CHANNEL" = nightly ]; then
    fail "no git checkout at $DIR/src, so this node cannot update from git"
  else
    $T git ls-remote --exit-code "${TAKO_REPO:-https://github.com/gettako/tako.git}" HEAD >/dev/null 2>&1 ||
      fail "cannot reach the Tako repository to fetch the source for the nightly channel"
  fi
fi

root=$(docker info -f '{{.DockerRootDir}}' 2>/dev/null)
free=$(df -Pk "${root:-/var/lib/docker}" 2>/dev/null | awk 'NR==2{print $4}')
[ "${free:-0}" -ge "$MIN_KB" ] ||
  fail "only $((${free:-0} / 1024)) MB free under ${root:-/var/lib/docker}; an update needs about $((MIN_KB / 1024)) MB. Free space with docker image prune"

docker system df >/dev/null 2>&1 ||
  fail "docker cannot read its image and build cache usage, so the cache looks unhealthy. Try docker builder prune"
echo ok
