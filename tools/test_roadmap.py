"""Check the #1 index against the local reports without inferring acceptance."""
import csv
import json
import re
import unittest
from collections import Counter, defaultdict
from graphlib import CycleError, TopologicalSorter
from pathlib import Path

import capacity
import installation_matrix as matrix
import installation_upgrade as upgrade_checks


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
                self.assertIn("(#选装与待核验范围)", links)
                self.assertIn("#47、#48 已有双平台隔离证据", scope)
                self.assertIn("#49、#50 保留规模、长稳和推广门槛", scope)
                self.assertEqual(counts, "—")
                self.check_p7(text)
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

    def check_installations(self, summary):
        # Use the archived module states, not today's build manifests.
        path, = re.findall(r"\((verification/[^)]+\.tsv)\)", summary)
        with (DOCS / path).open(encoding="utf-8", newline="") as source:
            table = list(csv.reader(source, delimiter="\t"))
        keys, *columns = zip(*table, strict=True)
        self.assertEqual(len(keys), len(set(keys)))
        cases = [dict(zip(keys, col)) for col in columns]
        self.assertEqual([c["package/profile"] for c in cases], [f"{p}/{s}" for p, s in matrix.CASES])
        self.assertEqual(len({c["commit"] for c in cases}), 1)
        self.assertRegex(cases[0]["commit"], r"^[0-9a-f]{40}$")
        transitions = 0
        profiles = {}
        for case in cases:
            self.assertEqual((case["windows result"], case["linux result"]), ("pass", "pass"))
            for host in ("windows/amd64", "linux/amd64"):
                self.assertRegex(case[host], r"^[0-9a-f]{64}$")
            self.assertNotEqual(case["windows/amd64"], case["linux/amd64"])
            enabled = {k.removeprefix("module ") for k, v in case.items()
                       if k.startswith("module ") and v == "enabled"}
            profile = case["package/profile"].split("/")[1]
            self.assertEqual(profiles.setdefault(profile, enabled), enabled, profile)
            self.assertTrue(set(matrix.BASE) <= enabled)
            self.assertEqual(int(case["transitions"]), 3 * len(enabled.difference(matrix.BASE)))
            transitions += int(case["transitions"])
        self.assertIn("ai", profiles["all"])
        self.assertEqual(profiles["without-ai"], profiles["all"] - {"ai"})
        self.assertIn(f"各 {len(cases)} 组", summary)
        self.assertRegex(summary, rf"(?<!\d){transitions} 条启停审计")
        return cases

    def test_native_installation_pair(self):
        evidence = "verification/installation-20261231"
        notes = (DOCS / "issue-47.md").read_text(encoding="utf-8")
        self.assertIn(f"({evidence}/matrix.tsv)", notes)
        self.assertIn(f"({evidence}/upgrade.tsv)", notes)
        cases = self.check_installations(f"({evidence}/matrix.tsv) 各 12 组 375 条启停审计")
        self.assertIn(cases[0]["commit"], notes)
        self.assertEqual(sum(bool(re.match(r"[A-Z]+ /api/", k)) for k in cases[0]), 454)
        with (DOCS / evidence / "upgrade.tsv").open(encoding="utf-8", newline="") as source:
            upgrades = list(csv.DictReader(source, delimiter="\t"))
        writes = 0
        for case, upgrade in zip(cases, upgrades, strict=True):
            self.assertEqual(case["package/profile"], upgrade["to"] + "/" + upgrade["profile"])
            self.assertEqual(case["commit"], upgrade["to commit"])
            self.assertEqual(upgrade["from commit"], "0ed57fd47a57b9daa06f9923c9e8c4bc0b547023")
            for host in ("windows", "linux"):
                self.assertEqual(case[host + "/amd64"], upgrade[host + " after"])
            active = upgrade_checks.keep_grant(upgrade["from"], upgrade["to"], upgrade["profile"])
            before = "200" if active else "403"
            self.assertEqual([upgrade[k] for k in ("before", "upgraded", "afterRevoke", "restarted", "rollback")],
                             [before, before, "403", "403", "frozen"])
            for key in matrix.WRITES:
                expected = key == upgrade["profile"] or upgrade["profile"] in ("all", "without-ai")
                fields = ("readOnly", "disabledRestart", "allowed", "withdrawn", "records", "audits")
                self.assertEqual([case[f"write {key} {k}"] for k in fields],
                                 ["403", "403", "200", "403", "1", "1"] if expected else ["-"] * 6)
                writes += expected
        self.assertEqual(writes, 20)

    def check_windows(self, summary, mode):
        paths = re.findall(r"\((verification/[^)]+\.json)\)", summary)
        self.assertEqual(len(paths), 1 if mode == "short" else 2)
        sizes = capacity.STEPS if mode == "short" else (20,)
        reports = []
        for path in paths:
            data = json.loads((DOCS / path).read_text(encoding="utf-8"), object_pairs_hook=capacity.unique)
            self.assertEqual((data["mode"], data["evidence"]), (mode, "short-only"))
            self.assertIs(data["deployment_approved"], False)
            self.assertEqual(tuple(r["clients"] for r in data["reports"]), sizes)
            for report in data["reports"]:
                plan = capacity.plan(report["clients"], mode)
                self.assertEqual({k: report[k] for k in plan}, plan)
                self.assertEqual(report["unexpected"], 0)
                self.assertEqual(report["latency"]["count"], plan["heartbeats"])
                self.assertEqual([w["wave"] for w in report["by_wave"]], list(range(plan["waves"])))
                for wave in report["by_wave"]:
                    self.assertEqual((wave["count"], wave["seats"]), (plan["clients"], plan["clients"]))
                    self.assertLessEqual(wave["p95_ms"], 1000)
                    self.assertLessEqual(wave["p99_ms"], 3000)
                self.assertGreaterEqual(report["end_ms"] - report["start_ms"], plan["seconds"] * 1000)
                reports.append(report)
        self.assertEqual(len({(r["build"], r["config_sha256"]) for r in reports}), 1)
        self.assertEqual(len({r["sha256"] for r in reports}), len(reports))
        for earlier, later in zip(reports, reports[1:]):
            self.assertLessEqual(earlier["end_ms"], later["start_ms"])
        self.assertRegex(summary, r"(?<!\d)" + "、".join(map(str, sizes)) + " 台")
        if mode == "mixed":
            p95 = "、".join(str(r["latency"]["p95_ms"]) for r in reports)
            self.assertRegex(summary, rf"(?<!\d){p95} 毫秒")

    def check_p7(self, text):
        installations, recovery, short, mixed, soak = rows(text, "#")
        self.assertEqual([r[0] for r in (installations, recovery, short, mixed, soak)],
                         ["#47", "#48", "#49 授权", "#49 混合", "#50"])
        self.check_installations(installations[1])
        self.assertIn("(issue-47.md#2026-12-31-双平台复核)", installations[2])
        self.assertIn("每端 20 笔业务建档", installations[2])
        self.assertIn("(recovery-drill.md#2026-12-31-双平台故障复核)", recovery[2])
        self.assertIn("双平台各 39 项", recovery[2])
        self.assertIn("(recovery-drill.md#演练记录)", recovery[1])
        self.check_windows(short[1], "short")
        self.check_windows(mixed[1], "mixed")
        # The interrupted window has no completed JSON summary.
        self.assertIn("(capacity.md#中断记录)", mixed[1])
        report = (DOCS / "capacity.md").read_text(encoding="utf-8")
        interrupted = report.split("### 中断记录", 1)[1].split("###", 1)[0]
        peak, = re.findall(r"心跳 P95 为 ([\d,.]+) 毫秒", interrupted)
        self.assertIn(f"{float(peak.replace(',', '')):,.1f} 毫秒", mixed[1])
        self.assertIn("超限中止", mixed[1])
        for clients, hours in capacity.SOAK_HOURS.items():
            self.assertIn(f"{clients // 10000} 万台连续 {hours} 小时", soak[2])
        self.assertIn("均未测", soak[2])
        for link in ("host-checks.md#2026-12-29-延期项复核", "issue-280.md#验收边界",
                     "https://github.com/Yui100901/matrestra/issues/337"):
            self.assertIn(f"({link})", text)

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
            ("各 12 组", "各 10 组", AssertionError),
            ("375 条启停审计", "750 条启停审计", AssertionError),
            ("20 台逐波", "120 台逐波", AssertionError),
            ("1,049.6 毫秒", "104.96 毫秒", AssertionError),
            ("超限中止", "达标", AssertionError),
            ("capacity-mixed-repeat.json", "capacity-mixed.json", AssertionError),
            ("311、326 毫秒", "326、311 毫秒", AssertionError),
            ("每端 20 笔业务建档", "每端 40 笔业务建档", AssertionError),
            ("双平台各 39 项", "双平台共 39 项", AssertionError),
            ("保留规模、长稳和推广门槛", "已验收", AssertionError),
            ("均未测", "均通过", AssertionError),
        ):
            with self.subTest(edit=new):
                edited = ROADMAP.replace(old, new, 1)
                self.assertNotEqual(edited, ROADMAP)
                with self.assertRaises(error):
                    self.check_reports(edited, self.check_items(edited))
