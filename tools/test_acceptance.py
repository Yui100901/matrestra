import json
import unittest
from pathlib import Path

from acceptance import evidence, fixtures, isolated, scenarios, valid


class BaselineTest(unittest.TestCase):
    def test_scope_and_counterexamples(self):
        cases = scenarios()
        ids = {c["id"] for c in cases}
        self.assertEqual(len(ids), len(cases))
        self.assertTrue({"R1", "R2", "R3", "R4", "R5", "R6", "R7", "U1", "U2", "U3"} <= ids)
        for c in cases:
            self.assertTrue(all(c.values()), c)
            self.assertNotEqual(c["expect"], c["counterexample"])
            self.assertTrue(all(int(i) in range(5, 51) for i in c["issues"].split(",")))

    def test_status_requires_evidence(self):
        row = evidence(scenarios()[0])
        for status in ("pass", "fail", "unknown", "not_applicable", "untested"):
            self.assertFalse(valid(dict(row, status=status)))
        self.assertTrue(valid(dict(row, reason="missing dependency")))
        done = {k: v or "example" for k, v in row.items()}
        self.assertTrue(valid(dict(done, status="pass", steps=["compare"])))
        self.assertFalse(valid(dict(done, status="pass", trace=None)))

    def test_published_records(self):
        # Check structure only. Never infer business success from a populated report.
        directory = Path(__file__).resolve().parents[1] / "docs" / "verification"
        reports = sorted(directory.glob("p[0-9]*.json"))
        self.assertTrue(reports, "missing published evidence")
        for report in reports:
            rows = json.loads(report.read_text(encoding="utf-8"))
            self.assertIsInstance(rows, list)
            self.assertTrue(rows, report.name)
            for row in rows:
                self.assertIsInstance(row, dict)
                with self.subTest(report=report.name, case=row.get("case")):
                    self.assertTrue(row.get("case"))
                    self.assertTrue(row.get("issues"))
                    self.assertTrue(valid(row))
                    if row["status"] in ("pass", "fail"):
                        self.assertRegex(row["commit"], r"^[0-9a-f]{40}\Z")
                        self.assertIsInstance(row["build"], dict)
                        for artifact, digest in row["build"].items():
                            self.assertTrue(artifact)
                            self.assertRegex(digest, r"^[0-9a-f]{64}\Z")

    def test_isolation(self):
        f = fixtures()
        self.assertEqual([len(f[k]) for k in ("spaces", "team", "applications", "rooms")], [2, 5, 2, 10])
        self.assertEqual(len(set(sum(f["rooms"].values(), []))), 50)
        self.assertEqual(f["rooms"]["room-01"],
                         ["probe-01", "light-01", "side-a-01", "side-b-01", "fan-01"])
        self.assertEqual(f["lighting"]["offline"], ["side-b-01"])
        self.assertEqual(f["applications"], {"tablet": ["room-01"], "wall": ["room-02"]})
        self.assertEqual(f["lighting"]["max_brightness"], {"tablet": 70, "wall": 40})
        temperatures = f["thermal"]["first_c"]
        self.assertEqual(len(temperatures), len(f["rooms"]))
        self.assertEqual([n for n in temperatures if n > f["thermal"]["above_c"]], [31])
        self.assertEqual((len(f["license"]["instances"]), f["license"]["seats"]), (3, 2))
        with isolated() as (root, databases, ids):
            self.assertEqual(len(set(ids.values())), 5)
            self.assertTrue(all(not path.exists() for path in databases.values()))
            self.assertEqual((root / "source/version.txt").read_text(), "B\n")
            with isolated() as (other, _, fresh):
                self.assertNotEqual(root, other)
                self.assertFalse(set(ids.values()) & set(fresh.values()))
        self.assertFalse(root.exists())
        self.assertFalse(other.exists())


if __name__ == "__main__":
    unittest.main()
