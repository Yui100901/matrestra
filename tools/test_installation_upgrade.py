"""Negative controls for the in-place upgrade evidence."""
from contextlib import redirect_stdout
from copy import deepcopy
from io import StringIO
import unittest

import installation_matrix as matrix
import installation_upgrade as upgrade


def sample(system):
    previous, current = {}, {}
    for index, tag in enumerate(matrix.PACKAGES):
        for phase, builds in enumerate((previous, current)):
            prefix = index + 10 * phase + (20 if system == "linux" else 0)
            builds[tag] = dict(commit=("a" if not phase else "b") * 40, sha256=f"{prefix:064x}",
                               os=system, go="go1.27.5")
    cases = []
    for source, target, profile in upgrade.CASES:
        tables, steps = matrix.schema(source)
        actual, expanded = matrix.schema(target)
        profiles = [profile] if profile in matrix.READS else list(matrix.READS)
        expected = 200 if source == target and profile != "without-ai" else 403
        reads = {}
        for phase in upgrade.PHASES:
            status = expected if phase in ("before", "upgraded") else 403
            reads[phase] = {matrix.READS[k][0]: status for k in profiles}
        trace = dict(sourceTables=len(tables), targetTables=len(actual), priorMigrations=len(steps),
                     applied=sorted(f"{m}/{v}" for m, v in expanded - steps), limits=1,
                     enabled=matrix.selected(profile), permissions=[p for k in profiles for p in matrix.READS[k][2]],
                     guards=dict(foreignSpace=403, moduleControl=403), history=["binding.create", "binding.revoke"],
                     reads=reads, rollback="frozen")
        cases.append(dict(source=source, target=target, profile=profile, trace=trace))
    return dict(issues="47", system=system, release="test", cleanup=True, previous=previous, current=current,
                cases=cases)


class UpgradeTests(unittest.TestCase):
    def test_historical_state(self):
        original = {name: {1} for name in (*upgrade.RETENTION, "installation", "audit_records",
                                           "platform_migrations", "module_states", "tables")}
        upgraded = deepcopy(original)
        for key in ("audit_records", "platform_migrations", "module_states", "tables"):
            upgraded[key].add(2)
        upgrade.retained(original, upgraded, True)
        with self.assertRaises(ValueError):
            upgrade.retained(original, upgraded, False)
        for key in original:
            broken = deepcopy(upgraded)
            broken[key].remove(1)
            with self.subTest(key=key), self.assertRaises(ValueError):
                upgrade.retained(original, broken, True)
        for key in ("delegation_limits", "binding_scopes", "role_bindings"):
            broken = deepcopy(upgraded)
            broken[key].add(2)
            with self.subTest(key=key), self.assertRaises(ValueError):
                upgrade.retained(original, broken, True)

    def test_reject_unverified_upgrade(self):
        original = sample("windows")
        upgrade.verify(original)
        edits = {
            "same revision": lambda r: [b.update(commit="a" * 40) for b in r["current"].values()],
            "reused executable": lambda r: r["previous"]["iot"].update(sha256=r["current"]["iot"]["sha256"]),
            "mixed builds": lambda r: r["current"]["license"].update(commit="c" * 40),
            "missing package": lambda r: r["previous"].pop("delivery"),
            "missing upgrade": lambda r: r["cases"].pop(),
            "duplicate": lambda r: r["cases"].append(r["cases"][0]),
            "auth lost": lambda r: r["cases"][0]["trace"]["reads"]["upgraded"].update({"licenses/search": 403}),
            "revived grant": lambda r: r["cases"][1]["trace"]["reads"]["upgraded"].update({"licenses/search": 200}),
            "after reboot": lambda r: r["cases"][-1]["trace"]["reads"]["restarted"].update({"batches/list": 200}),
            "module enabled": lambda r: r["cases"][-2]["trace"]["enabled"].append("ai"),
            "migration missing": lambda r: r["cases"][1]["trace"]["applied"].pop(),
            "wrong table count": lambda r: r["cases"][1]["trace"].update(targetTables=1),
            "lost history": lambda r: r["cases"][0]["trace"]["history"].pop(),
            "unexpected rollback": lambda r: r["cases"][0]["trace"].update(rollback="resumed"),
            "scope": lambda r: r["cases"][0]["trace"]["guards"].update(foreignSpace=200),
            "cleanup": lambda r: r.update(cleanup=False),
        }
        for name, edit in edits.items():
            data = deepcopy(original)
            edit(data)
            with self.subTest(name=name), self.assertRaises(ValueError):
                upgrade.verify(data)

    def test_independent_hosts(self):
        windows, linux = sample("windows"), sample("linux")
        with redirect_stdout(StringIO()) as exported:
            upgrade.publish(windows, linux)
        lines = exported.getvalue().splitlines()
        self.assertEqual(len(lines), len(upgrade.CASES) + 1)
        self.assertTrue(lines[-1].endswith("200\t200\t403\t403\tfrozen"))
        self.assertIn(windows["previous"]["complete"]["sha256"], lines[-1])
        with self.assertRaises(ValueError):
            upgrade.compare(linux, windows)
        for tag in matrix.PACKAGES:
            linux["previous"][tag]["commit"] = "c" * 40
        with self.assertRaises(ValueError):
            upgrade.compare(windows, linux)
        other = sample("linux")
        for row in other["cases"]:
            row["trace"]["limits"] += 1
        with self.assertRaises(ValueError):
            upgrade.compare(windows, other)
