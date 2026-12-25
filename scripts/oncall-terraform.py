#!/usr/bin/env python3
"""Read terraform show -json on stdin. Emit a credential-free oncall-oss/v1 snapshot."""
import datetime as dt
import json
import sys
from zoneinfo import ZoneInfo


def resources(module):
    yield from module.get("resources", [])
    for child in module.get("child_modules", []):
        yield from resources(child)


def convert(state, source, team):
    groups = {}
    for item in resources(state["values"]["root_module"]):
        kind = item["type"].removeprefix("grafana_oncall_")
        if kind == item["type"] or item["mode"] != "managed":
            continue
        if kind not in ("schedule", "on_call_shift", "escalation_chain", "escalation", "integration"):
            raise ValueError(f"unsupported managed resource {kind}")
        v = item["values"]
        if v.get("team_id") and v["team_id"] != team:
            raise ValueError("use one team's state per import")
        bucket = groups.setdefault(kind, {})
        if v["id"] in bucket:
            raise ValueError(f"duplicate {kind} ID")
        bucket[v["id"]] = v
    users = set()
    target = dict(id=team, schedules=[], chains=[], integrations=[], routes=[], overrides=[])
    shifts = groups.get("on_call_shift", {}).copy()
    for key, s in groups.get("schedule", {}).items():
        refs = s["shifts"]
        if len(refs) != 1:
            raise ValueError(f"{key}: expected one rolling shift")
        sh = shifts.pop(refs[0])
        if sh["type"] != "rolling_users" or any(sh.get(k) for k in (
                "by_day", "by_month", "by_monthday", "by_month_day", "by_weekno", "by_year_day",
                "week_start", "until", "end", "count", "users")):
            raise ValueError(f"{key}: unsupported recurrence")
        people = sh["rolling_users"]
        if not people or any(len(row) != 1 for row in people):
            raise ValueError(f"{key}: one participant per rotation slot required")
        unit, seconds = {"daily": ("days", 86400), "weekly": ("weeks", 604800),
                         "hourly": ("hours", 3600)}[sh["frequency"]]
        interval = sh.get("interval") or 1
        if sh["duration"] != interval * seconds:
            raise ValueError(f"{key}: non-continuous shifts must be reviewed manually")
        zone = sh.get("time_zone") or s.get("time_zone") or "UTC"
        anchor = dt.datetime.fromisoformat(sh["start"].replace("Z", "+00:00"))
        if anchor.tzinfo is None:
            anchor = anchor.replace(tzinfo=ZoneInfo(zone))
            if anchor.utcoffset() != anchor.replace(fold=1).utcoffset():
                raise ValueError(f"{key}: ambiguous or skipped local handoff")
        offset = sh.get("start_rotation_from_user_index") or 0
        if not 0 <= offset < len(people):
            raise ValueError("invalid initial participant")
        ids = [row[0] for row in people[offset:] + people[:offset]]
        users.update(ids)
        target["schedules"].append(dict(id=key, zone=zone, start="00:00", end="00:00",
                                        anchor=anchor.isoformat(), unit=unit, interval=interval, users=ids))
    if shifts:
        raise ValueError("unreferenced shifts")
    rules = groups.get("escalation", {}).copy()
    for key in groups.get("escalation_chain", {}):
        steps = []
        for v in sorted(list(rules.values()), key=lambda x: x["position"]):
            if v["escalation_chain_id"] != key:
                continue
            if v.get("important"):
                raise ValueError("important policy requires manual review")
            if v["type"] == "notify_persons" and len(v["persons_to_notify"]) == 1:
                kind, ref = "NOTIFY_USER", v["persons_to_notify"][0]
                users.add(ref)
            elif v["type"] == "notify_on_call_from_schedule":
                kind, ref = "NOTIFY_SCHEDULE", v["notify_on_call_from_schedule"]
            else:
                raise ValueError(f"unsupported escalation step {v['id']}")
            steps.append(dict(id=v["id"], kind=kind, target=ref))
            del rules[v["id"]]
        target["chains"].append(dict(id=key, steps=steps))
    if rules:
        raise ValueError("unreferenced escalation steps")
    for key, v in groups.get("integration", {}).items():
        if v["type"] != "webhook" or len(v["default_route"]) != 1 or v.get("templates"):
            raise ValueError(f"{key}: only plain webhooks with one default route supported")
        target["integrations"].append(dict(id=key, template="webhook"))
        target["routes"].append(dict(id=key, integration=key, chain=v["default_route"][0]["escalation_chain_id"]))
    # The target mapping is mandatory. Source contact credentials are never copied.
    target["users"] = [dict(id=user, contact=True) for user in sorted(users)]
    return dict(format="oncall-oss/v1", source=source, teams=[target])


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit("usage: oncall-terraform.py SOURCE TEAM_ID < state.json")
    try:
        json.dump(convert(json.load(sys.stdin), *sys.argv[1:]), sys.stdout, sort_keys=True)
    except (ValueError, KeyError, TypeError, IndexError) as error:
        sys.exit(f"blocked import: {error}")
