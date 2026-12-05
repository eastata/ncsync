#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
IMAGE=golang:1.27
SERVICE_UID=10000
SERVICE_GID=10000
SUFFIX="$(date +%s)-$$"
VOLUME="ncsync-step12-volume-$SUFFIX"
NESTED_VOLUME="ncsync-step12-nested-$SUFFIX"
VOLUME_CREATED=0
NESTED_VOLUME_CREATED=0
BIND_ROOT=

require_command() {
	command -v "$1" >/dev/null 2>&1 || {
		printf 'missing required command: %s\n' "$1" >&2
		exit 1
	}
}

cleanup() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$NESTED_VOLUME_CREATED" -eq 1 ]; then
		docker volume rm "$NESTED_VOLUME" >/dev/null || result=1
	fi
	if [ "$VOLUME_CREATED" -eq 1 ]; then
		docker volume rm "$VOLUME" >/dev/null || result=1
	fi
	if [ -n "$BIND_ROOT" ]; then
		rm -rf "$BIND_ROOT" || result=1
	fi
	exit "$result"
}

require_command docker
if docker volume inspect "$VOLUME" >/dev/null 2>&1 || docker volume inspect "$NESTED_VOLUME" >/dev/null 2>&1; then
	printf 'step 1.2 fixture volume name collision; no existing volume was changed\n' >&2
	exit 2
fi

trap cleanup EXIT HUP INT TERM
docker volume create --label com.ncsync.refactor-step=1.2 "$VOLUME" >/dev/null
VOLUME_CREATED=1
docker volume create --label com.ncsync.refactor-step=1.2 "$NESTED_VOLUME" >/dev/null
NESTED_VOLUME_CREATED=1
BIND_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/ncsync-step12-bind.XXXXXX")

docker version --format 'Docker client={{.Client.Version}} server={{.Server.Version}}'
docker info --format 'Docker OS={{.OperatingSystem}} architecture={{.Architecture}}'
docker run --rm --entrypoint uname "$IMAGE" -a
printf 'Fixture runtime: UID:GID %s:%s; --cap-drop=ALL; no-new-privileges; default seccomp; no /run/lock/ncsync mount.\n' "$SERVICE_UID" "$SERVICE_GID"

docker run --rm --user 0 \
	--mount "type=volume,src=$VOLUME,dst=/fixture" \
	--mount "type=volume,src=$NESTED_VOLUME,dst=/nested" \
	"$IMAGE" sh -c '
		set -eu
		mkdir -p /fixture/ncsync/deep/control/nested-mount /fixture/ncsync/other
		chmod 0700 /fixture/ncsync/deep/control
		chown -R 10000:10000 /fixture/ncsync
		printf nested-mount-fixture > /nested/fixture
		chown -R 10000:10000 /nested
	'

docker run --rm --user 0 \
	--mount "type=bind,src=$BIND_ROOT,dst=/fixture" \
	--mount "type=volume,src=$NESTED_VOLUME,dst=/nested" \
	"$IMAGE" sh -c '
		set -eu
		mkdir -p /fixture/ncsync/deep/control/nested-mount /fixture/ncsync/other
		chmod 0700 /fixture/ncsync/deep/control
		chown -R 10000:10000 /fixture/ncsync
	'

run_volume_probe() {
	phase=$1
	printf '\nLinux-backed Docker volume subdirectory — phase=%s\n' "$phase"
	docker run --rm --user "$SERVICE_UID:$SERVICE_GID" \
		--cap-drop=ALL --security-opt no-new-privileges \
		--tmpfs /tmp:rw,exec,nosuid,nodev,mode=1777,size=512m \
		--mount "type=volume,src=$VOLUME,dst=/volume" \
		--mount "type=volume,src=$VOLUME,dst=/alias,volume-subpath=ncsync/deep" \
		--mount "type=volume,src=$NESTED_VOLUME,dst=/volume/ncsync/deep/control/nested-mount" \
		--mount "type=bind,src=$ROOT,dst=/src,readonly" \
		-w /src \
		-e NCSYNC_STEP12_ROOT=/volume/ncsync/deep \
		-e NCSYNC_STEP12_ALIAS=/alias \
		-e NCSYNC_STEP12_DISTINCT=/volume/ncsync/other \
		-e NCSYNC_STEP12_PHASE="$phase" \
		-e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod \
		"$IMAGE" go test -count=1 -run '^TestStep12DirectoryPrimitives$' -v ./internal/volume
}

run_bind_probe() {
	phase=$1
	printf '\nDisposable Docker Desktop host bind subdirectory — phase=%s\n' "$phase"
	docker run --rm --user "$SERVICE_UID:$SERVICE_GID" \
		--cap-drop=ALL --security-opt no-new-privileges \
		--tmpfs /tmp:rw,exec,nosuid,nodev,mode=1777,size=512m \
		--mount "type=bind,src=$BIND_ROOT,dst=/bind" \
		--mount "type=bind,src=$BIND_ROOT/ncsync/deep,dst=/alias" \
		--mount "type=volume,src=$NESTED_VOLUME,dst=/bind/ncsync/deep/control/nested-mount" \
		--mount "type=bind,src=$ROOT,dst=/src,readonly" \
		-w /src \
		-e NCSYNC_STEP12_ROOT=/bind/ncsync/deep \
		-e NCSYNC_STEP12_ALIAS=/alias \
		-e NCSYNC_STEP12_DISTINCT=/bind/ncsync/other \
		-e NCSYNC_STEP12_PHASE="$phase" \
		-e NCSYNC_STEP12_HOST_SHARE_LIMITS=1 \
		-e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod \
		"$IMAGE" go test -count=1 -run '^TestStep12DirectoryPrimitives$' -v ./internal/volume
}

run_volume_reader() {
	printf '\nRead-only reader of the volume-backed published tree\n'
	docker run --rm --user 10001:10001 --cap-drop=ALL \
		--security-opt no-new-privileges --read-only \
		--mount "type=volume,src=$VOLUME,dst=/reader,volume-subpath=ncsync/deep,readonly" \
		--entrypoint sh "$IMAGE" -c '
			set -eu
			test "$(cat /reader/mirror/.step12-object)" = persistent-object
			! test -r /reader/control/.step12-object-id
			printf "published bytes readable; private control file unreadable\n"
		'
}

run_bind_reader() {
	printf '\nRead-only reader of the bind-backed published tree\n'
	docker run --rm --user 10001:10001 --cap-drop=ALL \
		--security-opt no-new-privileges --read-only \
		--mount "type=bind,src=$BIND_ROOT/ncsync/deep,dst=/reader,readonly" \
		--entrypoint sh "$IMAGE" -c '
			set -eu
			test "$(cat /reader/mirror/.step12-object)" = persistent-object
			! test -r /reader/control/.step12-object-id
			printf "published bytes readable; private control file unreadable\n"
		'
}

run_volume_probe create
run_volume_probe reopen
run_volume_reader
run_bind_probe create
run_bind_probe reopen
run_bind_reader

printf '\nStep 1.2 disposable Linux primitive experiments completed; fixtures are being removed.\n'
