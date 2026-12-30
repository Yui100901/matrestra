"""Exercise real in-place upgrades from an earlier installation, on loopback only."""
import argparse
import csv
import json
from pathlib import Path
import platform
import re
import secrets
import subprocess
import sys
import tempfile

import installation_matrix as matrix
from acceptance import fixtures
from installation_matrix import OPTIONS, READS, require
from smoke import isolated_env, request, serve


# Each database starts under the previous executable. Keep live grants in
# same-package upgrades and revoke before expansion (also test full without AI).
CASES = [(tag, target, tag) for tag in READS for target in (tag, "complete")]
CASES += [("complete", "complete", p) for p in ("without-ai", "all")]
PHASES = ("before", "upgraded", "afterRevoke", "restarted")
RETENTION = ("spaces", "memberships", "roles", "role_versions", "role_permissions",
             "role_bindings", "binding_scopes", "delegation_limits")


def keep_grant(source, target, profile):
    return source == target and profile != "without-ai"


def snapshot(root):
    """Keep identities and audit rows local. Only aggregate counts leave the fixture."""
    with matrix.read_database(root) as db:
        require(db.execute("PRAGMA quick_check").fetchone() == ("ok",), "database integrity")
        require(db.execute("PRAGMA foreign_key_check").fetchone() is None, "foreign key mismatch")
        state = {name: set(db.execute("SELECT * FROM " + name)) for name in RETENTION}
        for name in ("module_states", "platform_migrations", "audit_records"):
            state[name] = set(db.execute("SELECT * FROM " + name))
        state["tables"] = {r[0] for r in db.execute("SELECT name FROM sqlite_schema WHERE type='table'")}
        state["installation"] = set(db.execute("SELECT instance_id,frozen FROM platform_instance"))
    return state


def retained(old, new, expanding):
    # Explicit setup-code administrators have no installation-root authority.
    # Built-in templates may change on expansion but ordinary roles, delegation
    # limits, memberships, existing module revisions and prior audits must survive.
    for name in ("installation", "spaces", "memberships", "role_bindings", "binding_scopes", "delegation_limits"):
        require(old[name] == new[name], f"changed {name}")
    for name in ("roles", "role_versions", "role_permissions", "module_states", "platform_migrations", "audit_records"):
        require(old[name] <= new[name], f"lost {name}")
    require(old["tables"] <= new["tables"], "lost tables")
    if not expanding:
        require(old["module_states"] == new["module_states"], "changed module revision")


def exercise(root, previous, current, source, target, profile):
    env = dict(isolated_env(root), GOMAXPROCS="2")

    def cli(program, *args):
        return subprocess.check_output([program, *args], cwd=root, env=env, timeout=45)

    names = matrix.selected(profile)
    profiles = [profile] if profile in READS else list(READS)
    points = [p for key in profiles for p in READS[key][2]]
    allow = keep_grant(source, target, profile)
    status = 200 if allow else 403
    declared = json.loads(cli(previous, "modules"))
    require([item["id"] for item in declared] == matrix.modules(source), "incompatible source modules")
    require([item["id"] for item in json.loads(cli(current, "modules"))] == matrix.modules(target),
            "incompatible target modules")
    cli(previous, "keygen", "key")
    cli(previous, "migrate", *OPTIONS)
    setup = cli(previous, "setup-code", *OPTIONS).decode().strip()
    owner = dict(space="east", handle=fixtures()["team"][0], password=secrets.token_urlsafe(24))
    reads = {}
    with serve(previous, root, env, OPTIONS) as port:
        request(port, "/api/v1/setup", dict(owner, code=setup, name="East", displayName="Manager", business=[]))
        admin = matrix.login(port, owner)
        reader, member, west = matrix.create_reader(admin, port, owner)
        matrix.switch(admin, [name for name in names if name not in matrix.BASE], True)
        matrix.check_selection(admin, source, names)
        template = admin("iam/roles", dict(name="Operator", permissions=points))
        role = admin("iam/roles/copy", dict(id=template["id"], revision=template["revision"], name="Upgrade"))
        grant = admin("iam/bindings", dict(memberId=member, roleId=role["id"], roleRevision=role["revision"],
                                           scopes=[dict(project="*", environment="*", node="*", object="*")]))
        revoke = dict(id=grant["id"], revision=grant["revision"])
        user = matrix.login(port, reader)
        matrix.exercise_reads(user, profiles, 200)
        if not allow:
            admin("iam/bindings/revoke", revoke)
        reads["before"] = matrix.exercise_reads(user, profiles, status)
    cli(previous, "backup", "create", "snapshot", *OPTIONS)
    cli(previous, "backup", "verify", "snapshot", *OPTIONS)
    before = snapshot(root)
    expected = {"sqlite_sequence"} | {table for item in declared for table in item["tables"]}
    expected.update("goose_" + row[0] for row in before["platform_migrations"])
    require(before["tables"] == expected, "unexpected source tables")
    require(before["delegation_limits"] and before["audit_records"], "empty source authority or history")

    cli(current, "migrate", *OPTIONS)
    matrix.inspect_schema(root, target)
    migrated = snapshot(root)
    retained(before, migrated, source != target)

    def reopen(port, expected_status):
        admin, user = matrix.login(port, owner), matrix.login(port, reader)
        matrix.check_selection(admin, target, names)
        roles = admin("iam/authorization")["roles"]
        require([item for item in roles if item["id"] == role["id"]] == [role], "changed copied role")
        user("me/switch", {"id": west}, 403)
        user("modules/catalog/preview", {"enable": False}, 403)
        return admin, user, matrix.exercise_reads(user, profiles, expected_status)

    with serve(current, root, env, OPTIONS) as port:
        admin, user, reads["upgraded"] = reopen(port, status)
        retained(before, snapshot(root), source != target)
        if allow:
            admin("iam/bindings/revoke", revoke)
        reads["afterRevoke"] = matrix.exercise_reads(user, profiles, 403)
    revoked = snapshot(root)
    cli(current, "migrate", *OPTIONS)
    with serve(current, root, env, OPTIONS) as port:
        _, _, reads["restarted"] = reopen(port, 403)
    final = snapshot(root)
    retained(revoked, final, False)
    require(migrated["platform_migrations"] == final["platform_migrations"], "migration replayed")
    with matrix.read_database(root) as db:
        actions = [r[0] for r in db.execute("""SELECT action FROM audit_records
            WHERE target=? AND outcome='ok' AND action IN ('binding.create','binding.revoke') ORDER BY seq""",
                                            (grant["id"],))]
    require(actions == ["binding.create", "binding.revoke"], "binding history changed")
    # A pre-upgrade snapshot may contain a grant revoked on the new host.
    # Restore only to a separate directory with its matching executable.
    # The fixture never approves reconciliation or resumes the old writer.
    options = ["--data", "rollback", "--key-file", "key"]
    cli(previous, "backup", "restore", "snapshot", *options)
    report = json.loads(cli(previous, "reconcile", "list", *options))
    require(report["Frozen"] is True, "old snapshot was not frozen")
    check = subprocess.run([previous, "serve", *options, "--listen", f"127.0.0.1:{port}"], cwd=root,
                           env=env, capture_output=True, timeout=20)
    require(check.returncode != 0 and b"reconciliation required" in check.stderr, "old host did not stay offline")
    return dict(reads=reads, rollback="frozen", sourceTables=len(before["tables"]), targetTables=len(final["tables"]),
                priorMigrations=len(before["platform_migrations"]),
                applied=sorted(f"{r[0]}/{r[1]}" for r in migrated["platform_migrations"] - before["platform_migrations"]),
                permissions=points, enabled=names, limits=len(before["delegation_limits"]), history=actions,
                guards=dict(foreignSpace=403, moduleControl=403))


def run(old, new):
    results = []
    with tempfile.TemporaryDirectory(prefix="matrestra-upgrade-") as tmp:
        root = Path(tmp)
        for name in ("old", "new"):
            (root / name).mkdir()
        previous, original = matrix.load_builds(old, root / "old")
        current, candidate = matrix.load_builds(new, root / "new")
        require(original["complete"]["commit"] != candidate["complete"]["commit"], "same revision")
        for source, target, profile in CASES:
            print(source, target, profile, file=sys.stderr, flush=True)
            with tempfile.TemporaryDirectory(dir=root) as database:
                result = exercise(Path(database), previous[source], current[target], source, target, profile)
            require(not Path(database).exists(), "database not removed")
            results.append(dict(source=source, target=target, profile=profile, trace=result))
    return dict(issues="47", system=platform.system().lower(), release=platform.release(),
                previous=original, current=candidate, cases=results, cleanup=not root.exists())


def verify(report):
    system = report["system"]
    require(report["issues"] == "47" and system in ("linux", "windows") and report["release"], "unexpected host")
    require(report["cleanup"] is True, "incomplete cleanup")
    artifacts = set()
    for build in (report["previous"], report["current"]):
        require(set(build) == set(matrix.PACKAGES), "missing package")
        require(len({item["commit"] for item in build.values()}) == 1, "mixed revisions")
        require(len({item["go"] for item in build.values()}) == 1, "mixed toolchains")
        for item in build.values():
            require(item["os"] == system and re.fullmatch(r"go[\d.]+", item["go"]), "unexpected build")
            require(re.fullmatch(r"[a-f0-9]{40}", item["commit"]) and re.fullmatch(r"[a-f0-9]{64}", item["sha256"]),
                    "invalid build identity")
            require(item["sha256"] not in artifacts, "reused binary")
            artifacts.add(item["sha256"])
    require(report["previous"]["complete"]["commit"] != report["current"]["complete"]["commit"], "same revision")
    cases = report["cases"]
    require([(r["source"], r["target"], r["profile"]) for r in cases] == CASES, "incomplete upgrade set")
    sources = {}
    for (source, target, profile), case in zip(CASES, cases, strict=True):
        trace = case["trace"]
        active = keep_grant(source, target, profile)
        profiles = [profile] if profile in READS else list(READS)
        tables, steps = matrix.schema(target)
        require(trace["targetTables"] == len(tables) and 0 < trace["sourceTables"] <= len(tables), "wrong tables")
        applied = trace["applied"]
        require(applied == sorted(set(applied)) and set(applied) <= {f"{m}/{v}" for m, v in steps}
                and trace["priorMigrations"] > 0 and trace["priorMigrations"] + len(applied) == len(steps),
                "invalid migration history")
        prior = (trace["sourceTables"], trace["priorMigrations"], trace["limits"], tuple(trace["permissions"]))
        require(sources.setdefault(source, prior) == prior, "inconsistent source installation")
        require(trace["enabled"] == matrix.selected(profile) and trace["limits"] > 0, "wrong enabled set or limits")
        require(trace["permissions"] == [p for k in profiles for p in READS[k][2]], "wrong permissions")
        require(trace["rollback"] == "frozen", "missing rollback isolation")
        require(trace["history"] == ["binding.create", "binding.revoke"], "incomplete audit")
        require(trace["guards"] == dict(foreignSpace=403, moduleControl=403), "insufficient permission checks")
        for step in PHASES:
            expected = 200 if active and step in ("before", "upgraded") else 403
            require(trace["reads"][step] == {READS[k][0]: expected for k in profiles}, f"wrong reads: {step}")


def compare(windows, linux):
    for label, report in (("windows", windows), ("linux", linux)):
        verify(report)
        require(report["system"] == label, "wrong system")
    for phase in ("previous", "current"):
        require(windows[phase]["complete"]["commit"] == linux[phase]["complete"]["commit"], "different revisions")
        for tag in matrix.PACKAGES:
            require(windows[phase][tag]["sha256"] != linux[phase][tag]["sha256"], "same binary on both systems")
    require(windows["cases"] == linux["cases"], "different upgrade outcomes")


def publish(windows, linux):
    """Publish known identifiers and counters, never the response bodies or temporary users."""
    compare(windows, linux)
    writer = csv.writer(sys.stdout, delimiter="\t", lineterminator="\n")
    writer.writerow(["from", "to", "profile", "from commit", "to commit",
                     "windows before", "windows after", "linux before", "linux after",
                     "source tables", "target tables", "existing migrations", "added migrations",
                     "existing delegation limits", "reads per phase", *PHASES, "rollback"])
    for row in windows["cases"]:
        src, dst = row["source"], row["target"]
        t = row["trace"]
        previous, current = windows["previous"][src], windows["current"][dst]
        writer.writerow([src, dst, row["profile"], previous["commit"], current["commit"],
                         previous["sha256"], current["sha256"], linux["previous"][src]["sha256"],
                         linux["current"][dst]["sha256"], t["sourceTables"], t["targetTables"],
                         t["priorMigrations"], len(t["applied"]), t["limits"], len(t["reads"]["before"]),
                         *(next(iter(t["reads"][step].values())) for step in PHASES), t["rollback"]])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    group = parser.add_subparsers(dest="command", required=True)
    launch = group.add_parser("run")
    launch.add_argument("previous", type=Path)
    launch.add_argument("current", type=Path)
    group.add_parser("check").add_argument("report", type=Path)
    pair = group.add_parser("compare")
    pair.add_argument("windows", type=Path)
    pair.add_argument("linux", type=Path)
    args = parser.parse_args()
    if args.command == "run":
        report = run(args.previous, args.current)
        verify(report)
        print(json.dumps(report, indent=2))
    elif args.command == "check":
        verify(json.loads(args.report.read_text(encoding="utf-8")))
    else:
        publish(json.loads(args.windows.read_text(encoding="utf-8")), json.loads(args.linux.read_text(encoding="utf-8")))


if __name__ == "__main__":
    main()
