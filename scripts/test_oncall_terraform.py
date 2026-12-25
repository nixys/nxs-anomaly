import json
from pathlib import Path
import runpy
import unittest

convert = runpy.run_path(str(Path(__file__).with_name("oncall-terraform.py")))["convert"]


class TerraformImportTest(unittest.TestCase):
    def setUp(self):
        self.shift = dict(id="day", type="rolling_users", rolling_users=[["u1"], ["u2"]],
                          frequency="daily", duration=86400, start="2026-01-01T00:00:00Z",
                          start_rotation_from_user_index=1)
        self.items = [
            ("schedule", dict(id="primary", shifts=["day"])),
            ("on_call_shift", self.shift),
            ("escalation_chain", dict(id="chain")),
            ("escalation", dict(id="rule", escalation_chain_id="chain", position=1,
                                type="notify_on_call_from_schedule", notify_on_call_from_schedule="primary")),
            ("integration", dict(id="hook", type="webhook", default_route=[dict(escalation_chain_id="chain")],
                                 link="https://example.org/secret")),
        ]

    def snapshot(self):
        resources = [dict(type="grafana_oncall_" + k, mode="managed", values=v) for k, v in self.items]
        return convert(dict(values=dict(root_module=dict(child_modules=[dict(resources=resources)]))), "grafana", "ops")

    def test_rotation_and_secrets(self):
        result = self.snapshot()
        team = result["teams"][0]
        self.assertEqual(team["schedules"][0]["users"], ["u2", "u1"])
        self.assertEqual(team["routes"][0]["chain"], "chain")
        self.assertNotIn("secret", json.dumps(result))

    def test_reject_partial_conversion(self):
        for key, value in [("duration", 60), ("by_day", ["MO"]), ("rolling_users", [["a", "b"]]),
                           ("team_id", "other")]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                self.shift[key] = value
                try:
                    self.snapshot()
                finally:
                    self.setUp()
