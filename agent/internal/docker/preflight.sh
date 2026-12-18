#!/bin/sh
# Checks that this node can take an update before anything is touched. Prints "ok", or the reason
# and exits 1.
DIR=${TAKO_DIR:-/opt/tako}
MIN_KB=${OTA_MIN_FREE_KB:-3145728} # three images plus layers

fail() { echo "$1"; exit 1; }

[ -d "$DIR/src/.git" ] || fail "no git checkout at $DIR/src, so this node cannot update from git"
[ -f "$DIR/docker-compose.yml" ] || fail "$DIR/docker-compose.yml is missing"
command -v docker >/dev/null 2>&1 || fail "docker is not installed on the host"
docker info >/dev/null 2>&1 || fail "the docker daemon does not answer"
docker compose version >/dev/null 2>&1 || fail "docker compose is not available on the host"

T=""
command -v timeout >/dev/null 2>&1 && T="timeout 25"
$T git -C "$DIR/src" ls-remote --exit-code origin HEAD >/dev/null 2>&1 ||
	fail "cannot reach origin from $DIR/src (network, credentials or the remote changed)"

root=$(docker info -f '{{.DockerRootDir}}' 2>/dev/null)
free=$(df -Pk "${root:-/var/lib/docker}" 2>/dev/null | awk 'NR==2{print $4}')
[ "${free:-0}" -ge "$MIN_KB" ] ||
	fail "only $(( ${free:-0} / 1024 )) MB free under ${root:-/var/lib/docker}; a build needs about $(( MIN_KB / 1024 )) MB. Free space with docker image prune"

docker system df >/dev/null 2>&1 ||
	fail "docker cannot read its image and build cache usage, so the cache looks unhealthy. Try docker builder prune"
echo ok
