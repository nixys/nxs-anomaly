#!/usr/bin/env bash
# Requires preloaded images. All test services share a private loopback.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${API_IMAGE:?local Anomaly image}"
version=${1:?6.0 or 7.0}
[[ $version == 6.0 || $version == 7.0 ]]
umask 077
dir=$(mktemp -d)
pg="anomaly-zabbix-$$"
cleanup() {
  docker rm -f "$pg-api" "$pg-web" "$pg-server" "$pg" >/dev/null 2>&1 || true
  rm -rf "$dir"
}
trap cleanup EXIT
python3 integrations/zabbix/media.py "$version" >"$dir/media.json"
export POSTGRES_DB=zabbix POSTGRES_USER=zabbix DB_SERVER_HOST=127.0.0.1 ZBX_SERVER_HOST=127.0.0.1
POSTGRES_PASSWORD=$(openssl rand -hex 18)
NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD=$(openssl rand -hex 18)
export POSTGRES_PASSWORD NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD
export NXS_ANOMALY_DB_DSN="postgres://zabbix:$POSTGRES_PASSWORD@127.0.0.1/anomaly?sslmode=disable"
args=(-e POSTGRES_PASSWORD -e POSTGRES_DB -e POSTGRES_USER -e DB_SERVER_HOST -e ZBX_SERVER_HOST)
docker run --pull never --name "$pg" --network none -d --tmpfs /var/lib/postgresql/data "${args[@]}" postgres:17-alpine
isolated=(docker run --pull never --network "container:$pg")
"${isolated[@]}" --name "$pg-server" -d "${args[@]}" "zabbix/zabbix-server-pgsql:alpine-$version-latest"
"${isolated[@]}" --name "$pg-web" -d "${args[@]}" "zabbix/zabbix-web-nginx-pgsql:alpine-$version-latest"
for tick in {1..120};do
  if docker exec "$pg" psql -U zabbix -Atc 'select count(*) from users' 2>/dev/null | grep -q '^[1-9]'; then break; fi
  sleep 1
done
docker exec "$pg" createdb -U zabbix anomaly
run_api() {
  "${isolated[@]}" -d --name "$pg-api" -e NXS_ANOMALY_DB_DSN \
    -e NXS_ANOMALY_BOOTSTRAP_ADMIN_USERNAME=qaadmin -e NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD \
    -e NXS_ANOMALY_SESSION_COOKIE_SECURE=false -e NXS_ANOMALY_POLL_INTERVAL=1 \
    -e NXS_ANOMALY_ZABBIX_ACK -e NXS_ANOMALY_BLOCK_PRIVATE_WEBHOOKS=false \
    "$API_IMAGE" /usr/local/bin/nxs-anomaly serve --host 127.0.0.1 --port 29871
}
check() {
  "${isolated[@]}" --rm -v "$dir:/qa" -v "$PWD/tests/zabbix_roundtrip.py:/check.py:ro" \
    -e NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD python:3.12-alpine python /check.py "$version" "$1"
}
unset NXS_ANOMALY_ZABBIX_ACK
run_api
check setup
docker rm -f "$pg-api"
NXS_ANOMALY_ZABBIX_ACK=$(cat "$dir/route.json")
export NXS_ANOMALY_ZABBIX_ACK
run_api
check verify
