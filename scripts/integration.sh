#!/bin/sh
set -eu

# Every invocation owns its project, credentials and named volumes.
project="ncsync-test-$(openssl rand -hex 6)"
dir=$(mktemp -d "${TMPDIR:-/tmp}/ncsync-test.XXXXXXXX")
envfile="$dir/env"
cleanup() {
  docker compose --project-name "$project" --env-file "$envfile" --profile test down --volumes --rmi local --remove-orphans >/dev/null 2>&1 || true
  rm -f "$envfile"
  rmdir "$dir"
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM
umask 077
cat >"$envfile" <<EOF
MYSQL_ROOT_PASSWORD=$(openssl rand -hex 24)
MYSQL_PASSWORD=$(openssl rand -hex 24)
NEXTCLOUD_ADMIN_USER=fixture
NEXTCLOUD_ADMIN_PASSWORD=$(openssl rand -hex 24)
EOF

compose() {
  docker compose --project-name "$project" --env-file "$envfile" --profile test "$@"
}

assert_sync_age() {
  _age_service=$1
  _age_status=$2
  printf '%s\n' "$_age_status" |
    grep -Eq '(^|[,{])"sync_unconfirmed_seconds":(0|[1-9][0-9]*)([,}])' || {
      echo "$_age_service status did not report a nonnegative integer sync_unconfirmed_seconds" >&2
      return 1
    }
}

compose up -d --wait db redis nextcloud caddy
compose build ncsync ncsync-default ncsync-minimal ncsync-max
compose run --rm --no-deps init-fixture
compose run --rm --no-deps fixture '
  base=https://cloud.test/remote.php/dav/files/$NEXTCLOUD_ADMIN_USER
  curl -fsS --cacert /secrets/root.crt -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" -X MKCOL "$base/fixture"
  curl -fsS --cacert /secrets/root.crt -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" -T /fixtures/polling.txt "$base/fixture/file.txt"
'
compose run --rm --no-deps ncsync enroll
compose run --rm --no-deps ncsync sync-once
compose run --rm --no-deps fixture 'cmp /fixtures/polling.txt /allocation/mirror/file.txt'
status=$(compose run --rm --no-deps ncsync status)
assert_sync_age "initial post-sync" "$status"

# A fresh process uses the existing enrollment and durable state. Verify that
# changed remote bytes are published and remain available after another restart.
compose run --rm --no-deps fixture '
  base=https://cloud.test/remote.php/dav/files/$NEXTCLOUD_ADMIN_USER
  curl -fsS --cacert /secrets/root.crt -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" -T /fixtures/restart.txt "$base/fixture/file.txt"
'
compose run --rm --no-deps ncsync sync-once
compose run --rm --no-deps fixture 'cmp /fixtures/restart.txt /allocation/mirror/file.txt'
compose run --rm --no-deps ncsync sync-once
status=$(compose run --rm --no-deps ncsync status)
assert_sync_age "post-update/restart" "$status"
printf '%s\n' "$status"
compose run --rm --no-deps fixture 'cmp /fixtures/restart.txt /allocation/mirror/file.txt'

# Exercise each documented container profile with the same enrolled volume.
# Inspect only non-secret configuration fields; never emit a full inspect or
# environment dump.
assert_profile_config() {
  service=$1
  memory=$2
  nano_cpus=$3
  budget=$4
  profile_env=$5
  container_id=$(compose ps -q "$service")
  [ -n "$container_id" ] || {
    echo "$service did not create a container" >&2
    return 1
  }

  security=$(docker inspect --format '{{.Config.User}}|{{.HostConfig.Memory}}|{{.HostConfig.MemorySwap}}|{{.HostConfig.NanoCpus}}|{{.HostConfig.Privileged}}|{{.HostConfig.ReadonlyRootfs}}|{{range .HostConfig.CapAdd}}{{.}}{{end}}|{{range .HostConfig.CapDrop}}{{.}}{{end}}|{{range .HostConfig.SecurityOpt}}{{.}}{{end}}' "$container_id")
  case "$security" in
    "1000:1000|$memory|$memory|$nano_cpus|false|true||ALL|"*no-new-privileges:true*) ;;
    *)
      echo "$service has unexpected effective container security or resource limits" >&2
      return 1
      ;;
  esac

  mounts=$(docker inspect --format '{{range .Mounts}}{{printf "%s:%s:%t;" .Destination .Type .RW}}{{end}}' "$container_id")
  case "$mounts" in *"/allocation:volume:true;"*) ;; *)
    echo "$service has unexpected allocation mount permissions" >&2
    return 1
    ;;
  esac
  case "$mounts" in *"/secrets:volume:false;"*) ;; *)
    echo "$service has unexpected secret mount permissions" >&2
    return 1
    ;;
  esac

  profile_environment=$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$container_id")
  printf '%s\n' "$profile_environment" | grep -Fqx "NC_MEMORY_BUDGET=$budget" || {
    echo "$service has an unexpected application memory budget" >&2
    return 1
  }
  if [ -n "$profile_env" ]; then
    printf '%s\n' "$profile_env" | while IFS= read -r expected_env; do
      printf '%s\n' "$profile_environment" | grep -Fqx "$expected_env" || {
        echo "$service is missing an expected application resource limit" >&2
        exit 1
      }
    done || return 1
  else
    if printf '%s\n' "$profile_environment" | grep -Eq '^NC_(CPU_LIMIT|NETWORK_BANDWIDTH|AUDIT_BANDWIDTH)='; then
      echo "$service unexpectedly configures an application CPU or bandwidth ceiling" >&2
      return 1
    fi
  fi
}

wait_profile_ready() {
  service=$1
  container_id=$2
  attempt=0
  while [ "$attempt" -lt 60 ]; do
    if [ "$(docker inspect --format '{{.State.Running}}' "$container_id" 2>/dev/null || true)" != true ]; then
      echo "$service stopped before becoming ready" >&2
      return 1
    fi
    if status=$(docker exec "$container_id" /ncsync status 2>/dev/null); then
      case "$status" in
        *'"readiness":"ready"'*)
          if assert_sync_age "$service" "$status" 2>/dev/null; then
            return 0
          fi
          ;;
      esac
    fi
    attempt=$((attempt + 1))
    sleep 1
  done
  echo "$service did not report ready within 60 seconds" >&2
  return 1
}

stop_profile_cleanly() {
  service=$1
  container_id=$2
  docker stop --time 45 "$container_id" >/dev/null || {
    echo "$service did not stop within the 45-second grace period" >&2
    return 1
  }
  stopped=$(docker inspect --format '{{.State.Running}}|{{.State.ExitCode}}|{{.State.OOMKilled}}' "$container_id")
  # serve reports intentional signal-driven shutdown as exit 130 after cleanup.
  [ "$stopped" = "false|130|false" ] || {
    echo "$service did not terminate cleanly after SIGTERM (running|exit_code|oom_killed=$stopped)" >&2
    return 1
  }
}

assert_offline_status() {
  service=$1
  status=$(compose run --rm --no-deps ncsync status)
  assert_sync_age "$service offline" "$status"
  case "$status" in
    *'"readiness":"ready"'*'"progress":"not_running"'*) ;;
    *)
      echo "$service did not report ready offline status after stopping" >&2
      return 1
      ;;
  esac
}

run_profile_lifecycle() {
  service=$1
  memory=$2
  nano_cpus=$3
  budget=$4
  profile_env=$5

  compose up -d --no-deps "$service" >/dev/null
  container_id=$(compose ps -q "$service")
  [ -n "$container_id" ] || {
    echo "$service did not create a container" >&2
    return 1
  }
  assert_profile_config "$service" "$memory" "$nano_cpus" "$budget" "$profile_env"
  wait_profile_ready "$service" "$container_id"
  compose run --rm --no-deps fixture 'cmp /fixtures/restart.txt /allocation/mirror/file.txt'
  stop_profile_cleanly "$service" "$container_id"

  # Reusing this container reattaches its original named volumes and enrollment.
  docker start "$container_id" >/dev/null
  wait_profile_ready "$service" "$container_id"
  compose run --rm --no-deps fixture 'cmp /fixtures/restart.txt /allocation/mirror/file.txt'
  stop_profile_cleanly "$service" "$container_id"
  assert_offline_status "$service"
}

run_profile_lifecycle ncsync-default 1073741824 0 1GiB ""
run_profile_lifecycle ncsync-minimal 268435456 1000000000 256MiB 'NC_CPU_LIMIT=1
NC_NETWORK_BANDWIDTH=1MiB/s
NC_AUDIT_BANDWIDTH=64KiB/s'
run_profile_lifecycle ncsync-max 2147483648 0 2GiB ""
