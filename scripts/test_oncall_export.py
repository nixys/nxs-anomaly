import datetime as dt
import json
from pathlib import Path
import runpy
import unittest
from unittest.mock import patch

api = runpy.run_path(str(Path(__file__).with_name("oncall-export.py")))


class APIExportTest(unittest.TestCase):
    def setUp(self):
        self.items = {
            "schedules": {"schedule": dict(id="schedule", type="calendar", shifts=["shift"], team_id="team")},
            "on_call_shifts": {"shift": dict(id="shift", type="rolling_users", rolling_users=[["u1"], ["u2"]],
                                            start="2026-01-01T00:00:00Z", frequency="daily", duration=86400)},
            "escalation_chains": {"chain": dict(id="chain", team_id="team")},
            "escalation_policies": {"notify": dict(id="notify", type="notify_on_call_from_schedule",
                                                   notify_on_call_from_schedule="schedule",
                                                   escalation_chain_id="chain", position=0)},
            "integrations": {"hook": dict(id="hook", type="webhook", team_id="team", link="secret",
                                          default_route={"escalation_chain_id": "chain"})},
            "routes": {},
        }

    def snapshot(self):
        return api["export"](self.items.__getitem__, "staging", "team")

    def test_compare_and_privacy(self):
        snapshot = self.snapshot()
        self.assertNotIn("secret", json.dumps(snapshot))
        segments = []
        start = dt.datetime.fromisoformat("2026-01-01T00:00:00Z")
        for day in range(30):
            segments.append(dict(start=start.isoformat(), end=(start + dt.timedelta(days=1)).isoformat(),
                                 user_ids=[["user1", "user2"][day % 2]]))
            start += dt.timedelta(days=1)
        plan = dict(objects=[dict(type="schedules", id="s", name="staging/team/schedule", coverage=segments),
                             dict(type="integrations", name="staging/team/hook", routes=[dict(is_default=True, escalation_chain_id="c")]),
                             dict(type="escalation_chains", name="staging/team/chain", id="c", steps=[dict(kind="NOTIFY_SCHEDULE", schedule_id="s")])])
        mapping = {"Users": {"team/u1": "user1", "team/u2": "user2"}}
        self.assertEqual(api["compare"](snapshot, plan, mapping)["days"], 30)
        segments[4]["user_ids"] = ["other"]
        with self.assertRaises(ValueError):
            api["compare"](snapshot, plan, mapping)

    def test_loss_matrix(self):
        self.items["routes"]["custom"] = dict(id="custom", integration_id="hook")
        self.items["schedules"]["schedule"]["ical_url_overrides"] = "secret"
        with self.assertRaises(ValueError) as err:
            self.snapshot()
        self.assertEqual(len(json.loads(str(err.exception))["blocked"]), 2)
        self.assertNotIn("secret", str(err.exception))

    def test_pagination_never_forwards_auth(self):
        with patch("urllib.request.build_opener") as opener:
            read = opener.return_value.open.return_value.__enter__.return_value.read
            read.return_value = json.dumps(dict(results=[], next="https://other.invalid/", count=0))
            with self.assertRaises(ValueError):
                api["fetch"]("https://oncall.invalid", "routes", "token")
            self.assertEqual(opener.return_value.open.call_count, 1)
