import json
import unittest

from recovery import PREFIX, REQUIRED, report


class RecoveryEvidence(unittest.TestCase):
    def setUp(self):
        self.rows = [{"Package": package, "Test": test, "Action": "pass"} for package, test in REQUIRED]
        samples = {
            "TestRecoverySnapshotInFlightEffects": ["backup and verify 170ms, modules 14",
                                                   "restore and open isolated 0.75s"],
            "TestRecoverySnapshotWALAndPageLimit": ["reopened 555000-byte WAL in 563µs"],
            "TestRecoverySnapshotServerExit": ["matrestra-test-restart 1.222s"],
        }
        for test, lines in samples.items():
            for line in lines:
                self.rows.append({"Package": PREFIX + ("platform/store" if "WAL" in test else "host"),
                                  "Test": test, "Action": "output", "Output": "case.go:42: " + line + "\n"})

    def check(self, rows):
        return report(json.dumps(r) for r in rows)

    def test_only_expected_output(self):
        result = self.check(self.rows + [{**self.rows[0], "Action": "output", "Output": "private log"}])
        self.assertEqual(len(result["passed"]), 39)
        self.assertEqual(result["measurements"]["wal_reopen"], ("555000", "563µs"))
        self.assertNotIn("private", json.dumps(result))

    def test_no_partial_or_skipped_result(self):
        for rows in (self.rows[1:], self.rows[:-1], self.rows + self.rows[:1],
                     [{**self.rows[0], "Package": "other"}] + self.rows[1:],
                     self.rows + [{"Action": "fail"}], self.rows + [{"Action": "skip", "Test": "new/case"}],
                     self.rows + [{**self.rows[-1]}]):
            with self.assertRaises(ValueError):
                self.check(rows)
