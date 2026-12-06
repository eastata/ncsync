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

compose up -d --wait db redis nextcloud caddy
compose build ncsync
compose run --rm --no-deps init-fixture
compose run --rm --no-deps fixture '
  base=https://cloud.test/remote.php/dav/files/$NEXTCLOUD_ADMIN_USER
  curl -fsS --cacert /secrets/root.crt -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" -X MKCOL "$base/fixture"
  curl -fsS --cacert /secrets/root.crt -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" -T /fixtures/polling.txt "$base/fixture/file.txt"
'
compose run --rm --no-deps ncsync enroll
compose run --rm --no-deps ncsync sync-once
compose run --rm --no-deps fixture 'cmp /fixtures/polling.txt /allocation/mirror/file.txt'

# A fresh process uses the existing enrollment and durable state. Verify that
# changed remote bytes are published and remain available after another restart.
compose run --rm --no-deps fixture '
  base=https://cloud.test/remote.php/dav/files/$NEXTCLOUD_ADMIN_USER
  curl -fsS --cacert /secrets/root.crt -u "$NEXTCLOUD_ADMIN_USER:$NEXTCLOUD_ADMIN_PASSWORD" -T /fixtures/restart.txt "$base/fixture/file.txt"
'
compose run --rm --no-deps ncsync sync-once
compose run --rm --no-deps fixture 'cmp /fixtures/restart.txt /allocation/mirror/file.txt'
compose run --rm --no-deps ncsync sync-once
compose run --rm --no-deps ncsync status
compose run --rm --no-deps fixture 'cmp /fixtures/restart.txt /allocation/mirror/file.txt'
