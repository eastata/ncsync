#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

PROJECT=ncsync-integration
ENV_FILE=.integration.env
CLIENT_CONTAINER=ncsync-integration-client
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

wait_for_file() {
	path=$1
	i=0
	while [ "$i" -lt 90 ]; do
		if compose run --rm --no-deps fixture-check "test -f '/data/$path'" >/dev/null 2>&1; then
			return
		fi
		i=$((i + 1))
		sleep 2
	done
	printf 'ncsync did not mirror fixtures/%s before timeout\n' "$path" >&2
	exit 1
}

verify_all_fixtures() {
	compose run --rm --no-deps fixture-check 'diff -r /fixtures /data'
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

cleanup_smoke() {
	result=$?
	trap - EXIT HUP INT TERM
	docker rm -f "$CLIENT_CONTAINER" >/dev/null 2>&1 || true
	if [ -f "$ENV_FILE" ]; then
		compose down --volumes --remove-orphans >/dev/null || result=1
	fi
	if [ "$ENV_CREATED" -eq 1 ]; then
		rm -f "$ENV_FILE"
		rm -f ".integration/notify_push-v${NOTIFY_PUSH_VERSION}.tar.gz"
		rmdir .integration 2>/dev/null || true
	fi
	exit "$result"
}

smoke() {
	trap cleanup_smoke EXIT HUP INT TERM
	prepare_stack
	compose run --rm --no-deps volume-init >/dev/null
	fixture_upload polling
	add_latency
	curl -fsS "http://127.0.0.1:${IT_HTTP_PORT}/status.php" >/dev/null
	clear_latency
	compose run --rm --no-deps -e NC_ONCE=true -e NC_PUSH=off ncsync
	wait_for_file polling.txt

	install_notify_push_app
	docker rm -f "$CLIENT_CONTAINER" >/dev/null 2>&1 || true
	compose run -d --no-deps --name "$CLIENT_CONTAINER" \
		-e NC_ONCE=false -e NC_PUSH=required ncsync >/dev/null
	i=0
	while [ "$i" -lt 60 ]; do
		if docker logs "$CLIENT_CONTAINER" 2>&1 | grep -q 'push listener authenticated'; then
			break
		fi
		state=$(docker inspect -f '{{.State.Status}}' "$CLIENT_CONTAINER" 2>/dev/null || true)
		if [ "$state" != running ]; then
			printf 'ncsync exited before authenticating the push listener\n' >&2
			docker logs "$CLIENT_CONTAINER" >&2 || true
			exit 1
		fi
		i=$((i + 1))
		sleep 2
	done
	if [ "$i" -eq 60 ]; then
		printf 'ncsync push listener did not authenticate before timeout\n' >&2
		exit 1
	fi

	fixture_upload push
	wait_for_file push.txt
	docker stop --time 3 "$CLIENT_CONTAINER" >/dev/null
	fixture_upload restart
	docker start "$CLIENT_CONTAINER" >/dev/null
	wait_for_file restart.txt
	verify_all_fixtures
	printf 'Integration smoke passed: polling, push, interruption/restart, proxy control, fixture verification.\n'
}

usage() {
	cat <<'EOF'
Usage: scripts/integration.sh <up|smoke|down|push-setup|fixtures|fault-latency|fault-clear|logs>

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
		printf 'Integration smoke is paused until the guarded replacement engine is connected.\n' >&2
		exit 3
		;;
	down)
		if [ ! -f "$ENV_FILE" ]; then
			printf 'No generated integration environment; nothing to tear down.\n'
			exit 0
		fi
		ensure_env
		docker rm -f "$CLIENT_CONTAINER" >/dev/null 2>&1 || true
		compose down --volumes --remove-orphans
		rm -f "$ENV_FILE"
		rm -f ".integration/notify_push-v${NOTIFY_PUSH_VERSION}.tar.gz"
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
