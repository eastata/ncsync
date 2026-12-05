#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

PROJECT=ncsync-integration
ENV_FILE=.integration.env
NOTIFY_PUSH_VERSION=1.4.2
ENV_CREATED=0
STORAGE_MODES_IMAGE=ncsync-integration:storage-modes
STORAGE_MODES_DATA_VOLUME="${PROJECT}-storage-modes-data"
STORAGE_MODES_CONFIG_VOLUME="${PROJECT}-storage-modes-config"
STORAGE_MODES_IMAGE_CREATED=0
STORAGE_MODES_VOLUMES_CREATED=0
STORAGE_MODES_CONTAINER_ID=0
STAGE53_DIRECTORY_VOLUME="${PROJECT}-stage53-directory-data"
STAGE53_DIRECTORY_VOLUME_CREATED=0

compose() {
	docker compose --project-name "$PROJECT" --file docker-compose.yml \
		--env-file "$ENV_FILE" --profile push --profile client "$@"
}

ensure_env() {
	if [ ! -f "$ENV_FILE" ]; then
		umask 077
		{
			printf 'IT_HTTP_PORT=18080\n'
			printf 'IT_TOXIPROXY_API_PORT=18474\n'
			printf 'MYSQL_ROOT_PASSWORD=%s\n' "$(openssl rand -hex 24)"
			printf 'MYSQL_PASSWORD=%s\n' "$(openssl rand -hex 24)"
			printf 'NEXTCLOUD_ADMIN_USER=ncsync-integration\n'
			printf 'NEXTCLOUD_ADMIN_PASSWORD=%s\n' "$(openssl rand -hex 24)"
		} >"$ENV_FILE"
		ENV_CREATED=1
	fi
	chmod 600 "$ENV_FILE"
	set -a
	. "./$ENV_FILE"
	set +a
}

require_command() {
	command -v "$1" >/dev/null 2>&1 || {
		printf 'missing required command: %s\n' "$1" >&2
		exit 1
	}
}

wait_for_proxy_api() {
	api="http://127.0.0.1:${IT_TOXIPROXY_API_PORT}"
	i=0
	while [ "$i" -lt 60 ]; do
		if curl -fsS "$api/version" >/dev/null 2>&1; then
			return
		fi
		i=$((i + 1))
		sleep 2
	done
	printf 'Toxiproxy API did not become ready at %s\n' "$api" >&2
	exit 1
}

ensure_fault_proxy() {
	api="http://127.0.0.1:${IT_TOXIPROXY_API_PORT}"
	code=$(curl -sS -o /dev/null -w '%{http_code}' "$api/proxies/ncsync-cloud" || true)
	case "$code" in
		200) ;;
		404)
			curl -fsS -X POST "$api/proxies" \
				-H 'Content-Type: application/json' \
				-d '{"name":"ncsync-cloud","listen":"0.0.0.0:8080","upstream":"caddy:80","enabled":true}' >/dev/null
			;;
		*) printf 'unexpected Toxiproxy API response: HTTP %s\n' "$code" >&2; exit 1 ;;
	esac
	code=$(curl -sS -o /dev/null -w '%{http_code}' "$api/proxies/ncsync-cloud-tls" || true)
	case "$code" in
		200) ;;
		404)
			curl -fsS -X POST "$api/proxies" \
				-H 'Content-Type: application/json' \
				-d '{"name":"ncsync-cloud-tls","listen":"0.0.0.0:8443","upstream":"caddy:443","enabled":true}' >/dev/null
			;;
		*) printf 'unexpected TLS Toxiproxy API response: HTTP %s\n' "$code" >&2; exit 1 ;;
	esac
}

wait_for_nextcloud() {
	base="http://127.0.0.1:${IT_HTTP_PORT}"
	i=0
	while [ "$i" -lt 90 ]; do
		if curl -fsS "$base/status.php" >/dev/null 2>&1; then
			return
		fi
		i=$((i + 1))
		sleep 2
	done
	printf 'Nextcloud did not become ready at %s/status.php\n' "$base" >&2
	exit 1
}

prepare_stack() {
	ensure_env
	require_command docker
	require_command curl
	require_command openssl
	require_command tar
	compose up -d --build db redis nextcloud caddy fault-proxy
	wait_for_proxy_api
	ensure_fault_proxy
	wait_for_nextcloud
}

install_notify_push_app() {
	compose up -d --build notify-push
	container=$(compose ps -q nextcloud)
	if [ -z "$container" ]; then
		printf 'Nextcloud container is not running\n' >&2
		exit 1
	fi
	if ! docker exec "$container" test -f /var/www/html/custom_apps/notify_push/appinfo/info.xml; then
		mkdir -p .integration
		tmp=$(mktemp -d "${TMPDIR:-/tmp}/ncsync-notify-push.XXXXXX")
		archive=".integration/notify_push-v${NOTIFY_PUSH_VERSION}.tar.gz"
		if [ ! -f "$archive" ]; then
			curl -fsSL "https://github.com/nextcloud/notify_push/archive/refs/tags/v${NOTIFY_PUSH_VERSION}.tar.gz" -o "$archive"
		fi
		tar -xzf "$archive" -C "$tmp"
		mkdir -p "$tmp/app"
		cp -R "$tmp/notify_push-${NOTIFY_PUSH_VERSION}/." "$tmp/app/"
		docker exec "$container" mkdir -p /var/www/html/custom_apps/notify_push
		docker cp "$tmp/app/." "$container:/var/www/html/custom_apps/notify_push/"
		docker exec -u 0 "$container" chown -R www-data:www-data /var/www/html/custom_apps/notify_push
		rm -rf "$tmp"
	fi
	docker exec -u www-data "$container" php occ app:enable notify_push >/dev/null
	docker exec -u www-data "$container" php occ config:system:set overwrite.cli.url \
		--value="http://fault-proxy:8080" >/dev/null
	compose restart notify-push caddy >/dev/null
	setup_output=$(docker exec -u www-data "$container" php occ notify_push:setup \
		http://fault-proxy:8080/push 2>&1) || {
		printf '%s\n' "$setup_output" >&2
		exit 1
	}
	case "$setup_output" in
		*"push server is receiving redis messages"*"push server can connect to the Nextcloud server"*"configuration saved"*) ;;
		*) printf '%s\n' "$setup_output" >&2; exit 1 ;;
	esac
	case "$setup_output" in
		*"not a trusted proxy"*) printf '%s\n' "$setup_output" >&2; exit 1 ;;
	esac
	wait_for_push_capability
}

wait_for_push_capability() {
	container=$(compose ps -q nextcloud)
	i=0
	while [ "$i" -lt 30 ]; do
		if docker exec -e IT_NC_USER="$NEXTCLOUD_ADMIN_USER" \
			-e IT_NC_PASSWORD="$NEXTCLOUD_ADMIN_PASSWORD" "$container" php -r '
			$auth = base64_encode(getenv("IT_NC_USER") . ":" . getenv("IT_NC_PASSWORD"));
			$context = stream_context_create(["http" => ["header" => "Authorization: Basic $auth\r\nAccept: application/json\r\nOCS-APIRequest: true\r\n"]]);
			$body = @file_get_contents("http://fault-proxy:8080/ocs/v2.php/cloud/capabilities?format=json", false, $context);
			$data = json_decode($body ?: "", true);
			$endpoint = $data["ocs"]["data"]["capabilities"]["notify_push"]["endpoints"]["websocket"] ?? "";
			exit($endpoint === "ws://fault-proxy:8080/push/ws" ? 0 : 1);
		' >/dev/null 2>&1; then
			return
		fi
		i=$((i + 1))
		sleep 2
	done
	printf 'Nextcloud did not advertise the expected Client Push WebSocket endpoint\n' >&2
	exit 1
}

fixture_upload() {
	phase=$1
	base="http://127.0.0.1:${IT_HTTP_PORT}"
	user=$NEXTCLOUD_ADMIN_USER
	password=$NEXTCLOUD_ADMIN_PASSWORD
	case "$phase" in
		polling|push|restart) ;;
		*) printf 'unknown fixture phase: %s\n' "$phase" >&2; exit 2 ;;
	esac
	file="integration/fixtures/${phase}.txt"
	code=$(curl -sS -o /dev/null -w '%{http_code}' --user "$user:$password" \
		-X MKCOL "$base/remote.php/dav/files/$user/fixtures" || true)
	case "$code" in
		201|405) ;;
		*) printf 'fixture directory creation failed: HTTP %s\n' "$code" >&2; exit 1 ;;
	esac
	curl -fsS --user "$user:$password" -T "$file" \
		"$base/remote.php/dav/files/$user/fixtures/${phase}.txt" >/dev/null
}

add_latency() {
	api="http://127.0.0.1:${IT_TOXIPROXY_API_PORT}"
	curl -fsS -X POST "$api/proxies/ncsync-cloud/toxics" \
		-H 'Content-Type: application/json' \
		-d '{"name":"ncsync-latency","type":"latency","stream":"downstream","attributes":{"latency":150,"jitter":0}}' >/dev/null
}

clear_latency() {
	api="http://127.0.0.1:${IT_TOXIPROXY_API_PORT}"
	code=$(curl -sS -o /dev/null -w '%{http_code}' -X DELETE \
		"$api/proxies/ncsync-cloud/toxics/ncsync-latency" || true)
	case "$code" in 200|204|404) ;; *) printf 'could not clear latency toxic: HTTP %s\n' "$code" >&2; exit 1 ;; esac
}

cleanup_stage44() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$ENV_CREATED" -eq 1 ]; then
		compose down --volumes --remove-orphans >/dev/null || result=1
		rm -f "$ENV_FILE"
		rm -f ".integration/stage44.env"
		rm -f ".integration/notify_push-v${NOTIFY_PUSH_VERSION}.tar.gz"
		rmdir .integration 2>/dev/null || true
	fi
	exit "$result"
}

stage44() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || [ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		printf 'step 4.4 requires an unused disposable %s Compose project; existing state was left untouched.\n' "$PROJECT" >&2
		exit 2
	fi
	trap cleanup_stage44 EXIT HUP INT TERM
	prepare_stack
	install_notify_push_app
	umask 077
	printf 'NC_STAGE44_USER=%s\nNC_STAGE44_PASSWORD=%s\n' "$NEXTCLOUD_ADMIN_USER" "$NEXTCLOUD_ADMIN_PASSWORD" >".integration/stage44.env"
	docker run --rm --network "${PROJECT}_default" \
		-v "$ROOT:/src" -w /src \
		--env-file "$ROOT/.integration/stage44.env" \
		-e NC_STAGE44_URL=http://fault-proxy:8080 \
		-e NC_STAGE44_PROXY_API=http://fault-proxy:8474 \
		golang:1.27 go test -count=1 -run '^TestNextcloudStage44$' -v ./internal/reconcile
	printf 'Step 4.4 real-Nextcloud polling, full-enumeration and push validation passed. Disposable stack and generated credentials will be removed.\n'
}

cleanup_stage46() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$ENV_CREATED" -eq 1 ]; then
		compose down --volumes --remove-orphans >/dev/null || result=1
		rm -f "$ENV_FILE" ".integration/stage46.env" ".integration/caddy-root.crt"
		rmdir .integration 2>/dev/null || true
	fi
	exit "$result"
}

stage46() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || [ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		printf 'step 4.6 requires an unused disposable %s Compose project; existing state was left untouched.\n' "$PROJECT" >&2
		exit 2
	fi
	trap cleanup_stage46 EXIT HUP INT TERM
	prepare_stack
	mkdir -p .integration
	i=0
	while [ "$i" -lt 30 ]; do
		nextcloud_container=$(compose ps -q nextcloud)
		if docker exec "$nextcloud_container" curl -kfsS \
			"https://cloud.test:8443/status.php" >/dev/null 2>&1; then
			break
		fi
		i=$((i + 1))
		sleep 2
	done
	if [ "$i" -eq 30 ]; then
		printf 'isolated TLS Nextcloud proxy did not become ready\n' >&2
		exit 1
	fi
	caddy_container=$(compose ps -q caddy)
	docker cp "$caddy_container:/data/caddy/pki/authorities/local/root.crt" .integration/caddy-root.crt
	chmod 644 .integration/caddy-root.crt
	umask 077
	printf 'NCSYNC_STAGE46_URL=https://cloud.test:8443\nNCSYNC_STAGE46_PROXY_API=http://fault-proxy:8474\nNCSYNC_STAGE46_USER=%s\nNCSYNC_STAGE46_PASSWORD=%s\n' \
		"$NEXTCLOUD_ADMIN_USER" "$NEXTCLOUD_ADMIN_PASSWORD" >".integration/stage46.env"
	docker run --rm --network "${PROJECT}_default" \
		--tmpfs "/service-volume:rw,nosuid,nodev,size=2g" \
		--tmpfs "/run/lock/ncsync:rw,nosuid,nodev,mode=0700,size=1m" \
		-v "$ROOT:/src" \
		-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
		-v "$ROOT/.integration/stage46.env:/tmp/stage46.env:ro" \
		-w /src -e SSL_CERT_FILE=/tmp/caddy-root.crt \
		-e GOCACHE=/tmp/ncsync-go-cache -e GOMODCACHE=/tmp/ncsync-go-mod \
		--env-file "$ROOT/.integration/stage46.env" golang:1.27 \
		go test -count=1 -run '^TestStage46PrimaryCutoverAgainstNextcloud$' -v ./cmd/ncsync
	printf 'Step 4.6 real-Nextcloud candidate-to-primary cutover validation passed. Disposable tmpfs mirror, local lock, stack and generated credentials have been removed.\n'
}

cleanup_stage51() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$ENV_CREATED" -eq 1 ]; then
		compose down --volumes --remove-orphans >/dev/null || result=1
		rm -f "$ENV_FILE" ".integration/stage51.env" ".integration/caddy-root.crt"
		rmdir .integration 2>/dev/null || true
	fi
	exit "$result"
}

cleanup_stage52() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$ENV_CREATED" -eq 1 ]; then
		compose down --volumes --remove-orphans >/dev/null || result=1
		rm -f "$ENV_FILE" ".integration/stage52.env" ".integration/caddy-root.crt"
		rmdir .integration 2>/dev/null || true
	fi
	exit "$result"
}

cleanup_stage53() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$ENV_CREATED" -eq 1 ]; then
		compose down --volumes --remove-orphans >/dev/null || result=1
		if [ "$STAGE53_DIRECTORY_VOLUME_CREATED" -eq 1 ]; then
			docker volume rm "$STAGE53_DIRECTORY_VOLUME" >/dev/null || result=1
		fi
		rm -f "$ENV_FILE"
		rm -rf .integration
	fi
	exit "$result"
}

cleanup_storage_modes() {
	result=$?
	trap - EXIT HUP INT TERM
	if [ "$ENV_CREATED" -eq 1 ]; then
		clients=$(docker ps -aq --filter label=com.ncsync.integration.storage-modes=true)
		if [ -n "$clients" ]; then
			docker rm -f $clients >/dev/null || result=1
		fi
		compose down --volumes --remove-orphans >/dev/null || result=1
		if [ "$STORAGE_MODES_VOLUMES_CREATED" -eq 1 ]; then
			for volume in "$STORAGE_MODES_DATA_VOLUME" "$STORAGE_MODES_CONFIG_VOLUME"; do
				if docker volume inspect "$volume" >/dev/null 2>&1; then
					docker volume rm "$volume" >/dev/null || result=1
				fi
			done
		fi
		if [ "$STORAGE_MODES_IMAGE_CREATED" -eq 1 ]; then
			docker image rm "$STORAGE_MODES_IMAGE" >/dev/null || result=1
		fi
		rm -f "$ENV_FILE" ".integration/storage-modes.env" ".integration/stage46.env" \
			".integration/caddy-root.crt" ".integration/ncsync.json" \
			".integration/app-password" ".integration/initial.txt" \
			".integration/updated.txt" ".integration/large.bin" \
			".integration/storage-modes-output"
		rmdir .integration 2>/dev/null || true
	fi
	exit "$result"
}

wait_for_tls_nextcloud() {
	i=0
	while [ "$i" -lt 30 ]; do
		nextcloud_container=$(compose ps -q nextcloud)
		if docker exec "$nextcloud_container" curl -kfsS \
			"https://cloud.test:8443/status.php" >/dev/null 2>&1; then
			return
		fi
		i=$((i + 1))
		sleep 2
	done
	printf 'isolated TLS Nextcloud proxy did not become ready\n' >&2
	exit 1
}

storage_modes_create_client() {
	name=$1
	shift
	docker create --name "$name" --platform linux/arm64 \
		--label com.ncsync.integration.storage-modes=true \
		--network "${PROJECT}_default" \
		--mount "type=volume,src=$STORAGE_MODES_DATA_VOLUME,dst=/data" \
		--mount "type=volume,src=$STORAGE_MODES_CONFIG_VOLUME,dst=/run/config,readonly" \
		--read-only --cap-drop=ALL --security-opt=no-new-privileges:true \
		--user 1000:1000 -e SSL_CERT_FILE=/run/config/caddy-root.crt \
		"$STORAGE_MODES_IMAGE" "$@" >/dev/null
}

storage_modes_verify_client() {
	name=$1
	settings=$(docker inspect --format \
		'{{.Config.User}}|{{.HostConfig.ReadonlyRootfs}}|{{join .HostConfig.CapDrop ","}}|{{join .HostConfig.SecurityOpt ","}}' \
		"$name")
	if [ "$settings" != '1000:1000|true|ALL|no-new-privileges:true' ]; then
		printf 'storage-modes client security settings differ: %s\n' "$settings" >&2
		return 1
	fi
	mounts=$(docker inspect --format '{{range .Mounts}}{{.Destination}}={{.RW}} {{end}}' "$name")
	case "$mounts" in
		*"/data=true"*) ;;
		*) printf 'storage-modes client lacks its writable data allocation: %s\n' "$mounts" >&2; return 1 ;;
	esac
	case "$mounts" in
		*"/run/config=false"*) ;;
		*) printf 'storage-modes client mounts differ: %s\n' "$mounts" >&2; return 1 ;;
	esac
	case "$mounts" in
		*"/run/lock/ncsync"*) printf 'directory client unexpectedly mounts /run/lock/ncsync\n' >&2; return 1 ;;
	esac
}

run_storage_modes_cli() {
	STORAGE_MODES_CONTAINER_ID=$((STORAGE_MODES_CONTAINER_ID + 1))
	name="${PROJECT}-storage-modes-${STORAGE_MODES_CONTAINER_ID}"
	storage_modes_create_client "$name" "$@"
	storage_modes_verify_client "$name"
	if docker start -a "$name" >".integration/storage-modes-output" 2>&1; then
		start_result=0
	else
		start_result=$?
	fi
	exit_code=$(docker inspect --format '{{.State.ExitCode}}' "$name")
	cat ".integration/storage-modes-output"
	docker rm "$name" >/dev/null
	if [ "$start_result" -ne 0 ] || [ "$exit_code" -ne 0 ]; then
		printf 'non-root production image command failed: exit=%s\n' "$exit_code" >&2
		return 1
	fi
}

assert_storage_modes_file() {
	path=$1
	expected=$2
	docker run --rm --platform linux/arm64 \
		--mount "type=volume,src=$STORAGE_MODES_DATA_VOLUME,dst=/data,readonly" \
		alpine:3.21.3 sh -c 'test "$(cat "/data/mirror/$1")" = "$2"' sh "$path" "$expected"
}

storage_modes() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || \
		[ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || \
		[ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ] || \
		docker image inspect "$STORAGE_MODES_IMAGE" >/dev/null 2>&1; then
		printf 'storage-modes requires unused disposable resources and an unused %s image tag; existing state was left untouched.\n' "$PROJECT" >&2
		exit 2
	fi
	trap cleanup_storage_modes EXIT HUP INT TERM
	prepare_stack
	mkdir -p .integration
	wait_for_tls_nextcloud
	caddy_container=$(compose ps -q caddy)
	docker cp "$caddy_container:/data/caddy/pki/authorities/local/root.crt" .integration/caddy-root.crt
	chmod 644 .integration/caddy-root.crt
	docker build --platform linux/arm64 --tag "$STORAGE_MODES_IMAGE" .
	STORAGE_MODES_IMAGE_CREATED=1
	printf 'Production image ID: %s\n' "$(docker image inspect --format '{{.Id}}' "$STORAGE_MODES_IMAGE")"
	printf 'Production image user: %s\n' "$(docker image inspect --format '{{.Config.User}}' "$STORAGE_MODES_IMAGE")"
	if [ "$(docker image inspect --format '{{.Config.User}}' "$STORAGE_MODES_IMAGE")" = "0" ] || \
		[ "$(docker image inspect --format '{{.Config.User}}' "$STORAGE_MODES_IMAGE")" = "0:0" ]; then
		printf 'production image is configured to run as root\n' >&2
		exit 1
	fi

	docker volume create --label "com.docker.compose.project=$PROJECT" "$STORAGE_MODES_DATA_VOLUME" >/dev/null
	STORAGE_MODES_VOLUMES_CREATED=1
	docker volume create --label "com.docker.compose.project=$PROJECT" "$STORAGE_MODES_CONFIG_VOLUME" >/dev/null
	docker run --rm --platform linux/arm64 \
		--mount "type=volume,src=$STORAGE_MODES_DATA_VOLUME,dst=/data" \
		alpine:3.21.3 sh -c 'chown 1000:1000 /data && chmod 0700 /data'

	umask 077
	printf '%s' "$NEXTCLOUD_ADMIN_PASSWORD" >.integration/app-password
	printf 'initial version\n' >.integration/initial.txt
	printf 'updated version\n' >.integration/updated.txt
	cat >.integration/ncsync.json <<'EOF'
{
  "schema_version": 2,
  "source": {
    "url": "https://cloud.test:8443",
    "account": "ncsync-integration",
    "root": "fixtures",
    "secret_file": "/run/config/app-password"
  },
  "storage": {
    "mode": "directory",
    "root": "/data"
  },
  "resources": {
    "memory_budget": "256MiB",
    "worker_limit": 2,
    "http_request_limit": 4,
    "tcp_connection_limit": 4
  }
}
EOF
	docker run --rm --mount "type=bind,src=$ROOT/.integration,dst=/input,readonly" \
		--mount "type=volume,src=$STORAGE_MODES_CONFIG_VOLUME,dst=/run/config" \
		alpine:3.21.3 sh -c \
		'cp /input/ncsync.json /run/config/ncsync.json && cp /input/app-password /run/config/app-password && cp /input/caddy-root.crt /run/config/caddy-root.crt && chown 1000:1000 /run/config/ncsync.json /run/config/app-password /run/config/caddy-root.crt && chmod 0400 /run/config/ncsync.json /run/config/app-password && chmod 0444 /run/config/caddy-root.crt'
	dav_root="http://127.0.0.1:${IT_HTTP_PORT}/remote.php/dav/files/${NEXTCLOUD_ADMIN_USER}/fixtures"
	code=$(curl -sS -o /dev/null -w '%{http_code}' -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		-X MKCOL "$dav_root" || true)
	case "$code" in
		201|405) ;;
		*) printf 'storage-modes DAV fixture directory creation failed: HTTP %s\n' "$code" >&2; exit 1 ;;
	esac
	code=$(docker run --rm --network "${PROJECT}_default" \
		--mount "type=volume,src=$STORAGE_MODES_CONFIG_VOLUME,dst=/run/config,readonly" \
		curlimages/curl:8.12.1 --silent --show-error --output /dev/null --write-out '%{http_code}' \
		--cacert /run/config/caddy-root.crt --user "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		-X PROPFIND -H 'Depth: 1' \
		"https://cloud.test:8443/remote.php/dav/files/${NEXTCLOUD_ADMIN_USER}/fixtures" || true)
	if [ "$code" != "207" ]; then
		printf 'storage-modes isolated TLS/DAV preflight failed: HTTP %s\n' "$code" >&2
		exit 1
	fi

	curl -fsS -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		-T .integration/initial.txt "$dav_root/initial.txt" >/dev/null

	run_storage_modes_cli enroll --config /run/config/ncsync.json
	run_storage_modes_cli sync-once --config /run/config/ncsync.json
	assert_storage_modes_file initial.txt "initial version"

	curl -fsS -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		-T .integration/updated.txt "$dav_root/initial.txt" >/dev/null
	run_storage_modes_cli sync-once --config /run/config/ncsync.json
	assert_storage_modes_file initial.txt "updated version"
	run_storage_modes_cli status --config /run/config/ncsync.json
	grep -q '"storage_mode":"directory"' .integration/storage-modes-output
	grep -q '"storage_assurance":"directory_identity_only"' .integration/storage-modes-output

	dd if=/dev/urandom of=.integration/large.bin bs=1048576 count=16 2>/dev/null
	curl -fsS -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		-T .integration/large.bin "$dav_root/resume.bin" >/dev/null
	curl -fsS -X POST "http://127.0.0.1:${IT_TOXIPROXY_API_PORT}/proxies/ncsync-cloud-tls/toxics" \
		-H 'Content-Type: application/json' \
		-d '{"name":"storage-modes-transfer-rate","type":"bandwidth","stream":"downstream","attributes":{"rate":64}}' >/dev/null
	transfer_seconds=$(docker run --rm --network "${PROJECT}_default" \
		--mount "type=volume,src=$STORAGE_MODES_CONFIG_VOLUME,dst=/run/config,readonly" \
		curlimages/curl:8.12.1 --silent --show-error --output /dev/null --write-out '%{time_total}' \
		--range 0-1048575 --cacert /run/config/caddy-root.crt \
		--user "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		"https://cloud.test:8443/remote.php/dav/files/${NEXTCLOUD_ADMIN_USER}/fixtures/resume.bin")
	if ! awk -v seconds="$transfer_seconds" 'BEGIN { exit !(seconds >= 2) }'; then
		printf 'storage-modes bandwidth fault did not hold a 1-MiB DAV range long enough (seconds=%s)\n' "$transfer_seconds" >&2
		exit 1
	fi
	STORAGE_MODES_CONTAINER_ID=$((STORAGE_MODES_CONTAINER_ID + 1))
	partial_container="${PROJECT}-storage-modes-partial-${STORAGE_MODES_CONTAINER_ID}"
	observer_container="${PROJECT}-storage-modes-observer-${STORAGE_MODES_CONTAINER_ID}"
	storage_modes_create_client "$partial_container" sync-once --config /run/config/ncsync.json
	storage_modes_verify_client "$partial_container"
	docker create --name "$observer_container" --platform linux/arm64 \
		--label com.ncsync.integration.storage-modes=true \
		--mount "type=volume,src=$STORAGE_MODES_DATA_VOLUME,dst=/data,readonly" \
		alpine:3.21.3 sh -c \
		'i=0; while [ "$i" -lt 900 ]; do for file in /data/control/staging/*; do [ -f "$file" ] || continue; size=$(wc -c <"$file"); if [ "$size" -ge 8388608 ]; then echo "$file"; exit 0; fi; done; i=$((i + 1)); sleep 0.2; done; exit 1' \
		>/dev/null
	docker start "$partial_container" >/dev/null
	docker start "$observer_container" >/dev/null
	checkpoint=
	i=0
	while [ "$i" -lt 900 ]; do
		if [ "$(docker inspect --format '{{.State.Running}}' "$observer_container")" != "true" ]; then
			observer_exit=$(docker wait "$observer_container")
			if [ "$observer_exit" -eq 0 ]; then
				checkpoint=$(docker logs "$observer_container")
			fi
			break
		fi
		if [ "$(docker inspect --format '{{.State.Running}}' "$partial_container")" != "true" ]; then
			break
		fi
		i=$((i + 1))
		sleep 0.2
	done
	if [ -z "$checkpoint" ]; then
		docker logs "$partial_container" >&2 || true
		docker inspect --format 'partial container state: running={{.State.Running}} exit={{.State.ExitCode}} error={{.State.Error}}' \
			"$partial_container" >&2 || true
		curl -fsS "http://127.0.0.1:${IT_TOXIPROXY_API_PORT}/proxies/ncsync-cloud-tls/toxics" >&2 || true
		docker run --rm --platform linux/arm64 \
			--mount "type=volume,src=$STORAGE_MODES_DATA_VOLUME,dst=/data,readonly" \
			alpine:3.21.3 sh -c 'find /data/control -type f -exec ls -ln {} \; 2>/dev/null; ls -ln /data/mirror 2>/dev/null' >&2 || true
		docker rm -f "$partial_container" >/dev/null 2>&1 || true
		docker rm -f "$observer_container" >/dev/null 2>&1 || true
		curl -fsS -X DELETE "http://127.0.0.1:${IT_TOXIPROXY_API_PORT}/proxies/ncsync-cloud-tls/toxics/storage-modes-transfer-rate" >/dev/null || true
		printf 'non-root production image did not reach a durable partial-download checkpoint\n' >&2
		exit 1
	fi
	docker rm "$observer_container" >/dev/null
	docker kill --signal=TERM "$partial_container" >/dev/null
	partial_exit=$(docker wait "$partial_container")
	docker rm "$partial_container" >/dev/null
	curl -fsS -X DELETE "http://127.0.0.1:${IT_TOXIPROXY_API_PORT}/proxies/ncsync-cloud-tls/toxics/storage-modes-transfer-rate" >/dev/null
	if [ "$partial_exit" -eq 0 ] || [ "$partial_exit" -eq 137 ]; then
		printf 'interrupted partial transfer returned unexpected container exit %s\n' "$partial_exit" >&2
		exit 1
	fi
	run_storage_modes_cli status --config /run/config/ncsync.json
	grep -q '"unresolved_durable_work":true' .integration/storage-modes-output
	run_storage_modes_cli sync-once --config /run/config/ncsync.json
	large_expected=$(openssl dgst -sha256 .integration/large.bin | awk '{print $NF}')
	large_actual=$(docker run --rm --platform linux/arm64 \
		--mount "type=volume,src=$STORAGE_MODES_DATA_VOLUME,dst=/data,readonly" \
		alpine:3.21.3 sh -c 'sha256sum /data/mirror/resume.bin | awk "{print \$1}"')
	if [ "$large_expected" != "$large_actual" ]; then
		printf 'resumed production-image download does not match the remote object\n' >&2
		exit 1
	fi
	run_storage_modes_cli status --config /run/config/ncsync.json
	grep -q '"storage_mode":"directory"' .integration/storage-modes-output
	printf 'Directory-mode production image passed Nextcloud initial sync, update, durable partial-download interruption, container removal/recreation, recovery and status checks.\n'

	# Reuse the established dedicated-mode tmpfs/lock fixture and primary CLI
	# cutover test as a focused smoke; directory mode above runs the production image.
	curl -fsS -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" \
		-X DELETE "$dav_root" >/dev/null
	printf 'NCSYNC_STAGE46_URL=https://cloud.test:8443\nNCSYNC_STAGE46_PROXY_API=http://fault-proxy:8474\nNCSYNC_STAGE46_USER=%s\nNCSYNC_STAGE46_PASSWORD=%s\n' \
		"$NEXTCLOUD_ADMIN_USER" "$NEXTCLOUD_ADMIN_PASSWORD" >.integration/stage46.env
	docker run --rm --network "${PROJECT}_default" \
		--tmpfs "/service-volume:rw,nosuid,nodev,size=2g" \
		--tmpfs "/run/lock/ncsync:rw,nosuid,nodev,mode=0700,size=1m" \
		-v "$ROOT:/src" \
		-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
		-v "$ROOT/.integration/stage46.env:/tmp/stage46.env:ro" \
		-w /src -e SSL_CERT_FILE=/tmp/caddy-root.crt \
		-e GOCACHE=/tmp/ncsync-go-cache -e GOMODCACHE=/tmp/ncsync-go-mod \
		--env-file "$ROOT/.integration/stage46.env" golang:1.27 \
		go test -count=1 -run '^TestStage46PrimaryCutoverAgainstNextcloud$' -v ./cmd/ncsync
	printf 'Storage-modes real-Nextcloud gate passed; Linux/arm64 production image, generated credentials, test CA, storage and stack are being removed.\n'
}

stage51() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || [ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		printf 'step 5.1 requires an unused disposable %s Compose project; existing state was left untouched.\n' "$PROJECT" >&2
		exit 2
	fi
	trap cleanup_stage51 EXIT HUP INT TERM
	prepare_stack
	mkdir -p .integration
	i=0
	while [ "$i" -lt 30 ]; do
		nextcloud_container=$(compose ps -q nextcloud)
		if docker exec "$nextcloud_container" curl -kfsS \
			"https://cloud.test:8443/status.php" >/dev/null 2>&1; then
			break
		fi
		i=$((i + 1))
		sleep 2
	done
	if [ "$i" -eq 30 ]; then
		printf 'isolated TLS Nextcloud proxy did not become ready\n' >&2
		exit 1
	fi
	caddy_container=$(compose ps -q caddy)
	docker cp "$caddy_container:/data/caddy/pki/authorities/local/root.crt" .integration/caddy-root.crt
	chmod 644 .integration/caddy-root.crt
	umask 077
	printf 'NCSYNC_STAGE51_URL=https://cloud.test:8443\nNCSYNC_STAGE51_USER=%s\nNCSYNC_STAGE51_PASSWORD=%s\n' \
		"$NEXTCLOUD_ADMIN_USER" "$NEXTCLOUD_ADMIN_PASSWORD" >".integration/stage51.env"
	docker run --rm --network "${PROJECT}_default" \
		--tmpfs "/service-volume:rw,nosuid,nodev,size=2g" \
		--tmpfs "/run/lock/ncsync:rw,nosuid,nodev,mode=0700,size=1m" \
		-v "$ROOT:/src" \
		-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
		-v "$ROOT/.integration/stage51.env:/tmp/stage51.env:ro" \
		-w /src -e SSL_CERT_FILE=/tmp/caddy-root.crt \
		-e GOCACHE=/tmp/ncsync-go-cache -e GOMODCACHE=/tmp/ncsync-go-mod \
		--env-file "$ROOT/.integration/stage51.env" golang:1.27 \
		go test -count=1 -run '^TestStage51IndependentAuditsAgainstNextcloud$' -v ./cmd/ncsync
	printf 'Step 5.1 real-Nextcloud independent scrub/audit and repair validation passed. Disposable volume, stack and generated credentials have been removed.\n'
}

stage52() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || [ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		printf 'step 5.2 requires an unused disposable %s Compose project; existing state was left untouched.\n' "$PROJECT" >&2
		exit 2
	fi
	trap cleanup_stage52 EXIT HUP INT TERM
	prepare_stack
	mkdir -p .integration
	i=0
	while [ "$i" -lt 30 ]; do
		nextcloud_container=$(compose ps -q nextcloud)
		if docker exec "$nextcloud_container" curl -kfsS \
			"https://cloud.test:8443/status.php" >/dev/null 2>&1; then
			break
		fi
		i=$((i + 1))
		sleep 2
	done
	if [ "$i" -eq 30 ]; then
		printf 'isolated TLS Nextcloud proxy did not become ready\n' >&2
		exit 1
	fi
	caddy_container=$(compose ps -q caddy)
	docker cp "$caddy_container:/data/caddy/pki/authorities/local/root.crt" .integration/caddy-root.crt
	chmod 644 .integration/caddy-root.crt
	umask 077
	printf 'NCSYNC_STAGE52_URL=https://cloud.test:8443\nNCSYNC_STAGE52_USER=%s\nNCSYNC_STAGE52_PASSWORD=%s\n' \
		"$NEXTCLOUD_ADMIN_USER" "$NEXTCLOUD_ADMIN_PASSWORD" >".integration/stage52.env"
	docker run --rm --network "${PROJECT}_default" \
		--tmpfs "/service-volume:rw,nosuid,nodev,size=2g" \
		--tmpfs "/run/lock/ncsync:rw,nosuid,nodev,mode=0700,size=1m" \
		-v "$ROOT:/src" \
		-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
		-v "$ROOT/.integration/stage52.env:/tmp/stage52.env:ro" \
		-w /src -e SSL_CERT_FILE=/tmp/caddy-root.crt \
		-e GOCACHE=/tmp/ncsync-go-cache -e GOMODCACHE=/tmp/ncsync-go-mod \
		--env-file "$ROOT/.integration/stage52.env" golang:1.27 \
		go test -count=1 -run '^TestStage52ReclamationAgainstNextcloud$' -v ./cmd/ncsync
	printf 'Step 5.2 real-Nextcloud reclamation and deletion-disabled mirror preservation validation passed. Disposable volume, stack and generated credentials have been removed.\n'
}

run_stage53_profile() {
	budget=$1
	memory=$2
	capped=$3
	mode=$4
	if [ "$mode" = directory ]; then
		docker run --rm --network "${PROJECT}_default" \
			--mount "type=volume,src=$STAGE53_DIRECTORY_VOLUME,dst=/service-volume" \
			-v "$ROOT/.integration/stage53.test:/stage53.test:ro" \
			-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
			-v "$ROOT/.integration/stage53.env:/tmp/stage53.env:ro" \
			--user 1000:1000 --cap-drop=ALL --security-opt=no-new-privileges:true \
			-e SSL_CERT_FILE=/tmp/caddy-root.crt -e GOMAXPROCS=1 \
			-e NCSYNC_STAGE53_MODE="$mode" -e NCSYNC_STAGE53_BUDGET="$budget" -e NCSYNC_STAGE53_CAPPED="$capped" \
			--env-file "$ROOT/.integration/stage53.env" --cpus=1 --memory="$memory" --memory-swap="$memory" \
			--entrypoint /stage53.test golang:1.27 \
			-test.run '^TestStage53MixedWorkOutageRecoveryAgainstNextcloud$' -test.count=1 -test.v
	else
		docker run --rm --network "${PROJECT}_default" \
			--tmpfs "/service-volume:rw,nosuid,nodev,size=2g" \
			--tmpfs "/run/lock/ncsync:rw,nosuid,nodev,mode=0700,size=1m" \
			-v "$ROOT/.integration/stage53.test:/stage53.test:ro" \
			-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
			-v "$ROOT/.integration/stage53.env:/tmp/stage53.env:ro" \
			-e SSL_CERT_FILE=/tmp/caddy-root.crt -e GOMAXPROCS=1 \
			-e NCSYNC_STAGE53_MODE="$mode" -e NCSYNC_STAGE53_BUDGET="$budget" -e NCSYNC_STAGE53_CAPPED="$capped" \
			--env-file "$ROOT/.integration/stage53.env" --cpus=1 --memory="$memory" --memory-swap="$memory" \
			--entrypoint /stage53.test golang:1.27 \
			-test.run '^TestStage53MixedWorkOutageRecoveryAgainstNextcloud$' -test.count=1 -test.v
	fi
}

stage53() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || [ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		printf 'step 5.3 requires an unused disposable %s Compose project; existing state was left untouched.\n' "$PROJECT" >&2
		exit 2
	fi
	if docker volume inspect "$STAGE53_DIRECTORY_VOLUME" >/dev/null 2>&1; then
		printf 'step 5.3 requires unused directory workload volume %s; existing state was left untouched.\n' "$STAGE53_DIRECTORY_VOLUME" >&2
		exit 2
	fi
	trap cleanup_stage53 EXIT HUP INT TERM
	prepare_stack
	mkdir -p .integration
	i=0
	while [ "$i" -lt 30 ]; do
		nextcloud_container=$(compose ps -q nextcloud)
		if docker exec "$nextcloud_container" curl -kfsS \
			"https://cloud.test:8443/status.php" >/dev/null 2>&1; then
			break
		fi
		i=$((i + 1))
		sleep 2
	done
	if [ "$i" -eq 30 ]; then
		printf 'isolated TLS Nextcloud proxy did not become ready\n' >&2
		exit 1
	fi
	caddy_container=$(compose ps -q caddy)
	docker cp "$caddy_container:/data/caddy/pki/authorities/local/root.crt" .integration/caddy-root.crt
	chmod 644 .integration/caddy-root.crt
	umask 077
	printf 'NCSYNC_STAGE53_URL=https://cloud.test:8443\nNCSYNC_STAGE53_DIRECT_URL=http://nextcloud:80\nNCSYNC_STAGE53_PROXY_API=http://fault-proxy:8474\nNCSYNC_STAGE53_USER=%s\nNCSYNC_STAGE53_PASSWORD=%s\n' \
		"$NEXTCLOUD_ADMIN_USER" "$NEXTCLOUD_ADMIN_PASSWORD" >".integration/stage53.env"
	docker run --rm --network "${PROJECT}_default" \
		-v "$ROOT:/src" -w /src -v "$ROOT/.integration:/evidence" \
		-e GOCACHE=/evidence/go-cache -e GOMODCACHE=/evidence/go-mod \
		golang:1.27 go test -c -o /evidence/stage53.test ./cmd/ncsync
	run_stage53_profile 256MiB 256m 1 dedicated
	run_stage53_profile 1GiB 1g 0 dedicated
	run_stage53_profile 2GiB 2g 1 dedicated
	docker volume create "$STAGE53_DIRECTORY_VOLUME" >/dev/null
	STAGE53_DIRECTORY_VOLUME_CREATED=1
	docker run --rm --mount "type=volume,src=$STAGE53_DIRECTORY_VOLUME,dst=/data" alpine:3.21.3 \
		sh -c 'chown 1000:1000 /data && chmod 0770 /data'
	run_stage53_profile 256MiB 256m 1 directory
	printf 'Step 5.3 mixed-work outage/recovery soak passed in disposable Linux/arm64 dedicated 256-MiB, 1-GiB and 2-GiB profiles and a non-root directory 256-MiB profile. Disposable volume, stack and generated credentials have been removed.\n'
}

usage() {
	cat <<'EOF'
Usage: scripts/integration.sh <up|smoke|stage-4.4|stage-4.6|stage-5.1|stage-5.2|stage-5.3|storage-modes|down|push-setup|fixtures|fault-latency|fault-clear|logs>

All resources use the isolated ncsync-integration Compose project. Credentials
are generated in .integration.env; the production .env is never read.
EOF
}

command=${1:-}
case "$command" in
	up)
		ensure_env
		require_command docker
		compose up -d --build db redis nextcloud caddy fault-proxy
		wait_for_proxy_api
		ensure_fault_proxy
		wait_for_nextcloud
		printf 'Nextcloud is ready at http://127.0.0.1:%s\n' "$IT_HTTP_PORT"
		;;
	smoke)
		stage46
		;;
	stage-4.4)
		stage44
		;;
	stage-4.6)
		stage46
		;;
	stage-5.1)
		stage51
		;;
	storage-modes)
		storage_modes
		;;
	stage-5.2)
		stage52
		;;
	stage-5.3)
		stage53
		;;
	down)
		if [ ! -f "$ENV_FILE" ]; then
			printf 'No generated integration environment; nothing to tear down.\n'
			exit 0
		fi
		ensure_env
		compose down --volumes --remove-orphans
		rm -f "$ENV_FILE"
		rm -f ".integration/notify_push-v${NOTIFY_PUSH_VERSION}.tar.gz" ".integration/caddy-root.crt" ".integration/stage44.env" ".integration/stage46.env"
		rmdir .integration 2>/dev/null || true
		;;
	fixtures)
		ensure_env
		fixture_upload "${2:-polling}"
		;;
	push-setup)
		ensure_env
		install_notify_push_app
		printf 'Client Push app and daemon configured for the disposable stack.\n'
		;;
	fault-latency)
		ensure_env
		add_latency
		printf 'Added 150 ms downstream latency to the integration-only Nextcloud proxy.\n'
		;;
	fault-clear)
		ensure_env
		clear_latency
		printf 'Cleared the integration latency fault.\n'
		;;
	logs)
		ensure_env
		compose logs -f "${2:-nextcloud}"
		;;
	*) usage >&2; exit 2 ;;
esac
