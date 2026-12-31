import json
import unittest

from installation_guards import incomplete, required, verify


class InstallationGuards(unittest.TestCase):
    def test_native_sets(self):
        self.assertEqual(len(required("Windows")), 37)
        self.assertEqual(len(required("Linux")), 52)
        self.assertLess(required("Windows"), required("Linux"))
        with self.assertRaises(ValueError):
            required("Unknown")

    def test_only_report_complete_passes(self):
        for system in ("Windows", "Linux"):
            rows = [dict(Package=p, Test=t, Action="pass") for p, t in sorted(required(system))]
            lines = [json.dumps(row) for row in rows]
            output = json.dumps(dict(rows[0], Action="output", Output="private fixture directory"))
            self.assertEqual(verify(system, [output] + lines),
                             {"system": system, "passed": [r["Test"] for r in rows]})
            for extra in ([], lines[1:2], [json.dumps(dict(rows[0], Package="other"))],
                          [json.dumps(dict(rows[0], Action="skip"))],
                          [lines[0], json.dumps(dict(rows[0], Action="fail"))]):
                with self.assertRaises(ValueError):
                    verify(system, lines[1:] + extra)

    def test_windows_report_cannot_stand_in_for_linux(self):
        lines = [json.dumps(dict(Package=p, Test=t, Action="pass")) for p, t in required("Windows")]
        with self.assertRaises(ValueError):
            verify("Linux", lines)

    def test_only_list_missing_known_names(self):
        rows = [dict(Package=p, Test=t, Action="pass") for p, t in sorted(required("Windows"))]
        lines = [json.dumps(row) for row in rows[1:]]
        self.assertEqual(incomplete("Windows", lines + [
            b"partial", b"123", json.dumps(dict(rows[0], Action="fail", Output="private")),
            json.dumps(dict(rows[0], Test="private")), json.dumps(dict(rows[0], Test=[])),
        ]), [rows[0]["Test"]])
