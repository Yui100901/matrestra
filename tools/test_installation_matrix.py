"""Small synthetic counterexamples for the installation evidence checker."""
from contextlib import redirect_stdout
from copy import deepcopy
from io import StringIO
import unittest
from unittest.mock import patch

import installation_matrix as matrix
import installation_pair
import test_installation_upgrade


class InstallationTests(unittest.TestCase):
    @patch.object(matrix, "routes", return_value=[
        ("GET", "/api/v1/devices"), ("GET", "/api/v1/notifications/smtp"), ("POST", "/api/v1/objects/list"),
    ])
    def test_route_inventory(self, _):
        observed = {"401": ["GET /api/v1/devices"],
                    "404": ["GET /api/v1/notifications/smtp", "POST /api/v1/objects/list"]}
        compiled = ["identity", "notifications"]
        matrix.check_routes(observed, compiled, ["identity"])
        for wrong in ({"200": observed["401"], "404": observed["404"]},
                      {"401": [], "404": observed["404"]},
                      {"401": observed["401"] * 2, "404": observed["404"]},
                      {"403": observed["404"], "401": observed["401"]}):
            with self.subTest(wrong=wrong), self.assertRaises(ValueError):
                matrix.check_routes(wrong, compiled, ["identity"])
        with self.assertRaises(ValueError):
            matrix.check_routes(observed, compiled, compiled)  # Enabled mail cannot disappear.

    def sample(self, system):
        rows = []
        for tag, profile in matrix.CASES:
            enabled = matrix.selected(profile)
            trace = dict(enabled=sorted(enabled), transitions=3 * (len(enabled) - len(matrix.BASE)),
                         tables=["audit_records"], routes={"401": ["GET /api/v1/me"]})
            steps = matrix.STEPS.copy()
            endpoints = [matrix.READS[profile]] if profile in matrix.READS else matrix.READS.values()
            trace["guards"] = matrix.GUARDS.copy()
            trace["writes"] = {name: dict(readOnly=403, disabledRestart=403, allowed=200, withdrawn=403,
                                           records=1, audits=1)
                               for name in ([profile] if profile in matrix.READS else matrix.READS)}
            trace["permissions"] = [p for _, _, points in endpoints for p in points]
            for state in matrix.PHASES:
                status = 200 if state in ("granted", "restarted", "resumed") else 403
                trace[state] = {path: status for path, _, _ in endpoints}
            if tag != "complete":
                steps.append("upgrade to complete")
                trace["upgrade"] = trace["revoked"].copy()
            rows.append(dict(case="M1", issues="47", commit="a" * 40, status="pass",
                             build={k: ("ab" if system == "windows" else "cd") * 31 +
                                       f"{matrix.PACKAGES.index(k):02x}" for k in (tag, "complete")},
                             environment=system + " amd64 test go1.27.5 CGO_ENABLED=0",
                             configuration=profile, package=tag, compiled=matrix.modules(tag), enabled=enabled,
                             role=matrix.ROLE, inputs="test", steps=steps, expected="test", actual="test",
                             trace=trace, cleanup="test"))
        return rows

    @patch.object(matrix, "routes", return_value=[("GET", "/api/v1/me")])
    def test_same_candidate_as_upgrade(self, _routes):
        before, after = "a" * 40, "b" * 40
        upgrade = test_installation_upgrade.sample("linux")
        rows = self.sample("linux")
        for row in rows:
            row["commit"] = after
            row["build"] = {k: upgrade["current"][k]["sha256"] for k in row["build"]}
            row["trace"]["tables"] = matrix.schema(row["package"])[0]
        stats = installation_pair.check(rows, upgrade, before, after)
        self.assertEqual((stats["installations"], stats["upgrades"], stats["creations"]), (12, 12, 20))
        for key, edit in {
            "wrong starting commit": lambda r: [v.update(commit="c" * 40) for v in r["previous"].values()],
            "wrong tested commit": lambda r: [v.update(commit="d" * 40) for v in r["current"].values()],
            "different release": lambda r: r.update(release="new"),
            "different binary": lambda r: r["current"]["services"].update(sha256="e" * 64),
        }.items():
            other = deepcopy(upgrade)
            edit(other)
            with self.subTest(key=key), self.assertRaises(ValueError):
                installation_pair.check(rows, other, before, after)

    @patch.object(matrix, "routes", return_value=[("GET", "/api/v1/me")])
    @patch.object(matrix, "schema", return_value=(["audit_records"], set()))
    def test_incomplete_or_contradictory_results(self, _schema, _routes):
        win, linux = self.sample("windows"), self.sample("linux")
        with redirect_stdout(StringIO()) as out:
            matrix.compare(win, linux)
        self.assertIn("complete/without-ai", out.getvalue())
        for key, change in {
            "missing": lambda rows: rows.pop(),
            "duplicate": lambda rows: rows.append(rows[0]),
            "revision": lambda rows: rows[0].update(commit="c" * 40),
            "artifact": lambda rows: rows[1]["build"].update(complete="d" * 64),
            "same binary": lambda rows: rows[0]["build"].update(license=rows[0]["build"]["complete"]),
            "swapped platform": lambda rows: rows[0]["build"].update(license=win[0]["build"]["license"]),
            "toolchain": lambda rows: [r.update(environment="linux amd64 test go1.27.4 CGO_ENABLED=0") for r in rows],
            "read only": lambda rows: rows[0]["trace"]["writes"]["license"].update(readOnly=200),
            "disabled write": lambda rows: rows[0]["trace"]["writes"]["license"].update(disabledRestart=200),
            "resumed write": lambda rows: rows[0]["trace"]["writes"]["license"].update(allowed=403),
            "withdrawn write": lambda rows: rows[0]["trace"]["writes"]["license"].update(withdrawn=200),
            "business audit": lambda rows: rows[0]["trace"]["writes"]["license"].update(audits=0),
            "extra write": lambda rows: rows[0]["trace"]["writes"]["license"].update(records=2),
            "missing business": lambda rows: rows[-1]["trace"]["writes"].pop("iot"),
            "scope": lambda rows: rows[0].update(issues="48"),
            "role": lambda rows: rows[0].update(role="manager"),
            "CGO": lambda rows: [r.update(environment="linux amd64 test go1.27.5 CGO_ENABLED=1") for r in rows],
            "failure": lambda rows: rows[0].update(status="fail"),
            "untested": lambda rows: rows[0].update(status="untested", reason="unavailable"),
            "table": lambda rows: rows[0]["trace"]["tables"].append("other"),
            "extra module": lambda rows: rows[1]["enabled"].append("ai"),
            "audit": lambda rows: rows[0]["trace"].update(transitions=0),
            "permission": lambda rows: rows[0]["trace"]["permissions"].append("ai.use"),
            "space": lambda rows: rows[0]["trace"]["guards"].update(foreignSpace=200),
            "restart": lambda rows: rows[0]["trace"].pop("disabledRestart"),
            "revocation": lambda rows: rows[0]["trace"]["revoked"].update({"licenses/search": 200}),
            "upgrade": lambda rows: rows[0]["trace"].pop("upgrade"),
            "platform": lambda rows: rows[0]["trace"].update(routes={"403": ["GET /api/v1/me"]}),
        }.items():
            edited = deepcopy(linux)
            change(edited)
            with self.subTest(change=key), self.assertRaises(ValueError):
                matrix.compare(win, edited)


if __name__ == "__main__":
    unittest.main()
