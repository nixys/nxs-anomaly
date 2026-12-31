#!/usr/bin/env python3
"""Read Grafana OnCall OSS API v1 and verify a local oncall-check plan without paging."""
import argparse
import datetime as dt
import json
import os
from pathlib import Path
import runpy
import sys
import urllib.parse as url
import urllib.request as http
from zoneinfo import ZoneInfo

convert = runpy.run_path(str(Path(__file__).with_name("oncall-terraform.py")))["convert"]


class NoRedirect(http.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def fetch(root, kind, token):
    endpoint = root.rstrip("/") + "/api/v1/" + kind + "/"
    if url.urlsplit(endpoint).scheme != "https" or not token:
        raise ValueError("HTTPS and ONCALL_TOKEN required")
    opener = http.build_opener(NoRedirect)
    page = endpoint
    items = {}
    seen = set()
    while page:
        if page.partition("?")[0] != endpoint or page in seen or len(seen) >= 500:
            raise ValueError("invalid pagination")
        seen.add(page)
        req = http.Request(page, headers={"Authorization": token})
        with opener.open(req, timeout=20) as response:
            data = json.loads(response.read(8 << 20))
        for item in data["results"]:
            if item["id"] in items:
                raise ValueError("non-unique source ID")
            items[item["id"]] = item
        page = url.urljoin(endpoint, data["next"]) if data["next"] else None
    if len(items) != data["count"]:
        raise ValueError("source changed during export")
    return items


def populated(v):
    if isinstance(v, dict):
        return any(map(populated, v.values()))
    return bool(v)


def export(get, source, team):
    problems, resources = [], []

    def add(kind, obj):
        resources.append(dict(type="grafana_oncall_" + kind, mode="managed", values=obj))

    def select(kind):
        return {k: v for k, v in get(kind).items() if v.get("team_id") == team}

    shifts = get("on_call_shifts")
    for key, s in select("schedules").items():
        if s["type"] != "calendar" or s.get("ical_url_overrides") or len(s["shifts"]) != 1:
            problems.append([key, "unsupported schedule or overrides"])
            continue
        sh = shifts[s["shifts"][0]]
        if sh.get("team_id") not in (team, None) or sh["type"] != "rolling_users":
            problems.append([key, "unsupported or foreign shift"])
            continue
        add("schedule", s)
        add("on_call_shift", sh)
    chains = select("escalation_chains")
    for chain in chains.values():
        add("escalation_chain", chain)
    for rule in get("escalation_policies").values():
        if rule["escalation_chain_id"] in chains:
            if rule["type"] not in ("notify_persons", "notify_on_call_from_schedule") or rule.get("important"):
                problems.append([rule["id"], "unsupported escalation"])
            add("escalation", rule)
    integrations = select("integrations")
    for route in get("routes").values():
        if route["integration_id"] in integrations and not route.get("is_the_last_route"):
            problems.append([route["id"], "custom route"])
    for key, obj in integrations.items():
        default = obj.get("default_route") or {}
        if obj["type"] != "webhook" or populated(obj.get("templates")) or populated(default.get("slack")) or default.get("escalation_chain_id") not in chains:
            problems.append([key, "templates, channels or route require review"])
        add("integration", dict(id=key, type="webhook", default_route=[default]))
    if not resources:
        problems.append([team, "empty team or insufficient API access"])
    if problems:
        raise ValueError(json.dumps({"blocked": problems}))
    return convert(dict(values=dict(root_module=dict(resources=resources))), source, team)


def compare(snapshot, plan, mapping):
    """Check all rotation boundaries, including missing segments, against a plan."""
    team, = snapshot["teams"]
    expected = {snapshot["source"] + "/" + team["id"] + "/" + s["id"]: s for s in team["schedules"]}
    errors = []
    for obj in plan["objects"]:
        if obj["type"] != "schedules":
            continue
        s = expected.pop(obj["name"])
        zone = ZoneInfo(s["zone"])
        anchor = dt.datetime.fromisoformat(s["anchor"]).astimezone(zone)
        segments = obj["coverage"]
        start = dt.datetime.fromisoformat(segments[0]["start"])
        cursor = start
        window_end = start + dt.timedelta(days=30)
        step = dt.timedelta(**{s["unit"]: s["interval"]})
        for row in segments:
            a, b = [dt.datetime.fromisoformat(row[k]) for k in ("start", "end")]
            local = a.astimezone(zone)
            pos = (local - anchor) // step
            user = s["users"][pos % len(s["users"])]
            boundary = (anchor + (pos + 1) * step).astimezone(dt.timezone.utc)
            if a != cursor or b <= a or (len(set(s["users"])) > 1 and b > boundary) or row["user_ids"] != [mapping["Users"][team["id"] + "/" + user]]:
                errors.append([s["id"], row["start"]])
            cursor = b
        if cursor != window_end:
            errors.append([s["id"], "incomplete 30 days"])
    if expected or errors:
        raise ValueError(json.dumps({"missing": sorted(expected), "mismatch": errors}))
    prefix = snapshot["source"] + "/" + team["id"] + "/"
    objects = {(v["type"], v["name"]): v for v in plan["objects"]}
    routes = team["routes"]
    if len(routes) != len(team["integrations"]) or len(objects) != len(team["schedules"]) + len(routes) + len(team["chains"]):
        raise ValueError("incomplete route set")
    for route in routes:
        hook = objects["integrations", prefix + route["integration"]]
        target, = hook["routes"]
        chain = objects["escalation_chains", prefix + route["chain"]]
        if not target["is_default"] or target["escalation_chain_id"] != chain["id"]:
            raise ValueError("default route mismatch")
    for chain in team["chains"]:
        actual = objects["escalation_chains", prefix + chain["id"]]["steps"]
        for before, after in zip(chain["steps"], actual, strict=True):
            if before["kind"] == "NOTIFY_SCHEDULE":
                valid = after["schedule_id"] == objects["schedules", prefix + before["target"]]["id"]
            else:
                valid = after["user_ids"] == [mapping["Users"][team["id"] + "/" + before["target"]]]
            if before["kind"] != after["kind"] or not valid:
                raise ValueError("escalation target mismatch")
    return {"days": 30, "schedules": len(team["schedules"]), "default_routes": len(routes)}


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=["export", "compare"])
    parser.add_argument("args", nargs=3)
    cli = parser.parse_args()
    try:
        if cli.action == "export":
            root, alias, team = cli.args
            result = export(lambda k: fetch(root, k, os.environ["ONCALL_TOKEN"]), alias, team)
        else:
            result = compare(*(json.loads(Path(p).read_text()) for p in cli.args))
        json.dump(result, sys.stdout, sort_keys=True)
    except (OSError, KeyError, TypeError, IndexError, ValueError) as error:
        sys.exit("blocked import: " + (str(error) if type(error) is ValueError else type(error).__name__))
