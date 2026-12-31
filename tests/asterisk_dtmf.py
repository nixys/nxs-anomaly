"""Client for the network-isolated fixture in asterisk_dtmf.sh."""

import http.cookiejar
import json
import os
import sys
import time
import urllib.request

root = "http://127.0.0.1:29871"
client = urllib.request.build_opener(
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
)


def call(path, body=None):
    raw = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(
        root + path, raw, {"Content-Type": "application/json", "Origin": root}
    )
    with client.open(request, timeout=10) as response:
        return json.loads(response.read() or "{}")


for _ in range(60):
    try:
        if call("/health")["db_ok"]:
            break
    except OSError:
        pass
    time.sleep(1)
else:
    raise RuntimeError("API not ready")

call(
    "/api/v1/auth/login",
    dict(
        username="qaadmin", password=os.environ["NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD"]
    ),
)
groups = []
primary = sys.argv[1] == "primary"
cases = ("primary",) if primary else ("accept", "silence", "busy", "wrong", "late")
for index, case in enumerate(cases):
    phone = "+1202555010" + str(5 if primary else index)
    user = call(
        "/api/v1/users",
        dict(
            name=case,
            username=case,
            role="responder",
            phone=phone,
            on_duty=True,
            notification_targets=[dict(type="call", target=phone)],
        ),
    )
    chain = call(
        "/api/v1/escalation-chains",
        dict(name=case, steps=[dict(kind="NOTIFY_USER", user_ids=[user["id"]])]),
    )
    source = call("/api/v1/integrations", dict(name=case, default_chain_id=chain["id"]))
    group = call(
        "/integrations/v1/zabbix/" + source["key"],
        dict(event_id="123", value=1, severity=5, name=case),
    )["group"]
    groups.append(group["id"])

assert len(set(groups)) == len(cases)
time.sleep(12 if primary else 25)
states = [call("/api/v1/alert-groups/" + group)["status"] for group in groups]
assert states == ["acknowledged"] + ["open"] * (len(groups) - 1), states
print(sys.argv[1], "passed", dict(zip(cases, states)))
