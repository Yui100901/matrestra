"""Build and exercise the #47 installations in disposable loopback processes."""
import argparse
from collections import defaultdict
from contextlib import closing
import csv
from functools import cache
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import re
import secrets
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time

from acceptance import ROOT, fixtures, valid
from smoke import isolated_env, request, serve


# Use a real business read for each enabled set. None denotes a GET.
READS = {
    "license": ("licenses/search", {"allProducts": True, "limit": 10}, ["licenses.read"]),
    "delivery": ("delivery/tasks", {}, ["projects.read", "delivery.read", "delivery.build"]),
    "services": ("services", None, ["services.read"]),
    "sensors": ("telemetry/nodes", None, ["telemetry.read"]),
    "iot": ("batches/list", {"before": 0}, ["batches.read"]),
}
PACKAGES = (*READS, "complete")
CASES = [(tag, profile) for profile in READS for tag in (profile, "complete")]
CASES += [("complete", "without-ai"), ("complete", "all")]
BASE = ["platform", "iam"]
ROLE = "manager / developer (copied role)"
OPTIONS = ["--data", "db", "--key-file", "key"]
STEPS = ["initialize", "grant", "restart", "disable", "restart", "enable", "revoke"]
PHASES = ("initial", "unassigned", "granted", "restarted", "disabled", "disabledRestart", "resumed", "revoked")
GUARDS = {"foreignSpace": 403, "lastAdministrator": 409, "unauthorizedCopy": 403, "moduleControl": 403}
# Fixed creation examples, with no deployment, probe, client or device side effect.
# Keys here also select the only tables we inspect. Never take a table from a report.
WRITES = {
    "license": ("products/apply", "product_registry", "products.create", ["products.create"]),
    "delivery": ("projects/apply", "project_workspaces", "projects.create", ["projects.create"]),
    "services": ("services/apply", "service_records", "services.save", ["services.create"]),
    "sensors": ("nodes/save", "node_instances", "nodes.create", ["nodes.create", "nodes.types"]),
    "iot": ("nodes/save", "node_instances", "nodes.create", ["nodes.create", "nodes.types"]),
}
WRITE_PHASES = {"readOnly": 403, "disabledRestart": 403, "allowed": 200, "withdrawn": 403}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


@cache
def assembly(tag):
    return json.loads((ROOT / f"web/assemblies/{tag}.json").read_text(encoding="utf-8"))


def modules(tag):
    return [row["id"] for row in assembly(tag)]


def selected(profile):
    names = modules(profile if profile in READS else "complete")
    return [n for n in names if profile != "without-ai" or n != "ai"]


def prepare(directory, target, source=ROOT):
    """Cross-build once, then run the exact same files on the target OS."""
    directory.mkdir(exist_ok=True, parents=True)
    manifests = {}
    for tag in PACKAGES:
        exe = directory / (tag + (".exe" if target == "windows" else ""))
        subprocess.run(["go", "build", "-buildvcs=true", "-trimpath", "-tags", tag,
                        "-o", exe, "./cmd/matrestra"], check=True, cwd=source,
                       env=dict(os.environ, CGO_ENABLED="0", GOOS=target, GOARCH="amd64"))
        info = subprocess.check_output(["go", "version", "-m", exe], text=True)
        flags = dict(re.findall(r"^\s*build\s+(\S+?)=(.*)$", info, re.M))
        for key, expected in {"CGO_ENABLED": "0", "GOOS": target, "GOARCH": "amd64",
                              "-tags": tag, "vcs.modified": "false"}.items():
            require(flags.get(key) == expected, f"{tag}: expected {key}={expected}")
        manifests[tag] = dict(commit=flags["vcs.revision"], sha256=digest(exe),
                              go=info.splitlines()[0].split()[-1], os=target)
        print(tag, manifests[tag]["sha256"], file=sys.stderr)
    (directory / "builds.json").write_text(json.dumps(manifests, indent=2) + "\n", encoding="utf-8")


@cache
def schema(tag):
    tables = {"sqlite_sequence"}
    migrations = set()
    for item in assembly(tag):
        name = item["id"]
        base = "platform" if name == "platform" else "modules/" + name
        manifest = ROOT / "internal" / base / "manifest.json"
        tables.update(json.loads(manifest.read_text(encoding="utf-8"))["tables"])
        if item["migrations"]:
            tables.add("goose_" + name)
        migrations.update((name, int(file.split("_")[0])) for file in item["migrations"])
    return sorted(tables), migrations


def read_database(root):
    uri = (root / "db/matrestra.sqlite").as_uri() + "?mode=ro"
    return closing(sqlite3.connect(uri, uri=True))


def inspect_schema(root, tag):
    with read_database(root) as db:
        actual = [r[0] for r in db.execute("SELECT name FROM sqlite_schema WHERE type='table' ORDER BY name")]
        history = set(db.execute("SELECT module,version FROM platform_migrations"))
    require((actual, history) == schema(tag), f"{tag}: unexpected tables or migrations")
    return actual


@cache
def routes():
    # Exclude bootstrap and session mutation from the unauthenticated sweep.
    source = (ROOT / "web/src/api/generated.ts").read_text(encoding="utf-8")
    endpoints = re.findall(r'method: "(\w+)", path: "(/api/v1/[^"]+)"', source)
    require(endpoints and len(endpoints) == len(set(endpoints)), "invalid management contract")
    return sorted((m, p) for m, p in endpoints if p.split("/")[3] not in ("setup", "login", "logout"))


def probe_routes(port):
    result = defaultdict(list)
    with closing(http.client.HTTPConnection("127.0.0.1", port, timeout=10)) as conn:
        for method, path in routes():
            conn.request(method, path.replace("{id}", "catalog"), None if method == "GET" else "{}",
                         {"Content-Type": "application/json"})
            response = conn.getresponse()
            response.read()
            result[str(response.status)].append(method + " " + path)
    return dict(result)


def check_routes(observed, compiled, enabled):
    require(set(observed) <= {"400", "401", "403", "404", "409"}, "unexpected unauthenticated result")
    expected = [method + " " + path for method, path in routes()]
    require(sorted(r for group in observed.values() for r in group) == expected, "incomplete route inventory")
    common = {"iam", "me", "spaces", "instance", "resources", "modules"}
    missing = set()
    for route in expected:
        family = route.split("/")[3]
        module = {"devices": "identity", "device-tls": "https", "objects": "notes"}.get(family, family)
        # Mail intentionally hides inactive endpoints, even in complete.
        hidden = module == "notifications" and module not in enabled
        if hidden or (module not in common and module not in compiled):
            missing.add(route)
    require(set(observed.get("404", [])) == missing, "unexpected unavailable routes")


def login(port, account):
    _, cookie = request(port, "/api/v1/login", account)

    def call(path, body=None, status=200):
        return request(port, "/api/v1/" + path, body, cookie, status)[0]

    return call


def check_selection(admin, tag, expected):
    items = admin("modules")
    actual = {item["id"]: item["state"] for item in items}
    want = {n: "enabled" if n in expected else "disabled" for n in modules(tag)}
    require(actual == want, "unexpected module states")
    return sorted(n for n, state in actual.items() if state == "enabled")


def switch(admin, names, enable):
    for name in names:
        deadline = time.monotonic() + 10
        while True:
            plan = admin("modules/" + name + "/preview", {"enable": enable})
            if plan.get("token") or plan.get("blockedBy") != ["pending_work"] or time.monotonic() >= deadline:
                break
            time.sleep(.1)
        require(plan.get("token"), f"{name}: module change blocked")
        token = {"token": plan["token"]}
        reply = admin("modules/apply", token)
        require(reply["state"] == ("enabled" if enable else "disabled"), f"{name}: incomplete transition")
        admin("modules/apply", token, 409)


def create_reader(admin, port, owner):
    west = admin("spaces", {"slug": "west", "name": "West"})
    for name in fixtures()["team"][1:]:
        initial = dict(owner, handle=name, password=secrets.token_urlsafe(24))
        member = admin("iam/members", dict(kind="person", handle=name, displayName=name,
                                           initialPassword=initial["password"]))
        if name == "developer":
            reader = dict(initial, password=secrets.token_urlsafe(24))
            login(port, initial)("me/password", {"current": initial["password"], "next": reader["password"]})
            identifier = member["id"]
    require({s["slug"] for s in admin("me")["spaces"]} == {"east", "west"}, "missing space")
    require({m["handle"] for m in admin("iam/members")} == set(fixtures()["team"]), "missing team member")
    manager = admin("me")["member"]
    admin("iam/members/status", dict(id=manager["id"], revision=manager["revision"], enabled=False), 409)
    return reader, identifier, west["id"]


def exercise_reads(call, profiles, status):
    me = call("me")
    require(me["space"]["slug"] == "east" and len(me["spaces"]) == 1, "unexpected space access")
    expected = {p for name in profiles for p in READS[name][2]} if status == 200 else set()
    require(set(me["permissions"] + me["scoped"]) == expected, "account and read permissions disagree")
    results = {}
    for profile in profiles:
        path, body, _ = READS[profile]
        reply = call(path, body, status)
        if status == 200:
            require((reply if isinstance(reply, list) else reply["items"]) == [], f"{path}: unexpected objects")
        results[path] = status
    return results


def write_body(profile, phase):
    name = f"matrix-{profile}-{phase}"
    if profile == "services":
        address = dict(source="http", label="loopback", target="http://127.0.0.1:8080/health",
                       timeoutMs=2000, expectedStatus=200)
        return dict(policy=dict(name=name, owner="east", intervalSeconds=30, failures=2,
                                enabled=False, addresses=[address]))
    change = dict(action="create", name=name)
    if profile in ("sensors", "iot"):
        change.update(typeId="builtin.server", version=2 if profile == "sensors" else 1, endpoints=[])
    return dict(change=change)


def write_phase(user, profiles, phase, results):
    created = {}
    for profile in profiles:
        path = WRITES[profile][0]
        status = WRITE_PHASES[phase]
        reply = user(path, write_body(profile, phase), status)
        if status == 200:
            require(reply.get("id") and reply["revision"] == 1, "missing creation receipt")
            created[profile] = reply["id"]
        results.setdefault(profile, {})[phase] = status
    return created


def check_writes(root, member, created, results):
    with read_database(root) as db:
        for profile, identifier in created.items():
            _, table, action, _ = WRITES[profile]
            rows = list(db.execute(f"SELECT id, name, revision FROM {table} WHERE name LIKE ?",
                                   (f"matrix-{profile}-%",)))
            require(rows == [(identifier, f"matrix-{profile}-allowed", 1)], f"{profile}: unexpected saved data")
            target = identifier + ".1" if profile == "delivery" else identifier
            count, = db.execute("""SELECT COUNT(*) FROM audit_records
                        WHERE target=? AND action=? AND subject=? AND outcome='ok'""",
                                (target, action, member)).fetchone()
            require(count == 1, f"{profile}: missing or duplicated business audit")
            results[profile].update(records=len(rows), audits=count)


def audit(root, binding, names):
    with read_database(root) as db:
        transitions = list(db.execute("""SELECT target,action FROM audit_records
          WHERE action IN ('module.enabled','module.disabled') AND outcome='ok' ORDER BY seq"""))
        grants = list(db.execute("""SELECT action FROM audit_records WHERE target=? AND outcome='ok'
          AND action IN ('binding.create','binding.revoke') ORDER BY seq""", (binding,)))
    expected = [(n, "module.enabled") for n in names]
    require(transitions == expected + [(n, "module.disabled") for n in reversed(names)] + expected,
            "module audit mismatch")
    require(grants == [("binding.create",), ("binding.revoke",)], "binding audit mismatch")
    return len(transitions)


def execute(root, programs, tag, profile):
    program, env = programs[tag], isolated_env(root)
    env["GOMAXPROCS"] = "3"
    compiled = modules(tag)
    enabled = selected(profile)
    names = [n for n in enabled if n not in BASE]
    profiles = [profile] if profile in READS else list(READS)
    permissions = [p for key in profiles for p in READS[key][2]]
    data = {"writes": {}}

    def cli(*args):
        return subprocess.check_output([program, *args], cwd=root, env=env, timeout=30)

    require([r["id"] for r in json.loads(cli("modules"))] == compiled, "unexpected binary modules")
    cli("keygen", "key")
    cli("migrate", *OPTIONS)
    setup = cli("setup-code", *OPTIONS).decode().strip()
    data["tables"] = inspect_schema(root, tag)
    owner = dict(space="east", handle=fixtures()["team"][0], password=secrets.token_urlsafe(24))
    with serve(program, root, env, OPTIONS) as port:
        request(port, "/api/v1/setup", dict(owner, code=setup, name="East", displayName="Manager", business=[]))
        admin = login(port, owner)
        check_selection(admin, tag, BASE)
        reader, member, west = create_reader(admin, port, owner)
        user = login(port, reader)
        data["initial"] = exercise_reads(user, profiles, 403)
        user("modules/catalog/preview", {"enable": True}, 403)
        switch(admin, names, True)
        data["enabled"] = check_selection(admin, tag, enabled)
        data["routes"] = probe_routes(port)
        check_routes(data["routes"], compiled, enabled)
        plan = admin("modules/catalog/preview", {"enable": False})
        require(not plan.get("token") and plan["blockedBy"], "dependency bypass")
        data["unassigned"] = exercise_reads(user, profiles, 403)
        original = admin("iam/roles", dict(name="Operator", permissions=permissions))
        copy = dict(id=original["id"], revision=original["revision"], name="Coverage")
        role = admin("iam/roles/copy", copy)
        require(role["permissions"] == original["permissions"], "role copy changed permissions")
        binding = admin("iam/bindings", dict(memberId=member, roleId=role["id"], roleRevision=role["revision"],
                                             scopes=[dict(project="*", environment="*", node="*", object="*")]))
        data["granted"] = exercise_reads(user, profiles, 200)
        write_phase(user, profiles, "readOnly", data["writes"])
        user("me/switch", {"id": west}, 403)
        user("iam/roles/copy", dict(copy, name="Denied"), 403)
        user("modules/catalog/preview", {"enable": False}, 403)
        data["guards"] = GUARDS.copy()
        data["permissions"] = permissions

    with serve(program, root, env, OPTIONS) as port:
        admin, user = login(port, owner), login(port, reader)
        check_selection(admin, tag, enabled)
        data["restarted"] = exercise_reads(user, profiles, 200)
        switch(admin, reversed(names), False)
        check_selection(admin, tag, BASE)
        data["disabled"] = exercise_reads(user, profiles, 403)

    cli("migrate", *OPTIONS)
    require(inspect_schema(root, tag) == data["tables"], "migration changed tables")
    with serve(program, root, env, OPTIONS) as port:
        admin, user = login(port, owner), login(port, reader)
        check_selection(admin, tag, BASE)
        data["disabledRestart"] = exercise_reads(user, profiles, 403)
        write_phase(user, profiles, "disabledRestart", data["writes"])
        switch(admin, names, True)
        check_selection(admin, tag, enabled)
        data["resumed"] = exercise_reads(user, profiles, 200)
        points = sorted({p for key in profiles for p in WRITES[key][3]})
        writer = admin("iam/roles", dict(name="Creator", permissions=points))
        grant = admin("iam/bindings", dict(memberId=member, roleId=writer["id"], roleRevision=writer["revision"],
                                           scopes=[dict(project="*", environment="*", node="*", object="*")]))
        created = write_phase(user, profiles, "allowed", data["writes"])
        admin("iam/bindings/revoke", {"id": grant["id"], "revision": grant["revision"]})
        write_phase(user, profiles, "withdrawn", data["writes"])
        admin("iam/bindings/revoke", {"id": binding["id"], "revision": binding["revision"]})
        data["revoked"] = exercise_reads(user, profiles, 403)
        data["transitions"] = audit(root, binding["id"], names)

    if tag != "complete":
        # Expand the installation, keeping its original grants and enabled set.
        with serve(programs["complete"], root, env, OPTIONS) as port:
            admin, user = login(port, owner), login(port, reader)
            check_selection(admin, "complete", enabled)
            require(next(r for r in admin("iam/authorization")["roles"] if r["id"] == role["id"]) == role,
                    "upgrade changed an ordinary role")
            data["upgrade"] = exercise_reads(user, profiles, 403)
        inspect_schema(root, "complete")
    check_writes(root, member, created, data["writes"])
    return data


def verify(records):
    require([(r["package"], r["configuration"]) for r in records] == CASES, "missing or duplicate installation")
    require(len({r["commit"] for r in records}) == 1, "mixed revisions")
    require(len({r["environment"] for r in records}) == 1, "mixed environments")
    known = {}
    for record in records:
        tag, profile, trace = record["package"], record["configuration"], record["trace"]
        require(valid(record) and record["status"] == "pass", f"{profile}: incomplete evidence")
        require(record["case"] == "M1" and record["issues"] == "47", "wrong acceptance scope")
        require(record["role"] == ROLE, "missing actor or copied role")
        require(re.fullmatch(r"(windows|linux) amd64 \S+ go\S+ CGO_ENABLED=0", record["environment"]),
                "unexpected host environment")
        require(record["steps"] == STEPS + (["upgrade to complete"] if tag != "complete" else []),
                "incomplete steps")
        require(re.fullmatch(r"[0-9a-f]{40}", record["commit"]), "missing revision")
        require(record["build"].keys() == {tag, "complete"}, "missing artifacts")
        for name, sha in record["build"].items():
            require(re.fullmatch(r"[0-9a-f]{64}", sha) and known.setdefault(name, sha) == sha, "artifact mismatch")
        expected = selected(profile)
        require(record["compiled"] == modules(tag) and record["enabled"] == expected, "wrong module list")
        require(trace["enabled"] == sorted(expected), "wrong enabled subset")
        require(trace["tables"] == schema(tag)[0], "wrong actual tables")
        check_routes(trace["routes"], record["compiled"], expected)
        require(trace["transitions"] == 3 * (len(expected) - len(BASE)), "missing lifecycle audit")
        profiles = [profile] if profile in READS else list(READS)
        expected_writes = {k: dict(WRITE_PHASES, records=1, audits=1) for k in profiles}
        require(trace.get("writes") == expected_writes, f"{tag}/{profile}: incomplete business writes")
        require(trace.get("guards") == GUARDS, "missing permission guard")
        require(trace.get("permissions") == [p for key in profiles for p in READS[key][2]], "wrong role permissions")
        require(("upgrade" in trace) == (tag != "complete"), "unexpected upgrade coverage")
        for phase in PHASES + (("upgrade",) if tag != "complete" else ()):
            allowed = phase in ("granted", "restarted", "resumed")
            require(trace.get(phase) == {READS[p][0]: 200 if allowed else 403 for p in profiles},
                    f"{tag}/{profile}: incomplete {phase} checks")
    require(len(set(known.values())) == len(PACKAGES), "reused package binary")


def load_builds(directory, target):
    """Copy the verified binaries to an empty, private directory on the execution host."""
    metadata = json.loads((directory / "builds.json").read_text(encoding="utf-8"))
    system = platform.system().lower()
    require(set(metadata) == set(PACKAGES), "incomplete build set")
    require(len({m["commit"] for m in metadata.values()}) == 1, "mixed revisions")
    require(len({m["go"] for m in metadata.values()}) == 1, "mixed toolchains")
    programs = {}
    for tag in PACKAGES:
        name = tag + (".exe" if system == "windows" else "")
        program = target / name
        shutil.copyfile(directory / name, program)
        program.chmod(0o700)
        require(system == metadata[tag]["os"] and digest(program) == metadata[tag]["sha256"],
                f"{tag}: wrong target or digest")
        programs[tag] = program
    return programs, metadata


def run(directory):
    system = platform.system().lower()
    records = []
    with tempfile.TemporaryDirectory(prefix="matrestra-matrix-") as temp:
        programs, metadata = load_builds(directory, Path(temp))
        for tag, profile in CASES:
            with tempfile.TemporaryDirectory(dir=temp) as database:
                trace = execute(Path(database), programs, tag, profile)
            require(not Path(database).exists(), "temporary files remain")
            row = dict(case="M1", issues="47", commit=metadata[tag]["commit"],
                       build={k: metadata[k]["sha256"] for k in (tag, "complete")},
                       environment=f"{system} amd64 {platform.release()} {metadata[tag]['go']} CGO_ENABLED=0",
                       package=tag, configuration=profile, compiled=modules(tag), enabled=selected(profile),
                       role=ROLE, inputs="fresh SQLite, east and west, five members",
                       steps=STEPS.copy(),
                       expected="only enabled, authorized reads and writes succeed",
                       actual="module states, schema, routes, scoped creation and audits matched",
                       trace=trace, cleanup="hosts stopped, working directory removed", status="pass")
            if tag != "complete":
                row["steps"].append("upgrade to complete")
            records.append(row)
            print(tag, profile, len(trace["tables"]), "tables", trace["transitions"], "transitions", file=sys.stderr)
    verify(records)
    return records


def compare(windows, linux):
    """Publish only static identifiers and verified observations shared by both hosts."""
    for os_name, rows in (("windows", windows), ("linux", linux)):
        verify(rows)
        require(rows[0]["environment"].startswith(os_name + " amd64 "), "wrong target environment")
    require(windows[0]["environment"].split()[3] == linux[0]["environment"].split()[3],
            "different toolchains")
    for_platform = [{digest for row in rows for digest in row["build"].values()} for rows in (windows, linux)]
    require(for_platform[0].isdisjoint(for_platform[1]), "reused cross-platform binary")
    columns = []
    for win, lin in zip(windows, linux, strict=True):
        require(win["commit"] == lin["commit"] and win["trace"] == lin["trace"],
                f"platforms differ: {win['package']}/{win['configuration']}")
        tag, trace = win["package"], win["trace"]
        column = {"commit": win["commit"], "windows/amd64": win["build"][tag], "linux/amd64": lin["build"][tag],
                  "windows result": win["status"], "linux result": lin["status"],
                  "transitions": trace["transitions"], "permissions": ",".join(trace["permissions"])}
        column.update(trace["guards"])
        for profile, result in trace["writes"].items():
            for step, observed in result.items():
                column[f"write {profile} {step}"] = observed
        for name in win["compiled"]:
            column["module " + name] = "enabled" if name in win["enabled"] else "disabled"
        for name in trace["tables"]:
            column["table " + name] = "present"
        for status, paths in trace["routes"].items():
            for path in paths:
                column[path] = status
        for phase in (*PHASES, "upgrade"):
            for path, status in trace.get(phase, {}).items():
                column[phase + " " + path] = status
        columns.append(column)
    writer = csv.writer(sys.stdout, delimiter="\t", lineterminator="\n")
    writer.writerow(["package/profile", *(f"{tag}/{profile}" for tag, profile in CASES)])
    # Keep the shared inventory together even when a feature first appears
    # in a later column.
    keys = dict.fromkeys(key for column in columns for key in column)
    order = ["module", "table", "GET", "POST", "PUT", *PHASES, "upgrade"]
    groups = {name: i for i, name in enumerate(order)}
    for key in sorted(keys, key=lambda item: (groups.get(item.split()[0], -1), item)):
        writer.writerow([key, *(column.get(key, "-") for column in columns)])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    group = parser.add_subparsers(dest="command", required=True)
    build = group.add_parser("build")
    build.add_argument("directory", type=Path)
    build.add_argument("--os", default=platform.system().lower(), choices=("windows", "linux"))
    build.add_argument("--source", type=Path, default=ROOT, help="clean checkout to build, e.g. a previous release")
    group.add_parser("run").add_argument("directory", type=Path)
    group.add_parser("check").add_argument("report", type=Path)
    pair = group.add_parser("compare")
    pair.add_argument("windows", type=Path)
    pair.add_argument("linux", type=Path)
    args = parser.parse_args()
    if args.command == "build":
        prepare(args.directory.resolve(), args.os, args.source.resolve())
    elif args.command == "run":
        print(json.dumps(run(args.directory), indent=2))
    elif args.command == "compare":
        compare(json.loads(args.windows.read_text(encoding="utf-8")),
                json.loads(args.linux.read_text(encoding="utf-8")))
    else:
        verify(json.loads(args.report.read_text(encoding="utf-8")))


if __name__ == "__main__":
    main()
