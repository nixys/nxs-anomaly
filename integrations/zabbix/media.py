"""Generate an importable webhook media type for Zabbix 6.0 or 7.0."""
import json
from pathlib import Path
import sys

version, = sys.argv[1:]
if version not in ("6.0", "7.0"):
    sys.exit("expected 6.0 or 7.0")
media = dict(name="nxs-anomaly", type="WEBHOOK",
             script=Path(__file__).with_name("webhook.js").read_text(),
             parameters=[dict(name=k, value=v) for k, v in {
                 "endpoint": "{ALERT.SENDTO}", "event": "{EVENT.ID}", "state": "{ALERT.SUBJECT}",
                 "name": "{EVENT.NAME}", "severity": "{EVENT.NSEVERITY}", "host": "{HOST.HOST}",
                 "tags": "{EVENT.TAGSJSON}",
             }.items()],
             message_templates=[dict(event_source="TRIGGERS", operation_mode=mode, subject=subject, message="{EVENT.NAME}")
                                for mode, subject in (("PROBLEM", "1"), ("RECOVERY", "0"))])
out = {"version": version, "media_types": [media]}
if version == "6.0":
    out["date"] = "2026-12-29T00:00:00Z"
json.dump({"zabbix_export": out}, sys.stdout, indent=2)
