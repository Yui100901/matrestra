"""Check optional AI isolation, schema upgrades, and backup recovery."""
from contextlib import contextmanager
import json
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile

from smoke import isolated_env, request, serve

TOOL = "graph.save_draft"
OPTIONS = ["--data", "db", "--key-file", "key"]


def require(ok, label):
    if not ok:
        raise RuntimeError(label)


def credentials(handle):
    return dict(space="east", handle=handle, password=secrets.token_urlsafe(24))


def login(port, person):
    _, cookie = request(port, "/api/v1/login", person)

    def call(path, payload=None, status=200):
        return request(port, "/api/v1/" + path, payload, cookie, status)[0]

    return call


def operator(admin, port, handle, *permissions):
    person = credentials(handle)
    member = admin("iam/members", dict(handle=handle, displayName=handle, kind="person",
                                        initialPassword=person["password"]))
    role = admin("iam/roles", dict(name=handle, permissions=["ai.use", "engine.read", *permissions]))
    whole = dict(project="*", environment="*", node="*", object="*")
    admin("iam/bindings", dict(roleId=role["id"], roleRevision=role["revision"],
                               memberId=member["id"], scopes=[whole]))
    new = credentials(handle)
    login(port, person)("me/password", dict(current=person["password"], next=new["password"]))
    return new


def module_state(admin, name, enabled):
    ticket = admin("modules/" + name + "/preview", dict(enable=enabled))
    admin("modules/apply", dict(token=ticket["token"]))


@contextmanager
def fresh(program):
    with tempfile.TemporaryDirectory(prefix="matrestra-ai-") as temp:
        root = Path(temp)
        env = isolated_env(root)
        subprocess.run([program, "keygen", "key"], cwd=root, env=env, check=True, timeout=20)
        code = subprocess.check_output([program, "setup-code", *OPTIONS], cwd=root, env=env,
                                       text=True, timeout=20).strip()
        with serve(program, root, env, OPTIONS) as port:
            owner = credentials("owner")
            request(port, "/api/v1/setup", dict(owner, code=code, name="east",
                                                displayName="owner", business=[]))
            admin = login(port, owner)
            for name in ("vault", "engine", "ai"):
                module_state(admin, name, True)
        yield root, env, owner


def create(editor):
    draft = dict(nodes=[dict(id="start", type="engine.start", version=1, sources=["MANUAL"]),
                        dict(id="end", type="engine.end", version=1, sources=[])],
                 edges=[{"from": "start", "to": "end"}])
    return editor("engine/save", dict(name="review", draft=draft))["id"]


def suggest(editor, graph, revision):
    turn = editor("ai/ask", dict(mode="draft", question="并行等待，汇合后结束",
                                  requestId=secrets.token_hex(16),
                                  plan=dict(graphId=graph, graphRevision=revision, method="template")))
    require(turn["state"] == "draft_ready", "offline suggestion unavailable")
    return turn


def check_editor_upgrade(before, after):
    # The AI5 fixture creates an ordinary member. Its pre-approval build
    # predates the installationRoot field. Never default the *new* response.
    expected = {"installationRoot": False, **before["member"]}
    require(expected["installationRoot"] is False and
            after["member"].get("installationRoot") is False,
            "ordinary editor lacks an explicit non-root status")
    require(after["member"] == expected, "upgrade changed editor membership")
    for key in ("permissions", "scoped"):
        require(after[key] == before[key], f"upgrade changed editor {key}")


def upgrade(previous, current):
    with fresh(previous) as (root, env, owner):
        with serve(previous, root, env, OPTIONS) as port:
            person = operator(login(port, owner), port, "editor", "engine.create", "engine.edit")
            editor = login(port, person)
            actor = editor("me")
            graph = create(editor)
            baseline = editor("engine/detail", dict(id=graph))
            turn = suggest(editor, graph, 1)
        for _ in range(2):
            with serve(current, root, env, OPTIONS) as port:
                editor = login(port, person)
                now = editor("me")
                check_editor_upgrade(actor, now)
                require(editor("engine/detail", dict(id=graph)) == baseline, "old draft changed")
                report = editor("ai/session", dict(id=turn["sessionId"]))["turns"][-1]
                require(report["id"] == turn["id"] and report["state"] in ("draft_ready", "restricted"),
                        "old suggestion lost")
                if report["state"] == "draft_ready":
                    require(report.get("suggestion") == turn["suggestion"], "old suggestion changed")
                else:
                    require(not report.get("suggestion") and not report.get("question"),
                            "restricted suggestion exposed after upgrade")
                require(not editor("ai/tools")["installed"], "upgrade exposed a write tool")
                controls = editor("ai/controls")
                require(not any(controls.values()), "upgrade granted high-risk tool access")
                editor("ai/controls/history", dict(before=0), status=403)
                editor("ai/proposals/submit", dict(tool=TOOL, turnId=turn["id"]), status=403)
    print("Pre-approval database retained its graph, session and grants after upgrade and two starts",
          "suggestion", report["state"])


def confirmed(call, person, path, **change):
    ticket = call(path + "/review", dict(change, proof=dict(password=person["password"])))
    return call(path + "/apply", dict(change, token=ticket["token"]))


def acknowledged(call, path, **change):
    ticket = call(path + "/review", change)
    return call(path + "/apply", dict(change, token=ticket["token"]))


def decision(call, proposal, action):
    change = dict(id=proposal["id"], action=action, revision=proposal["revision"])
    return acknowledged(call, "ai/proposals", decision=change)


def check_isolation(current):
    """Exercise the complete package with no Node, then with AI disabled."""
    with fresh(current) as (root, env, owner):
        env["MATRESTRA_MONITOR_CIDRS"] = "127.0.0.1/32"
        with serve(current, root, env, OPTIONS) as port:
            admin = login(port, owner)
            for name in ("catalog", "services"):
                module_state(admin, name, True)
            user = operator(admin, port, "watcher", "engine.create", "engine.edit",
                            "services.read", "services.create", "services.manage", "services.probe")
            call = login(port, user)
            require(call("ai/check", dict(protocol=1))["state"] == "node_unavailable",
                    "missing Node was not reported")
            graph = create(call)
            draft = call("engine/detail", dict(id=graph))
            address = dict(source="http", label="local", target=f"http://127.0.0.1:{port}/healthz",
                           expectedStatus=200, timeoutMs=3000)
            # Manual probes only, so a timer cannot race the history check.
            config = dict(name="host", owner="watcher", intervalSeconds=60, failures=2,
                          enabled=False, addresses=[address])
            policy = call("services/apply", dict(policy=config))
            ref = dict(id=policy["id"], revision=policy["revision"])
            first = call("services/probe", ref)
            require(first["latest"][0]["status"] == 200, "probe failed without Node")

            module_state(admin, "ai", False)
            call("ai/check", dict(protocol=1), status=403)
            call("ai/tools", status=403)
            second = call("services/probe", ref)
            require(second["latest"][0]["status"] == 200 and len(second["history"]) == 2,
                    "monitor history interrupted by AI disable")
            saved = call("engine/save", dict(id=graph, name="manual", revision=1, draft=draft["draft"]))
            require(saved["revision"] == 2 and not call("engine/history", dict(id=graph)),
                    "manual editing interrupted by AI disable")
    print("Complete package retained manual editing and loopback monitoring without Node and after AI disable")


def check_restore(current):
    with fresh(current) as (root, env, owner):
        with serve(current, root, env, OPTIONS) as port:
            admin = login(port, owner)
            author = operator(admin, port, "author", "engine.create", "engine.edit", "ai.propose")
            auditor = operator(admin, port, "auditor", "ai.approve")
            manager = operator(admin, port, "manager", "ai.tools")
            editor, review, manage = [login(port, p) for p in (author, auditor, manager)]
            graph = create(editor)
            member = editor("me")["member"]
            policy = dict(tool=TOOL, graphId=graph, memberId=member["id"],
                          memberRevision=member["revision"], revision=0, enabled=True)
            acknowledged(manage, "ai/tools", policy=policy, targetRevision=1)

            def approve(revision):
                turn = suggest(editor, graph, revision)
                item = editor("ai/proposals/submit", dict(tool=TOOL, turnId=turn["id"]))
                return decision(review, item, "approve")

            saved = decision(editor, approve(1), "execute")
            pending = approve(2)
            stale = dict(id=pending["id"], action="execute", revision=pending["revision"])
            before = editor("ai/proposals/review", dict(decision=stale))
            require(saved["receipt"]["state"] == "committed" and pending["state"] == "approved",
                    "invalid recovery fixture")

        def run(*args):
            return subprocess.check_output([current, *args], cwd=root, env=env, timeout=30)

        recovered = ["--data", "restored", "--key-file", "key"]
        run("backup", "create", "snapshot", *OPTIONS)
        run("backup", "verify", "snapshot", *OPTIONS)
        run("backup", "restore", "snapshot", *recovered)
        report = json.loads(run("reconcile", "list", *recovered))
        require(report["Frozen"] and not report["Pending"], "unexpected restore admission")
        run("reconcile", "resume", report["Instance"], *recovered)
        with serve(current, root, env, recovered) as port:
            editor = login(port, author)

            def read(item):
                return editor("ai/proposals/detail", dict(id=item["id"]))["proposal"]

            require(read(saved)["receipt"] == saved["receipt"], "original receipt changed")
            revoked = read(pending)
            require(revoked["state"] == "revoked" and revoked["receipt"]["state"] == "not_sent"
                    and not revoked["actions"], "approval crossed restore boundary")
            require(not editor("ai/tools")["installed"], "write policy survived restore")
            policies = login(port, manager)("ai/tools")["policies"]
            require(len(policies) == 1 and not policies[0]["enabled"] and policies[0]["revision"] == 2,
                    "restored manager policy was not reset")
            editor("ai/proposals/apply", dict(decision=stale, token=before["token"]), status=409)
            editor("ai/proposals/review", dict(decision=stale), status=409)
            require(editor("engine/detail", dict(id=graph))["revision"] == 2, "restored write replayed")
            require(not editor("engine/history", dict(id=graph)), "restoration started a run")
    print("AI restore retained the original receipt, revoked pending approval and disabled draft writes")


if __name__ == "__main__":
    old, new = [Path(arg).resolve() for arg in sys.argv[1:]]
    upgrade(old, new)
    check_restore(new)
