#!/bin/sh
# Ordered, gated update of this node's Tako containers, with rollback to the previous build.
# A nightly node builds the target commit from its git checkout; a stable node pulls the images
# of the target release tag. Runs on the host (the agent launches it through a helper container) so it
# survives the agent and the server being recreated.
#
# In:  TARGET (commit), TAG (release tag, stable nodes only), SERVICES (compose services in
#      update order), STATUS_FILE, SWITCH (set when the update moves the node to the other
#      channel: stable to nightly clones the source and builds it, nightly to stable pulls the
#      release; without it a node refuses an update for a channel it does not run).
# Out: STATUS_FILE, a one-line JSON: state is fetching, building, restarting, verifying,
#      rolling_back, done, rolled_back or failed. Exit 0 only for done.
set -u

DIR=${TAKO_DIR:-/opt/tako}
SRC=$DIR/src
STATUS=${STATUS_FILE:-$DIR/update/status.json}
LOG=$DIR/update/ota.log
CONFIRM=$DIR/data/agent/ota-confirmed
STABLE=${OTA_STABLE_SECONDS:-20}
HEALTH_WAIT=${OTA_HEALTH_SECONDS:-90}
CONFIRM_WAIT=${OTA_CONFIRM_SECONDS:-240}
PREV=""
TAG=${TAG:-}
COMPOSE=$DIR/docker-compose.yml

mkdir -p "$DIR/update" "$(dirname "$STATUS")"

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

# A second run must not clobber the status of the one in progress.
if command -v flock >/dev/null 2>&1; then
	exec 9>"$DIR/update/lock"
	flock -n 9 || { echo "another update is running" >>"$LOG"; exit 1; }
fi

rollback() { # reason
	status rolling_back "$1; restoring $PREV"
	git -C "$SRC" reset -q --hard "$PREV"
	for s in $SERVICES; do
		docker tag "tako-$s:rollback" "tako-$s:local" >>"$LOG" 2>&1
	done
	if (cd "$DIR" && docker compose up -d --no-build --no-deps $SERVICES) >>"$LOG" 2>&1; then
		status rolled_back "$1; restored $PREV"
		exit 1
	fi
	status failed "$1; restoring the previous build also failed, fix it on the node"
	exit 2
}

# gate says whether service $1 came up well. The agent also has to prove it reached the master.
gate() {
	s=$1
	sleep "$STABLE"
	[ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' "tako-$s" 2>/dev/null)" = "true 0" ] || return 1
	case $s in
	server)
		ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' tako-server 2>/dev/null)
		waited=0
		until curl -fsS --max-time 3 "http://$ip:8080/health" >/dev/null 2>&1; do
			waited=$((waited + 3))
			[ "$waited" -lt "$HEALTH_WAIT" ] || return 1
			sleep 3
		done
		;;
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
	sed -E "s#(image: ghcr\.io/gettako/tako-(server|console|agent):)[^[:space:]]+#\1$1#" "$COMPOSE.rollback" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE"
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
	{ print }' "$COMPOSE.rollback" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE"
}

to_stable_compose() { # tag
	awk -v tag="$1" '
	/^    build:$/ || /^      context: / || /^      dockerfile: / { next }
	/^    image: tako-(server|console|agent):local$/ {
		name = $0; sub(/^    image: tako-/, "", name); sub(/:local$/, "", name)
		print "    image: ghcr.io/gettako/tako-" name ":" tag; next }
	{ print }' "$COMPOSE.rollback" >"$COMPOSE.new" && mv "$COMPOSE.new" "$COMPOSE"
}

rollback_stable() { # reason
	status rolling_back "$1; restoring $PREV"
	cp "$COMPOSE.rollback" "$COMPOSE"
	# A node that came from source gets its previous images back under the name its file uses.
	for s in $SERVICES; do
		docker image inspect "tako-$s:rollback" >/dev/null 2>&1 && docker tag "tako-$s:rollback" "tako-$s:local" >>"$LOG" 2>&1
	done
	if (cd "$DIR" && docker compose up -d --no-build --no-deps $SERVICES) >>"$LOG" 2>&1; then
		status rolled_back "$1; restored $PREV"
		exit 1
	fi
	status failed "$1; restoring the previous release also failed, fix it on the node"
	exit 2
}

# Moving to the other channel: the same ordered, gated recreate, with the compose file rewritten
# for the new channel and put back if anything fails. The channel file changes only at the end.
if [ "$CHANNEL" != "$WANT" ]; then
	FULL=$TARGET
	if [ "$WANT" = stable ]; then
		PREV=$(git -C "$SRC" rev-parse HEAD 2>/dev/null) || { status failed "no git checkout at $SRC"; exit 1; }
		status fetching "pulling $TAG; containers keep running"
		for s in $SERVICES; do
			docker pull "ghcr.io/gettako/tako-$s:$TAG" >>"$LOG" 2>&1 ||
				{ status failed "could not pull tako-$s:$TAG; nothing was restarted and the node still runs $PREV on nightly"; exit 1; }
		done
		for s in $SERVICES; do
			docker tag "tako-$s:local" "tako-$s:rollback" >>"$LOG" 2>&1 || true
		done
		cp "$COMPOSE" "$COMPOSE.rollback"
		to_stable_compose "$TAG" || { cp "$COMPOSE.rollback" "$COMPOSE"; status failed "could not rewrite the compose file for $TAG; nothing was restarted"; exit 1; }
	else
		PREV=$(sed -n 's/^version=//p' "$DIR/channel" 2>/dev/null | head -n 1)
		[ -n "$PREV" ] || PREV=unknown
		status fetching "getting the source; containers keep running"
		if [ -d "$SRC/.git" ]; then
			git -C "$SRC" fetch -q origin >>"$LOG" 2>&1 || { status failed "git fetch failed; nothing was restarted"; exit 1; }
		else
			rm -rf "$SRC.new"
			git clone -q "${TAKO_REPO:-https://github.com/gettako/tako.git}" "$SRC.new" >>"$LOG" 2>&1 &&
				rm -rf "$SRC" && mv "$SRC.new" "$SRC" ||
				{ status failed "could not clone the source; nothing was restarted and $PREV is still running"; exit 1; }
		fi
		FULL=$(git -C "$SRC" rev-parse "$TARGET^{commit}" 2>/dev/null) || { status failed "commit $TARGET is not on origin; nothing was restarted"; exit 1; }
		git -C "$SRC" reset -q --hard "$FULL"
		cp "$COMPOSE" "$COMPOSE.rollback"
		to_nightly_compose || { cp "$COMPOSE.rollback" "$COMPOSE"; status failed "could not rewrite the compose file for the source build; nothing was restarted"; exit 1; }
		status building "building $FULL; containers keep running"
		if ! (cd "$DIR" && docker compose build \
			--build-arg "TAKO_COMMIT=$FULL" --build-arg "TAKO_CHANNEL=nightly" --build-arg "TAKO_BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)" $SERVICES) >>"$LOG" 2>&1; then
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
	[ -n "$PREV" ] || { status failed "no release recorded in $DIR/channel"; exit 1; }
	if [ "$PREV" = "$TAG" ]; then
		status done "already running $TAG"
		exit 0
	fi
	status fetching "pulling $TAG; containers keep running"
	for s in $SERVICES; do
		docker pull "ghcr.io/gettako/tako-$s:$TAG" >>"$LOG" 2>&1 ||
			{ status failed "could not pull tako-$s:$TAG; nothing was restarted and $PREV is still running"; exit 1; }
	done
	cp "$COMPOSE" "$COMPOSE.rollback"
	set_tag "$TAG" || { cp "$COMPOSE.rollback" "$COMPOSE"; status failed "could not point the compose file at $TAG; nothing was restarted"; exit 1; }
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

PREV=$(git -C "$SRC" rev-parse HEAD 2>/dev/null) || { status failed "no git checkout at $SRC"; exit 1; }
status fetching "fetching origin"
git -C "$SRC" fetch -q origin >>"$LOG" 2>&1 || { status failed "git fetch failed"; exit 1; }
FULL=$(git -C "$SRC" rev-parse "$TARGET^{commit}" 2>/dev/null) || { status failed "commit $TARGET is not on origin"; exit 1; }
if [ "$FULL" = "$PREV" ]; then
	status done "already running $FULL"
	exit 0
fi

# Keep the running images so a failed update can go back without a rebuild.
for s in $SERVICES; do
	docker tag "tako-$s:local" "tako-$s:rollback" >>"$LOG" 2>&1 || true
done

status building "building $FULL; containers keep running"
git -C "$SRC" reset -q --hard "$FULL"
if ! (cd "$DIR" && docker compose build \
	--build-arg "TAKO_COMMIT=$FULL" --build-arg "TAKO_CHANNEL=nightly" --build-arg "TAKO_BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)" $SERVICES) >>"$LOG" 2>&1; then
	git -C "$SRC" reset -q --hard "$PREV"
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
