#!/usr/bin/env bash
# Local compatibility exercise. Never read or modify an existing database.
set -euo pipefail
cd "$(dirname "$0")/.."
base="${BASE_REVISION:-80b80f2}"
tmp="$(mktemp -d)"
db="nxs-upgrade-$$"
cleanup() {
  docker stop "$db" >/dev/null 2>&1 || true
  rm -rf -- "$tmp"
}
trap cleanup EXIT
mkdir "$tmp/old"
git archive "$base" | tar -xf - -C "$tmp/old"
(cd "$tmp/old" && go build -o "$tmp/previous" ./cmd/nxs-anomaly)
go build -o "$tmp/current" ./cmd/nxs-anomaly
docker run --rm -d --name "$db" -p 127.0.0.1::5432 -e POSTGRES_PASSWORD=upgrade postgres:17-alpine >/dev/null
port="$(docker port "$db" 5432/tcp | cut -d: -f2)"
for _ in {1..60}; do
  if docker exec "$db" pg_isready -U postgres -h 127.0.0.1 >/dev/null; then break; fi
  sleep 1
done
export NXS_ANOMALY_DB_DSN="postgres://postgres:upgrade@127.0.0.1:$port/postgres?sslmode=disable"
unset NXS_ANOMALY_OPENCOST_URL NXS_ANOMALY_PROMETHEUS_URL
sql() {
  docker exec "$db" psql -U postgres -d "$1" -v ON_ERROR_STOP=1 -Atc "$2"
}
"$tmp/previous" seed-demo --sample-alert >"$tmp/seed.json"
sql postgres 'CREATE DATABASE upgrade_copy TEMPLATE postgres'
export NXS_ANOMALY_DB_DSN="postgres://postgres:upgrade@127.0.0.1:$port/upgrade_copy?sslmode=disable"
fingerprint="SELECT md5(string_agg(id,',' ORDER BY id)) FROM nxs_anomaly_alerts"
before="$(sql postgres "$fingerprint")"
test -n "$before"
"$tmp/current" print-state >"$tmp/new.json"
"$tmp/previous" print-state >"$tmp/old.json"
for resource in Integrations AlertGroups Alerts; do
  jq -e --arg key "$resource" '.[$key] | length > 0' "$tmp/old.json" >/dev/null
  diff <(jq -S --arg key "$resource" '.[$key]' "$tmp/old.json") <(jq -S --arg key "$resource" '.[$key]' "$tmp/new.json") >/dev/null
done
"$tmp/previous" run-worker --once >"$tmp/old-worker.json" &
old_pid=$!
"$tmp/current" run-worker --once >"$tmp/current-worker.json"
wait "$old_pid"
"$tmp/previous" print-state >"$tmp/rollback.json"
test "$(sql upgrade_copy "$fingerprint")" = "$before"
test "$(sql postgres "SELECT count(*) FROM nxs_anomaly_schema_migrations WHERE version >= '0046'")" = 0
sql upgrade_copy "SELECT count(*) FROM nxs_anomaly_schema_migrations WHERE version >= '0046'"
echo "Upgrade, concurrent worker cycles and rollback passed for $base"
