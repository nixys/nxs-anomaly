import json
from pathlib import Path
import runpy
import unittest

check = runpy.run_path(str(Path(__file__).with_name("paging-canary.py")))["check"]


class CanaryTest(unittest.TestCase):
    def test_backup_only_on_missing_ack(self):
        for ack in (True, False):
            sent = []

            def send(url, body=None, key=None, timeout=10):
                if body:
                    self.assertIsNone(key)
                    sent.append(url)
                    return json.dumps({"group": {"id": "grp_1"}})
                self.assertEqual(key, "read")
                return json.dumps({"id": "grp_1", "acknowledged_at": "now" if ack else None})

            result = check("https://a/hook", "read", "https://b/hook", 0.02, send)
            self.assertEqual(result["ack"], ack)
            self.assertEqual(len(sent), 1 if ack else 2)

    def test_bad_read_response_still_pages_backup(self):
        for row in (None, [], "unavailable", {"acknowledged_at": "now"}, {"id": "grp_other", "acknowledged_at": "now"}):
            with self.subTest(row=row):
                backup = []

                def send(url, body=None, key=None, timeout=10):
                    if url == "https://b/hook":
                        self.assertIsNone(key)
                        backup.append(body)
                        return b""
                    if body:
                        return json.dumps({"group": {"id": "grp_1"}})
                    return json.dumps(row)

                result = check("https://a/hook", "read", "https://b/hook", 1, send)
                self.assertFalse(result["ack"])
                self.assertEqual(len(backup), 1)
                self.assertEqual(backup[0]["dedupe_key"], result["marker"])
