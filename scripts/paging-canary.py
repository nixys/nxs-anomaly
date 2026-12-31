#!/usr/bin/env python3
"""Page a dedicated test integration and use a separate alarm if human ACK is missing."""
import http.client
import json
import os
import re
import sys
import time
import urllib.parse
import urllib.request
import uuid


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def request(url, body=None, key=None, timeout=10):
    if urllib.parse.urlsplit(url).scheme != "https":
        raise ValueError("HTTPS required")
    req = urllib.request.Request(url, data=json.dumps(body).encode() if body else None)
    if body:
        req.add_header("Content-Type", "application/json")
    if key:
        req.add_header("X-API-Key", key)
    with urllib.request.build_opener(NoRedirect).open(req, timeout=timeout) as response:
        return response.read(2 << 20)


def check(primary, reader, backup, deadline, send=request):
    marker = "canary-" + uuid.uuid4().hex
    start = time.monotonic()
    event = dict(title="On-call drill " + marker, severity="critical", status="firing",
                 dedupe_key=marker, nxs_event_id=marker, labels={"drill": "true"})
    try:
        group = json.loads(send(primary, event))["group"]["id"]
        if not re.fullmatch("grp_[a-zA-Z0-9_-]+", group):
            raise ValueError("unknown group")
        read = urllib.parse.urljoin(primary, "/api/v1/alert-groups/" + group)
        while (remaining := deadline - (time.monotonic() - start)) > 0:
            row = json.loads(send(read, key=reader, timeout=min(remaining, 10)))
            if not isinstance(row, dict) or row.get("id") != group:
                raise ValueError("unexpected alert group")
            if row.get("acknowledged_at") and time.monotonic() - start <= deadline:
                return dict(ack=True, group=group, elapsed=round(time.monotonic() - start, 2))
            time.sleep(min(2, remaining))
    except (OSError, ValueError, KeyError, TypeError, http.client.HTTPException):
        pass
    send(backup, dict(event, title="Missed on-call drill " + marker))
    return dict(ack=False, fallback=True, marker=marker)


if __name__ == "__main__":
    try:
        result = check(os.environ["NXS_CANARY_URL"], os.environ["NXS_CANARY_READ_KEY"],
                       os.environ["NXS_CANARY_BACKUP_URL"], int(os.getenv("NXS_CANARY_SECONDS", "300")))
    except (KeyError, OSError, ValueError, TypeError, http.client.HTTPException):
        print("Canary configuration or fallback error", file=sys.stderr)
        sys.exit(2)
    print(json.dumps(result))
    sys.exit(0 if result["ack"] else 1)
