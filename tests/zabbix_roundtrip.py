"""Integration test for the disposable loopback-only Zabbix & Anomaly fixture."""

import http.cookiejar
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import socket
import struct
import sys
from threading import Thread
import time
import urllib.request

version, mode = sys.argv[1:]
client = urllib.request.build_opener(
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
)
root = "http://127.0.0.1:29871"
endpoint = "http://127.0.0.1:8080/api_jsonrpc.php"


def request(url, body=None):
    req = urllib.request.Request(
        url,
        json.dumps(body).encode() if body is not None else None,
        {"Content-Type": "application/json", "Origin": root},
    )
    with client.open(req, timeout=10) as res:
        return json.load(res)


def call(path, body=None):
    return request(root + "/api/v1/" + path, body)


def rpc(method, **params):
    data = dict(jsonrpc="2.0", method=method, params=params, id=1)
    if method not in ("apiinfo.version", "user.login"):
        data["auth"] = token
    response = request(endpoint, data)
    if "error" in response:
        raise RuntimeError(method, response["error"]["message"])
    return response["result"]


def wait(fn):
    for _ in range(150):
        try:
            if value := fn():
                return value
        except (OSError, ValueError):
            pass
        time.sleep(1)
    raise RuntimeError("timeout", fn.__name__)


def send(value):
    payload = dict(
        request="sender data",
        data=[dict(host="drill", key="ops.fail", value=str(value))],
    )
    data = json.dumps(payload).encode()
    with socket.create_connection(("127.0.0.1", 10051), 5) as conn:
        conn.sendall(b"ZBXD\1" + struct.pack("<Q", len(data)) + data)
        with conn.makefile("rb") as stream:
            header = stream.read(13)
            assert header[:5] == b"ZBXD\1"
            size = struct.unpack("<Q", header[5:])[0]
            assert size < 65536
            return "processed: 1" in json.loads(stream.read(size))["info"]


class LostResponse(BaseHTTPRequestHandler):
    """Drop the first successful response so Zabbix has to resend the event."""

    def log_message(self, *args):
        pass  # The webhook path contains a secret.

    def do_POST(self):
        assert self.path == "/event"
        body = self.rfile.read(int(self.headers["Content-Length"]))
        req = urllib.request.Request(
            root + "/integrations/v1/zabbix/" + key,
            body,
            {"Content-Type": "application/json"},
        )
        with urllib.request.urlopen(req, timeout=10) as res:
            assert res.status == 202
        attempts.append(json.loads(body))
        if len(attempts) > 1:
            self.send_response(202)
            self.end_headers()


wait(lambda: request(root + "/health")["db_ok"])
call(
    "auth/login",
    dict(
        username="qaadmin", password=os.environ["NXS_ANOMALY_BOOTSTRAP_ADMIN_PASSWORD"]
    ),
)
route = Path("/qa/route.json")
if mode == "setup":
    release = wait(lambda: rpc("apiinfo.version"))
    assert release.startswith(version + ".")
    print("Zabbix", release)
    token = rpc("user.login", username="Admin", password="zabbix")
    rpc(
        "configuration.import",
        format="json",
        rules=dict(mediaTypes=dict(createMissing=True, updateExisting=True)),
        source=Path("/qa/media.json").read_text(),
    )
    user = call(
        "users",
        dict(
            name="Operator",
            username="operator",
            role="responder",
            on_duty=True,
            notification_targets=[dict(type="log", target="local")],
        ),
    )
    chain = call(
        "escalation-chains",
        dict(name="chain", steps=[dict(kind="NOTIFY_USER", user_ids=[user["id"]])]),
    )
    src = call("integrations", dict(name="test", default_chain_id=chain["id"]))
    route.write_text(
        json.dumps(
            {src["id"]: dict(url=endpoint, token=token, legacyAuth=version == "6.0")}
        )
    )
    Path("/qa/key").write_text(src["key"])
else:
    token = next(iter(json.loads(route.read_text()).values()))["token"]
    key = Path("/qa/key").read_text()
    attempts = []
    proxy = HTTPServer(("127.0.0.1", 0), LostResponse)
    Thread(target=proxy.serve_forever, daemon=True).start()
    host = rpc(
        "host.create",
        host="drill",
        groups=[dict(groupid=rpc("hostgroup.get", output=["groupid"])[0]["groupid"])],
    )["hostids"][0]
    rpc(
        "item.create",
        hostid=host,
        name="drill",
        key_="ops.fail",
        type=2,
        value_type=3,
        delay="0",
    )
    trigger = rpc(
        "trigger.create",
        description="isolated failure",
        expression="last(/drill/ops.fail)=1",
        priority=5,
        tags=[dict(tag="team", value="oncall")],
    )["triggerids"][0]

    media = rpc("mediatype.get", filter=dict(name="nxs-anomaly"))[0]["mediatypeid"]
    uid = rpc("user.get", filter=dict(username="Admin"))[0]["userid"]
    rpc(
        "user.update",
        userid=uid,
        medias=[
            dict(
                mediatypeid=media,
                sendto=f"http://127.0.0.1:{proxy.server_port}/event",
                active=0,
                severity=63,
                period="1-7,00:00-24:00",
            )
        ],
    )
    op = dict(
        operationtype=0,
        opmessage_usr=[dict(userid=uid)],
        opmessage=dict(default_msg=1, mediatypeid=media),
    )
    rpc(
        "action.create",
        name="drill",
        eventsource=0,
        status=0,
        filter=dict(
            evaltype=0, conditions=[dict(conditiontype=1, operator=0, value=host)]
        ),
        operations=[op],
        recovery_operations=[op],
    )
    wait(lambda: send(1))
    event = wait(lambda: rpc("event.get", objectids=[trigger], value=1))[0]["eventid"]
    wait(lambda: len(attempts) >= 2)
    assert attempts[0] == attempts[1] and attempts[0]["event_id"] == event
    (group,) = wait(lambda: call("alert-groups")["items"])
    assert group["status"] == "open" and group["severity"] == "critical"
    call("alert-groups/" + group["id"] + "/acknowledge", {})
    select = "select_acknowledges" if version == "6.0" else "selectAcknowledges"
    updates = wait(
        lambda: rpc("event.get", eventids=[event], **{select: "extend"})[0][
            "acknowledges"
        ]
    )
    assert len(updates) == 1 and group["id"] in updates[0]["message"]
    assert send(0)
    wait(lambda: call("alert-groups/" + group["id"])["status"] == "resolved")
    assert send(1)
    groups = wait(
        lambda: items if len(items := call("alert-groups")["items"]) >= 2 else None
    )
    assert len(groups) == 2 and sorted(g["status"] for g in groups) == [
        "open",
        "resolved",
    ]
    assert send(0)
    wait(lambda: all(g["status"] == "resolved" for g in call("alert-groups")["items"]))
    proxy.shutdown()
    proxy.server_close()
    print("Lost response, resend, reverse ACK, recovery and reopen passed")
