"""Check the public summaries without treating them as the original observations."""
import json
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from capacity import budget, plan

ROOT = Path(__file__).resolve().parents[1] / "docs" / "verification" / "capacity-20261231"


def load(name):
    return json.loads((ROOT / (name + ".json")).read_text(encoding="utf-8"))


class CapacityReports(unittest.TestCase):
    def test_interrupted_runs_remain_separate(self):
        for revision, sizes, stopped, wave in (("c7060be3", [20, 40], "short", 0),
                                               ("7804c230", [20, 40, 100], "mixed", 1)):
            example = load(revision)
            self.assertTrue(example["commit"].startswith(revision))
            failure = example["interrupted"]
            self.assertFalse(failure["complete"] or failure["deployment_approved"])
            self.assertEqual(failure["mode"], stopped)
            self.assertEqual(failure["wave"], wave)
            self.assertGreater(failure["p95_ns"], 1_000_000_000)
            self.assertLess(wave + 1, failure["expected_waves"])
            self.assertRegex(failure["raw_sha256"], r"^[0-9a-f]{64}$")
            self.assertLess(failure["wave_ms"], example["mixed_repeat"]["reports"][0]["start_ms"])
            for key, tiers in (("short", sizes), ("mixed_repeat", [20])):
                snapshot = example[key]
                self.assertEqual(snapshot["evidence"], "short-only")
                self.assertFalse(snapshot["deployment_approved"])
                self.assertEqual([r["clients"] for r in snapshot["reports"]], tiers)
                for r in snapshot["reports"]:
                    self.assertEqual(r["build"], failure["build"])
                    self.assertEqual(r["unexpected"], 0)
                    goal = plan(r["clients"], snapshot["mode"])
                    self.assertEqual({k: r[k] for k in goal}, goal)
                    self.assertEqual(len(r["by_wave"]), goal["waves"])
                    self.assertEqual(sum(w["count"] for w in r["by_wave"]), goal["heartbeats"])
                    self.assertEqual(sum(w["renewals"] for w in r["by_wave"]), goal["renewals"])
                    self.assertEqual(r["added_seconds"], 60 * goal["renewals"])
                    for w in r["by_wave"]:
                        self.assertEqual(w["seats"], goal["clients"])
                        self.assertLessEqual(w["p95_ms"], 1000)
                        self.assertLessEqual(w["p99_ms"], 3000)

    def test_budget_and_independent_process_results(self):
        measured = load("budget")
        source = load("7804c230")["short"]
        with patch("capacity.verify", return_value=source), \
             patch("capacity.shutil.disk_usage", return_value=SimpleNamespace(free=measured["available_bytes"])):
            self.assertEqual(budget(ROOT, ROOT), measured)
        self.assertTrue(all(t["shortfall_bytes"] > 0 for t in measured["tiers"]))
        drills = load("restarts")
        self.assertEqual(len(drills), 3)
        self.assertEqual(len({r["sha256"] for r in drills}), 3)
        for r in drills:
            self.assertEqual(r["evidence"], "loopback-process-only")
            self.assertFalse(r["deployment_approved"])
            self.assertEqual((r["renewals"], r["added_seconds"], r["replays"]), (1, 60, 2))
            for key, affected in (("host", 3), ("broker", 1)):
                fault = r["recovery"][key]
                self.assertEqual(fault["affected"], affected)
                self.assertEqual((fault["persistent_seats"], fault["restored_seats"]), (2, 2))
                self.assertLessEqual(fault["recovered_ms"], 60_000)
