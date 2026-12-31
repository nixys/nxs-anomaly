#!/usr/bin/env bash
# Self-contained local calls. No SIP account, PSTN, published ports or external network.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${API_IMAGE:?local Anomaly image}" "${ASTERISK_IMAGE:?local Asterisk image}"
tmp=$(mktemp -d)
pg="anomaly-pbx-$$"
cleanup() {
  docker rm -f "$pg-api" "$pg-pbx" "$pg" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT
helm template drill deploy/helm/nxs-anomaly --set existingSecret.enabled=true,existingSecret.name=qa,asterisk.enabled=true,asterisk.existingSecret=pbx,asterisk.username=qa,asterisk.trunkHost=local.invalid --set-string asterisk.callerID=100 --show-only templates/asterisk-config.yaml |
  python3 -c 'import re,sys,yaml
plan=yaml.safe_load(sys.stdin)["data"]["extensions.conf"]
print(re.sub(r"http://[^/]+/integrations","http://127.0.0.1:29871/integrations",plan))' >"$tmp/extensions.conf"
cat >>"$tmp/extensions.conf" <<'EOF'
[robot]
exten => +12025550105,1,Goto(+12025550100,1)
exten => +12025550104,1,Answer()
 same => n,Wait(19)
 same => n,SendDTMF(1)
 same => n,Hangup()
exten => +12025550100,1,Answer()
 same => n,Wait(6)
 same => n,SendDTMF(1)
 same => n,Wait(3)
 same => n,Hangup()
exten => +12025550101,1,Answer()
 same => n,Wait(18)
 same => n,Hangup()
exten => +12025550102,1,Busy(1)
exten => +12025550103,1,Answer()
 same => n,Wait(6)
 same => n,SendDTMF(0)
 same => n,Wait(3)
 same => n,Hangup()
EOF
export NXS_ANOMALY_ASTERISK_SECRET=$(openssl rand -hex 18)
export NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD=$(openssl rand -hex 18)
export NXS_ANOMALY_DTMF_SECRET=$(openssl rand -hex 24)
cat >"$tmp/manager.conf" <<EOF
[general]
enabled=yes
port=5038
bindaddr=127.0.0.1
[test]
secret=$NXS_ANOMALY_ASTERISK_SECRET
read=call
write=originate
EOF
docker run --pull never --network none --name "$pg" -d --tmpfs /var/lib/postgresql/data -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17-alpine
isolated=(docker run --pull never --network "container:$pg")
start_pbx() {
"${isolated[@]}" -d --name "$pg-pbx" -v "$tmp/manager.conf:/etc/asterisk/manager.conf:ro" \
  -v "$tmp/extensions.conf:/etc/asterisk/extensions.conf:ro" \
  -v "$PWD/deploy/helm/nxs-anomaly/files/asterisk/alert.wav:/etc/asterisk/alert.wav:ro" \
  --entrypoint asterisk "$ASTERISK_IMAGE" -f
for tick in {1..60};do
  if docker exec "$pg-pbx" asterisk -rx 'core waitfullybooted' >/dev/null 2>&1 &&
    docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null;then break;fi
  sleep 1
done
}
start_pbx
ami=()
for i in 0 1; do
  export "NXS_ANOMALY_ASTERISK_${i}_SECRET=$NXS_ANOMALY_ASTERISK_SECRET"
  ami+=(-e "NXS_ANOMALY_ASTERISK_${i}_HOST=127.0.0.$((i+1))"
        -e "NXS_ANOMALY_ASTERISK_${i}_USERNAME=test" -e "NXS_ANOMALY_ASTERISK_${i}_SECRET"
        -e "NXS_ANOMALY_ASTERISK_${i}_EXTEN=s" -e "NXS_ANOMALY_ASTERISK_${i}_CONTEXT=oncall"
        -e "NXS_ANOMALY_ASTERISK_${i}_CHANNEL=Local/{phone}@robot/n")
done
"${isolated[@]}" -d --name "$pg-api" -e NXS_ANOMALY_DB_DSN='postgres://postgres@127.0.0.1/postgres?sslmode=disable' \
  -e NXS_ANOMALY_BOOTSTRAP_ADMIN_USERNAME=qaadmin -e NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD \
  -e NXS_ANOMALY_SESSION_COOKIE_SECURE=false -e NXS_ANOMALY_POLL_INTERVAL=1 -e NXS_ANOMALY_DTMF_SECRET \
  "${ami[@]}" "$API_IMAGE" /usr/local/bin/nxs-anomaly serve --host 127.0.0.1 --port 29871
check_calls() {
"${isolated[@]}" --rm -e NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD -v "$PWD/tests/asterisk_dtmf.py:/check.py:ro" python:3.12-alpine python /check.py "$1"
}
# Only one AMI endpoint is reachable at a time. Keep Anomaly running across failover.
check_calls primary
docker rm -f "$pg-pbx"
sed -i 's/^bindaddr=127.0.0.1$/bindaddr=127.0.0.2/' "$tmp/manager.conf"
start_pbx
check_calls backup
docker exec "$pg" psql -U postgres -Atc "select count(*)=6 and count(distinct target)=6 from nxs_anomaly_notification_delivery_attempts where channel='call' and status='delivered'" |grep -qx t
