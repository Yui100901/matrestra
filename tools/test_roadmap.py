"""Check the #1 index against the local reports without inferring acceptance."""
import json
import re
import unittest
from collections import Counter, defaultdict
from graphlib import CycleError, TopologicalSorter
from pathlib import Path


DOCS = Path(__file__).resolve().parents[1] / "docs"
ROADMAP = (DOCS / "roadmap.md").read_text(encoding="utf-8")
# Final acceptance issues in #1 (0.3.1). P4 needs both approval and handover.
FINAL = {"P1": [11], "P2": [15], "P3": [20], "P4": [41, 43], "P5": [33], "P6": [46], "P7": [50]}


def rows(text, prefix):
    return [[cell.strip() for cell in line.split("|")[1:-1]]
            for line in text.splitlines() if line.startswith("| " + prefix)]


def issues(cell):
    if cell == "—":
        return []
    if not re.fullmatch(r"#\d+(?:、#\d+)*", cell):
        raise ValueError(cell)
    return [int(token[1:]) for token in cell.split("、")]


def report_issues(report):
    # The reports list owners in table rows or subheadings. P1 groups #2–#4.
    # Other references (including JSON case tags) may span several milestones.
    groups = re.findall(r"^(?:\| |### )\[?#(\d+)(?:–#(\d+))?", report, re.M)
    return {i for first, last in groups for i in range(int(first), int(last or first) + 1)
            if 2 <= i <= 50}


class RoadmapTest(unittest.TestCase):
    def check_items(self, text):
        items = rows(text, "M")
        self.assertEqual(len(items), 49)
        stages, owners, graph = Counter(), defaultdict(set), {}
        for number, (part, link, owner, deps, topic) in enumerate(items, 2):
            stage = part.split(".")[0]
            stages[stage] += 1
            self.assertEqual(part, f"{stage}.{stages[stage]}")
            self.assertEqual(link, f"[#{number}](https://github.com/Yui100901/matrestra/issues/{number})")
            self.assertRegex(owner, r"^\[P[1-7]\]$")
            owners[owner[1:-1]].add(number)
            self.assertTrue(topic)
            graph[number] = issues(deps)
            self.assertEqual(len(graph[number]), len(set(graph[number])), part)
            self.assertTrue(set(graph[number]) <= set(range(2, 51)), part)
        self.assertEqual(list(stages), [f"M{i}" for i in range(11)])
        self.assertEqual([i for i in graph if not graph[i]], [2])
        self.assertEqual(sum(map(len, graph.values())), 102)
        depth = {}
        for i in TopologicalSorter(graph).static_order():
            depth[i] = 1 + max((depth[j] for j in graph[i]), default=0)
        self.assertEqual(max(depth.values()), 30)
        self.assertEqual(set(graph[47]), {33, 42, 43})  # #46 only for installations with AI.
        self.assertEqual(owners["P7"], {42, 47, 48, 49, 50})
        return owners

    def check_reports(self, text, owners):
        summaries = rows(text, "P")
        self.assertEqual([r[0] for r in summaries], list(FINAL))
        for milestone, final, links, counts, scope in summaries:
            self.assertTrue(scope)
            self.assertEqual(issues(final), FINAL[milestone])
            self.assertTrue(set(FINAL[milestone]) <= owners[milestone])
            if milestone == "P7":
                self.assertIn("(containers.md#验收与复跑)", links)
                self.assertEqual(counts, "—")
                continue
            report = f"{milestone.lower()}-verification.md"
            records = f"verification/{milestone.lower()}.json"
            self.assertIn(f"({report})", links)
            self.assertIn(f"({records})", links)
            self.assertIn(f"[{milestone}]: {report}#", text)
            self.assertEqual(owners[milestone], report_issues((DOCS / report).read_text(encoding="utf-8")))
            data = json.loads((DOCS / records).read_text(encoding="utf-8"))
            totals = Counter(row["status"] for row in data)
            expected = [totals[s] for s in ("pass", "fail", "untested", "not_applicable")]
            self.assertEqual([int(n) for n in counts.split("/")], expected, milestone)
            self.assertEqual(sum(expected), len(data), milestone)

    def test_index(self):
        self.check_reports(ROADMAP, self.check_items(ROADMAP))

    def test_rejects_inconsistent_edits(self):
        for old, new, error in (
            ("#2、#3", "#2、#2", AssertionError),
            ("#2、#3", "#2、#51", AssertionError),
            ("#2、#3", "#2、#5", CycleError),
            ("#33、#42、#43", "#33、#46、#43", AssertionError),
            ("[P7] | #40、#41", "[P4] | #40、#41", AssertionError),
            ("#41、#43", "#43", AssertionError),
            ("11 / 0 / 4 / 0", "15 / 0 / 0 / 0", AssertionError),
        ):
            with self.subTest(edit=new):
                edited = ROADMAP.replace(old, new, 1)
                self.assertNotEqual(edited, ROADMAP)
                with self.assertRaises(error):
                    self.check_reports(edited, self.check_items(edited))
