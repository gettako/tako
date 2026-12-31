#!/bin/sh
# Ordered, gated update of this node's Tako containers, with rollback to the previous build.
# A nightly node pulls the images of the target commit, or builds it from its git checkout when
# there are none; a stable node pulls the images of the target release tag. Runs on the host (the agent launches it through a helper container) so it
# survives the agent and the server being recreated.
#
# In:  TARGET (commit), TAG (release tag, stable nodes only), SERVICES (compose services in
#      update order), STATUS_FILE, SWITCH (set when the update moves the node to the other
#      channel: stable to nightly clones the source and builds it, nightly to stable pulls the
#      release; without it a node refuses an update for a channel it does not run).
# Out: STATUS_FILE, a one-line JSON: state is fetching, building, restarting, verifying,
#      rolling_back, done, rolled_back (the previous build is verified to run again) or failed.
#      Exit 0 only for done.
set -u

DIR=${TAKO_DIR:-/opt/tako}
SRC=$DIR/src
STATUS=${STATUS_FILE:-$DIR/update/status.json}
LOG=$DIR/update/ota.log
CONFIRM=$DIR/data/agent/ota-confirmed
STABLE=${OTA_STABLE_SECONDS:-20}
HEALTH_WAIT=${OTA_HEALTH_SECONDS:-90}
CONFIRM_WAIT=${OTA_CONFIRM_SECONDS:-240}
PROGRESS=${OTA_PROGRESS_SECONDS:-30}
PREV=""
TAG=${TAG:-}
# Installs up to v0.8 have the old name and keep it.
COMPOSE=$DIR/compose.yaml
[ -f "$COMPOSE" ] || COMPOSE=$DIR/docker-compose.yml

mkdir -p "$DIR/update" "$(dirname "$STATUS")"
# Installs up to v0.8 put no limit on the logs of Tako itself. Each container gets it when it is
# recreated. A file that says anything about logs stays as it is.
if [ -f "$COMPOSE" ] && ! grep -q 'logging:' "$COMPOSE"; then
  sed '/^    container_name: tako-/a\
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}' "$COMPOSE" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE" && chmod 600 "$COMPOSE"
fi
# Installers up to v0.6 wrote the secrets of the master into this file for everybody to read (#439).
chmod 600 "$COMPOSE" "$COMPOSE.rollback" 2>/dev/null

status() { # state message
  msg=$(printf '%s' "$2" | tr -d '"\\' | tr '\n' ' ' | cut -c1-300)
  # A run that ended badly carries the tail of the updater log, so nobody needs a shell to learn why.
  tail=""
  case $1 in
  failed | rolled_back) tail=$(tail -n 15 "$LOG" 2>/dev/null | tr -d '"\\\r' | tr '\t' ' ' | cut -c1-200 | sed ':a;N;$!ba;s/\n/\\n/g' | cut -c1-2500) ;;
  esac
  printf '{"target":"%s","from":"%s","state":"%s","message":"%s","log":"%s","time":"%s"}\n' \
    "$TARGET" "$PREV" "$1" "$msg" "$tail" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$STATUS.tmp" && mv "$STATUS.tmp" "$STATUS"
  echo "$(date -u +%H:%M:%S) $1: $2" >>"$LOG"
}

# pull_nightly gets the images that were built for $FULL. They only take the names of the compose
# file once all of them are here.
pull_nightly() {
  for s in $SERVICES; do
    docker pull "ghcr.io/gettako/tako-$s:nightly-$FULL" || return 1
  done
  for s in $SERVICES; do
    docker tag "ghcr.io/gettako/tako-$s:nightly-$FULL" "tako-$s:local" || return 1
    docker image rm "ghcr.io/gettako/tako-$s:nightly-$FULL" # only the name, so that a later prune finds it
  done
}

# build_images gets the services at $FULL. The status keeps getting a new time while that runs, so
# the master can tell a slow node from a dead one.
build_images() {
  (pull_nightly || { cd "$DIR" && exec docker compose build \
    --build-arg "TAKO_COMMIT=$FULL" --build-arg "TAKO_CHANNEL=nightly" --build-arg "TAKO_BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)" $SERVICES; }) >>"$LOG" 2>&1 &
  build=$!
  waited=0
  while kill -0 "$build" 2>/dev/null; do
    sleep 1
    waited=$((waited + 1))
    [ $((waited % PROGRESS)) -ne 0 ] ||
      { sed "s/\"time\":\"[^\"]*\"}\$/\"time\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"}/" "$STATUS" >"$STATUS.tmp" && mv "$STATUS.tmp" "$STATUS"; }
  done
  wait "$build"
}

# A second run must not clobber the status of the one in progress.
if command -v flock >/dev/null 2>&1; then
  exec 9>"$DIR/update/lock"
  flock -n 9 || {
    echo "another update is running" >>"$LOG"
    exit 1
  }
fi

# keep_images tags the current images so a failed update can go back without a rebuild.
keep_images() {
  for s in $SERVICES; do
    docker tag "tako-$s:local" "tako-$s:rollback" >>"$LOG" 2>&1 ||
      {
        status failed "could not keep the current image of $s for a rollback; nothing was restarted"
        exit 1
      }
  done
}

restore_images() {
  for s in $SERVICES; do
    docker tag "tako-$s:rollback" "tako-$s:local" >>"$LOG" 2>&1 || {
      WHY="the kept image of $s is gone"
      return 1
    }
  done
}

# inspect_all prints one "service value" line per service, value being docker inspect format $1.
inspect_all() {
  for s in $SERVICES; do
    echo "$s $(docker inspect -f "$1" "tako-$s" 2>/dev/null)"
  done
}

IMAGES_BEFORE=$(inspect_all '{{.Image}}')
WHY=""

# verify_restored fails with the reason in WHY unless the previous images run and stay up.
# An old build can crash-loop on a database the new one already migrated.
verify_restored() {
  first=$(inspect_all '{{.State.Status}} {{.RestartCount}}')
  sleep "$STABLE"
  second=$(inspect_all '{{.State.Status}} {{.RestartCount}}')
  images=$(inspect_all '{{.Image}}')
  for s in $SERVICES; do
    now=$(echo "$second" | grep "^$s ")
    case $now in
    "$s running "*) ;;
    *)
      WHY="$s is not running"
      return 1
      ;;
    esac
    echo "$first" | grep -qxF "$now" || {
      WHY="$s keeps restarting"
      return 1
    }
    before=$(echo "$IMAGES_BEFORE" | grep "^$s ")
    # Without a container before the update there is nothing to compare with.
    [ "$before" = "$s " ] || echo "$images" | grep -qxF "$before" || {
      WHY="$s does not run its previous image"
      return 1
    }
    [ "$s" != server ] || server_healthy || {
      WHY="the server does not answer its health check"
      return 1
    }
  done
}

# finish_rollback recreates the containers and says whether the node really is back on $PREV.
finish_rollback() { # reason
  (cd "$DIR" && docker compose up -d --no-build --no-deps $SERVICES) >>"$LOG" 2>&1 ||
    {
      status failed "$1; restoring $PREV also failed, fix it on the node"
      exit 2
    }
  verify_restored || {
    status failed "$1; went back to $PREV but $WHY, fix it on the node"
    exit 2
  }
  status rolled_back "$1; restored $PREV"
  exit 1
}

rollback() { # reason
  status rolling_back "$1; restoring $PREV"
  git -C "$SRC" reset -q --hard "$PREV"
  restore_images || {
    status failed "$1; could not go back to $PREV: $WHY, fix it on the node"
    exit 2
  }
  finish_rollback "$1"
}

server_healthy() {
  ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' tako-server 2>/dev/null)
  waited=0
  until curl -fsS --max-time 3 "http://$ip:8080/health" >/dev/null 2>&1; do
    waited=$((waited + 3))
    [ "$waited" -lt "$HEALTH_WAIT" ] || return 1
    sleep 3
  done
}

# gate says whether service $1 came up well. The agent also has to prove it reached the master.
gate() {
  s=$1
  sleep "$STABLE"
  [ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' "tako-$s" 2>/dev/null)" = "true 0" ] || return 1
  case $s in
  server) server_healthy || return 1 ;;
  agent)
    waited=0
    until grep -q "$FULL" "$CONFIRM" 2>/dev/null; do
      waited=$((waited + 3))
      [ "$waited" -lt "$CONFIRM_WAIT" ] || return 1
      sleep 3
    done
    ;;
  esac
}

# The commit the running agent was built from, which it notes when it reaches the master. The agent is
# always recreated last, so the other services are on that commit too. The checkout and the channel
# file cannot tell: an update that was cut short already changed them.
RUNNING=$(head -n 1 "$CONFIRM" 2>/dev/null)

# The channel the installer recorded; an install that predates the record and has a checkout is nightly.
CHANNEL=$(sed -n 's/^channel=//p' "$DIR/channel" 2>/dev/null | head -n 1)
[ -n "$CHANNEL" ] || { [ -d "$SRC/.git" ] && CHANNEL=nightly; }
WANT=nightly
[ -z "$TAG" ] || WANT=stable
if [ "$CHANNEL" != "$WANT" ] && { [ -z "${SWITCH:-}" ] || [ -z "$CHANNEL" ]; }; then
  status failed "this node runs the ${CHANNEL:-unknown} channel but the update is for $WANT"
  exit 1
fi

# set_tag points the Tako image lines of the compose file at release $1.
set_tag() {
  sed -E "s#(image: ghcr\.io/gettako/tako-(server|console|agent):)[^[:space:]]+#\1$1#" "$COMPOSE.rollback" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE" && chmod 600 "$COMPOSE"
}

# The two compose forms. A stable file names release images; a nightly one builds from $SRC,
# the console from its subdirectory. Both rewrite $COMPOSE.rollback, the copy of the file as it was.
to_nightly_compose() {
  awk -v src="$SRC" '
	/^    image: ghcr\.io\/gettako\/tako-(server|console|agent):/ {
		name = $0; sub(/^    image: ghcr\.io\/gettako\/tako-/, "", name); sub(/:.*/, "", name)
		ctx = src; df = name "/Dockerfile"
		if (name == "console") { ctx = src "/console"; df = "Dockerfile" }
		print "    build:"; print "      context: " ctx; print "      dockerfile: " df
		print "    image: tako-" name ":local"; next }
	{ print }' "$COMPOSE.rollback" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE" && chmod 600 "$COMPOSE"
}

to_stable_compose() { # tag
  awk -v tag="$1" '
	/^    build:$/ || /^      context: / || /^      dockerfile: / { next }
	/^    image: tako-(server|console|agent):local$/ {
		name = $0; sub(/^    image: tako-/, "", name); sub(/:local$/, "", name)
		print "    image: ghcr.io/gettako/tako-" name ":" tag; next }
	{ print }' "$COMPOSE.rollback" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE" && chmod 600 "$COMPOSE"
}

rollback_stable() { # reason
  status rolling_back "$1; restoring $PREV"
  cp "$COMPOSE.rollback" "$COMPOSE"
  # A node that came from source gets its previous images back under the name its file uses.
  if [ "$CHANNEL" = nightly ]; then
    restore_images || {
      status failed "$1; could not go back to $PREV: $WHY, fix it on the node"
      exit 2
    }
  fi
  finish_rollback "$1"
}

# Moving to the other channel: the same ordered, gated recreate, with the compose file rewritten
# for the new channel and put back if anything fails. The channel file changes only at the end.
if [ "$CHANNEL" != "$WANT" ]; then
  FULL=$TARGET
  if [ "$WANT" = stable ]; then
    PREV=$(git -C "$SRC" rev-parse HEAD 2>/dev/null) || {
      status failed "no git checkout at $SRC"
      exit 1
    }
    status fetching "pulling $TAG; containers keep running"
    for s in $SERVICES; do
      docker pull "ghcr.io/gettako/tako-$s:$TAG" >>"$LOG" 2>&1 ||
        {
          status failed "could not pull tako-$s:$TAG; nothing was restarted and the node still runs $PREV on nightly"
          exit 1
        }
    done
    keep_images
    cp "$COMPOSE" "$COMPOSE.rollback"
    to_stable_compose "$TAG" || {
      cp "$COMPOSE.rollback" "$COMPOSE"
      status failed "could not rewrite the compose file for $TAG; nothing was restarted"
      exit 1
    }
  else
    PREV=$(sed -n 's/^version=//p' "$DIR/channel" 2>/dev/null | head -n 1)
    [ -n "$PREV" ] || PREV=unknown
    status fetching "getting the source; containers keep running"
    if [ -d "$SRC/.git" ]; then
      git -C "$SRC" fetch -q origin >>"$LOG" 2>&1 || {
        status failed "git fetch failed; nothing was restarted"
        exit 1
      }
    else
      rm -rf "$SRC.new"
      git clone -q "${TAKO_REPO:-https://github.com/gettako/tako.git}" "$SRC.new" >>"$LOG" 2>&1 &&
        rm -rf "$SRC" && mv "$SRC.new" "$SRC" ||
        {
          status failed "could not clone the source; nothing was restarted and $PREV is still running"
          exit 1
        }
    fi
    FULL=$(git -C "$SRC" rev-parse "$TARGET^{commit}" 2>/dev/null) || {
      status failed "commit $TARGET is not on origin; nothing was restarted"
      exit 1
    }
    git -C "$SRC" reset -q --hard "$FULL"
    cp "$COMPOSE" "$COMPOSE.rollback"
    to_nightly_compose || {
      cp "$COMPOSE.rollback" "$COMPOSE"
      status failed "could not rewrite the compose file for the source build; nothing was restarted"
      exit 1
    }
    status building "getting $FULL; containers keep running"
    if ! build_images; then
      cp "$COMPOSE.rollback" "$COMPOSE"
      status failed "build failed; nothing was restarted and $PREV is still running"
      exit 1
    fi
  fi
  for s in $SERVICES; do
    status restarting "recreating $s"
    [ "$s" = agent ] && rm -f "$CONFIRM"
    (cd "$DIR" && docker compose up -d --no-build --no-deps "$s") >>"$LOG" 2>&1 || rollback_stable "recreating $s failed"
    status verifying "waiting for $s to prove itself"
    gate "$s" || rollback_stable "$s did not become healthy on the $WANT channel"
  done
  if [ "$WANT" = stable ]; then
    printf 'channel=stable\nversion=%s\n' "$TAG" >"$DIR/channel"
    status done "now on the stable channel, running $TAG"
  else
    printf 'channel=nightly\n' >"$DIR/channel"
    status done "now on the nightly channel, running $FULL"
  fi
  exit 0
fi

if [ "$WANT" = stable ]; then
  FULL=$TARGET
  PREV=$(sed -n 's/^version=//p' "$DIR/channel" 2>/dev/null | head -n 1)
  [ -n "$PREV" ] || {
    status failed "no release recorded in $DIR/channel"
    exit 1
  }
  if [ "$PREV" = "$TAG" ] && [ "$RUNNING" = "$FULL" ]; then
    status done "already running $TAG"
    exit 0
  fi
  status fetching "pulling $TAG; containers keep running"
  for s in $SERVICES; do
    docker pull "ghcr.io/gettako/tako-$s:$TAG" >>"$LOG" 2>&1 ||
      {
        status failed "could not pull tako-$s:$TAG; nothing was restarted and $PREV is still running"
        exit 1
      }
  done
  cp "$COMPOSE" "$COMPOSE.rollback"
  set_tag "$TAG" || {
    cp "$COMPOSE.rollback" "$COMPOSE"
    status failed "could not point the compose file at $TAG; nothing was restarted"
    exit 1
  }
  for s in $SERVICES; do
    status restarting "recreating $s"
    [ "$s" = agent ] && rm -f "$CONFIRM"
    (cd "$DIR" && docker compose up -d --no-build --no-deps "$s") >>"$LOG" 2>&1 || rollback_stable "recreating $s failed"
    status verifying "waiting for $s to prove itself"
    gate "$s" || rollback_stable "$s did not become healthy on $TAG"
  done
  printf 'channel=stable\nversion=%s\n' "$TAG" >"$DIR/channel"
  status done "now running $TAG"
  exit 0
fi

PREV=$(git -C "$SRC" rev-parse HEAD 2>/dev/null) || {
  status failed "no git checkout at $SRC"
  exit 1
}
status fetching "fetching origin"
git -C "$SRC" fetch -q origin >>"$LOG" 2>&1 || {
  status failed "git fetch failed"
  exit 1
}
FULL=$(git -C "$SRC" rev-parse "$TARGET^{commit}" 2>/dev/null) || {
  status failed "commit $TARGET is not on origin"
  exit 1
}
if [ "$FULL" = "$PREV" ] && [ "$RUNNING" = "$FULL" ]; then
  status done "already running $FULL"
  exit 0
fi
if [ "$FULL" = "$PREV" ] && [ -n "$RUNNING" ] && docker image inspect $(for s in $SERVICES; do echo "tako-$s:rollback"; done) >/dev/null 2>&1; then
  # An earlier update to this commit was cut short. It kept the previous images before it moved the
  # checkout, and tako-*:local may be its new ones.
  PREV=$RUNNING
else
  keep_images
fi

status building "getting $FULL; containers keep running"
git -C "$SRC" reset -q --hard "$FULL"
if ! build_images; then
  git -C "$SRC" reset -q --hard "$PREV"
  restore_images # some may be built already, and the next update would keep those as the previous ones
  status failed "build failed; nothing was restarted and $PREV is still running"
  exit 1
fi

for s in $SERVICES; do
  status restarting "recreating $s"
  [ "$s" = agent ] && rm -f "$CONFIRM"
  (cd "$DIR" && docker compose up -d --no-build --no-deps "$s") >>"$LOG" 2>&1 || rollback "recreating $s failed"
  status verifying "waiting for $s to prove itself"
  gate "$s" || rollback "$s did not become healthy on $FULL"
done

status done "now running $FULL"
