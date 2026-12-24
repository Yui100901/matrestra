"""Offline invariants for the checked-in source facts."""
import csv
import unittest
from collections import Counter
from pathlib import Path


class InventoryTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        index = Path(__file__).resolve().parents[1] / "docs/sources/index.tsv"
        with index.open(encoding="utf-8", newline="") as data:
            cls.rows = list(csv.DictReader(data, delimiter="\t"))

    def test_complete(self):
        for row in self.rows:
            self.assertTrue(all(row.values()), row)
            self.assertRegex(row["位置"], r"^[^:]+:[1-9]\d*$")
            self.assertIn(row["处置"], {"合并重写", "淘汰", "提取", "延期"})
            self.assertIn(int(row["复验"]), range(5, 51))
        for repo, expected in (("veyops", 566), ("nexus-core", 99)):
            http = [r["旧入口"] for r in self.rows if r["来源"] == repo and r["类别"] == "http"]
            self.assertEqual(len(http), expected)
            self.assertEqual(len(set(http)), expected)
        kinds = Counter(r["类别"] for r in self.rows if r["来源"] == "veyops")
        for name, count in dict(module=21, timer=25, subscription=13, task=10, tool=28, ui=27).items():
            self.assertEqual(kinds[name], count)

    def test_conflicts(self):
        for name, owner in {
            "POST /access/heartbeat": "licenses",
            "POST /api/v1/access/approvals/{id}/decision": "delivery",
            "POST /control-commands/:id/complete": "actions",
            "POST /api/v1/nodes/{id}/identities": "identity",
            "GET /license-keys/:key": "无",
        }.items():
            self.assertEqual([r["目标"] for r in self.rows if r["旧入口"] == name], [owner])


if __name__ == "__main__":
    unittest.main()
