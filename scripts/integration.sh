#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

PROJECT=ncsync-integration
ENV_FILE=.integration.env
NOTIFY_PUSH_VERSION=1.4.2
ENV_CREATED=0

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
		rm -f "$ENV_FILE"
		rm -rf .integration
	fi
	exit "$result"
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
	docker run --rm --network "${PROJECT}_default" \
		--tmpfs "/service-volume:rw,nosuid,nodev,size=2g" \
		--tmpfs "/run/lock/ncsync:rw,nosuid,nodev,mode=0700,size=1m" \
		-v "$ROOT/.integration/stage53.test:/stage53.test:ro" \
		-v "$ROOT/.integration/caddy-root.crt:/tmp/caddy-root.crt:ro" \
		-v "$ROOT/.integration/stage53.env:/tmp/stage53.env:ro" \
		-e SSL_CERT_FILE=/tmp/caddy-root.crt -e GOMAXPROCS=1 \
		-e NCSYNC_STAGE53_BUDGET="$budget" -e NCSYNC_STAGE53_CAPPED="$capped" \
		--env-file "$ROOT/.integration/stage53.env" --cpus=1 --memory="$memory" --memory-swap="$memory" \
		--entrypoint /stage53.test golang:1.27 \
		-test.run '^TestStage53MixedWorkOutageRecoveryAgainstNextcloud$' -test.count=1 -test.v
}

stage53() {
	require_command docker
	if [ -e "$ENV_FILE" ] || [ -e ".integration" ] || [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] || [ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		printf 'step 5.3 requires an unused disposable %s Compose project; existing state was left untouched.\n' "$PROJECT" >&2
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
	run_stage53_profile 256MiB 256m 1
	run_stage53_profile 1GiB 1g 0
	run_stage53_profile 2GiB 2g 1
	printf 'Step 5.3 mixed-work outage/recovery soak passed in disposable Linux/arm64 256-MiB, 1-GiB and 2-GiB profiles. Disposable volume, stack and generated credentials have been removed.\n'
}

usage() {
	cat <<'EOF'
Usage: scripts/integration.sh <up|smoke|stage-4.4|stage-4.6|stage-5.1|stage-5.2|stage-5.3|down|push-setup|fixtures|fault-latency|fault-clear|logs>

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
