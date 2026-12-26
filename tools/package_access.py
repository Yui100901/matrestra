"""Compare public behavior of the installed packages in disposable processes."""
from contextlib import closing
import secrets
import sqlite3
import subprocess
import time

from smoke import isolated_env, request, serve


def check_access(executable, root, package):
    env = isolated_env(root)
    options = ["--data", "db", "--key-file", "key"]
    setup = subprocess.check_output([executable, "setup-code", *options],
                                    cwd=root, env=env, text=True).strip()
    operator = dict(space="east", handle="owner", password=secrets.token_urlsafe(24))
    with serve(executable, root, env, options) as port:
        request(port, "/api/v1/setup", dict(operator, code=setup, name="east",
                                            displayName="Owner", business=[]))
        _, admin = request(port, "/api/v1/login", operator)

        def api(path, body=None, cookie=admin, status=200):
            return request(port, "/api/v1/" + path, body, cookie, status)[0]

        module = {"module": "notes"}
        state = {entry["id"]: entry["state"] for entry in api("modules")}
        if {m for m, value in state.items() if value == "enabled"} != {"platform", "iam"}:
            raise RuntimeError("Unexpected initial module selection")
        if "catalog" not in state:
            api("catalog/search", {"limit": 1}, status=404)
        else:
            api("catalog/search", {"limit": 1}, status=403)
        api("notifications/smtp", status=404)
        if "vault" not in state:
            api("vault", status=404)
        if "identity" not in state:
            api("devices", status=404)
        else:
            api("devices", status=403)
        if "nodes" not in state:
            api("nodes", status=404)
        else:
            api("nodes", status=403)
        api("containers", {"projectId": "absent", "offset": 0}, status=403 if "containers" in state else 404)
        api("events/board", {"id": "absent"}, status=403 if "events" in state else 404)
        api("notices/list", {"nodeId":"absent"}, status=403 if "notices" in state else 404)
        api("actions/nodes", status=403 if "actions" in state else 404)
        api("telemetry/nodes", status=403 if "telemetry" in state else 404)
        api("batches/list", {"before": 0}, status=403 if "batches" in state else 404)
        api("scenes/catalog", {"id":"denied"}, status=403 if "scenes" in state else 404)
        api("clients/list", {}, status=403 if "clients" in state else 404)
        if package == "flows":
            for name in ("catalog", "projects", "engine", "scenes", "clients"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("scenes/catalog", {"id":"denied"}, status=403)
            api("clients/list", {}, status=403)
            api("actions/nodes", status=404)
            return None
        if package in ("sensors", "wss", "mqtt", "iot", "rooms"):
            channels = ("https", "mqtt", "wss") if package in ("iot", "rooms") else ("https" if package == "sensors" else package,)
            for name in ("catalog", "nodes", "identity", *channels, "telemetry"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            for name in ("events", "notices", "actions"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            if package in ("iot", "rooms"):
                plan = api("modules/batches/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
                api("batches/list", {"before": 0}, status=403)
            api("events/board", {"id": "missing"}, status=403)
            api("notices/list", {"nodeId":"missing"}, status=403)
            api("telemetry/read", {"id": "missing"}, status=403)
            api("licenses/search", {}, status=404)
            if package in ("iot", "rooms"):
                for name in (("projects", "engine", "scenes", "clients") if package == "rooms" else ("projects", "scenes", "clients")):
                    plan = api("modules/" + name + "/preview", {"enable": True})
                    api("modules/apply", {"token": plan["token"]})
                api("scenes/catalog", {"id":"denied"}, status=403)
                api("clients/list", {}, status=403)
            api("engine", status=403 if package == "rooms" else 404)
            return None
        api("products", status=403 if "products" in state else 404)
        api("licenses/search", {"productId": "outside", "limit": 10}, status=403 if "licenses" in state else 404)
        api("ai/status", status=403 if "ai" in state else 404)
        api("ai/check", {"protocol": 1}, status=403 if "ai" in state else 404)
        api("engine", status=403 if "engine" in state else 404)
        api("projects/search", {}, status=403 if "projects" in state else 404)
        api("ssh/detail", {"id": "absent"}, status=403 if "ssh" in state else 404)
        if package == "ssh":
            for name in ("catalog", "nodes", "vault", "ssh"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("ssh/probe", {}, status=403)
            return None
        api("services/detail", {}, status=403 if "services" in state else 404)
        if package == "services":
            for name in ("catalog", "services",):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("services/detail", {}, status=403)
            return None
        api("logs/open", {}, status=403 if "logs" in state else 404)
        if package == "logs":
            for name in ("catalog", "services", "logs",):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("logs/open", {}, status=403)
            return None
        api("ops/detail", {}, status=403 if "ops" in state else 404)
        if package == "ops":
            for name in ("catalog", "nodes", "vault", "ssh", "services", "logs", "ops",):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("ops/detail", {}, status=403)
            return None
        api("delivery/repositories", {}, status=403 if "delivery" in state else 404)
        if package in ("delivery", "containers"):
            for name in ("catalog", "nodes", "vault", "ssh", "projects", "engine", "delivery",):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("delivery/repositories", {}, status=403)
            if package == "containers":
                for enable in (True, False):
                    plan = api("modules/containers/preview", {"enable": enable})
                    api("modules/apply", {"token": plan["token"]})
                    api("containers/inventory", {"projectId": "absent"}, status=403)
                if "delivery" not in {m["id"] for m in api("modules") if m["state"] == "enabled"}:
                    raise RuntimeError("Stopping containers affected ordinary delivery")
            return None
        if package == "projects":
            for name in ("catalog", "projects"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("projects/search", {}, status=403)
            return None
        if package == "ai":
            for name in ("vault", "engine", "ai"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("ai/status", status=403)
            api("ai/check", {"protocol": 1}, status=403)
            plan = api("modules/ai/preview", {"enable": False})
            api("modules/apply", {"token": plan["token"]})
            api("ai/status", status=403)
            if {m["id"] for m in api("modules") if m["state"] == "enabled"} != {"platform", "iam", "vault", "engine"}:
                raise RuntimeError("Stopping the assistant affected another module")
            return None
        if package == "engine":
            plan = api("modules/engine/preview", {"enable": True})
            api("modules/apply", {"token": plan["token"]})
            api("engine/steps", status=403)
            api("engine/save", {"name": "denied"}, status=403)
            return None
        if package in ("license", "complete"):
            commercial = ("catalog", "nodes", "identity", "https", "products", "licenses")
            for name in commercial:
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            enabled = {m["id"] for m in api("modules") if m["state"] == "enabled"}
            if enabled != {"platform", "iam", *commercial}:
                raise RuntimeError("Unexpected license center activation")
            if package == "complete":
                api("vault", status=403)
            api("products", status=403)
            api("licenses/search", {"productId": "outside", "limit": 10}, status=403)
            api("products/preview", {"action": "create", "name": "denied"}, status=403)
            api("objects/list", module, status=404)
            return None
        if package == "inventory":
            for name in ("catalog", "nodes"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("nodes", status=403)
            api("objects/list", module, status=404)
            return None
        if package == "directory":
            plan = api("modules/catalog/preview", {"enable": True})
            api("modules/apply", {"token": plan["token"]})
            api("catalog/search", {"limit": 1}, status=403)
            api("objects/list", module, status=404)
            return None
        if package == "notifications":
            api("objects/list", module, status=404)
            for name in ("vault", "notifications"):
                plan = api("modules/" + name + "/preview", {"enable": True})
                api("modules/apply", {"token": plan["token"]})
            api("notifications/smtp", status=403)
            api("notifications/email", status=403)
            plan = api("modules/notifications/preview", {"enable": False})
            api("modules/apply", {"token": plan["token"]})
            api("notifications/smtp", status=404)
            with closing(sqlite3.connect(f"file:{root}/db/matrestra.sqlite?mode=ro", uri=True)) as db:
                if db.execute("SELECT 1 FROM schedules WHERE module='notifications'").fetchone():
                    raise RuntimeError("Dormant mail module retained a clock")
            return None
        if package == "resources":
            api("vault", status=403)
            plan = api("modules/vault/preview", {"enable": True})
            api("modules/apply", {"token": plan["token"]})
            api("vault", status=403)
            api("vault/probe", {"value": "unauthorized"}, status=400)
            check_vault(api, port, request)
            return None
        if package == "core":
            api("objects/list", module, status=404)
            api("modules/notes/preview", {"enable": True}, status=404)
            if len(api("iam/authorization")["roles"]) != 3:
                raise RuntimeError("Business duty present in core package")
            return None

        def enable(value):
            plan = api("modules/notes/preview", {"enable": value})
            expected = "enabled" if value else "disabled"
            if api("modules/apply", {"token": plan["token"]})["state"] != expected:
                raise RuntimeError("Unexpected module transition")

        api("objects/list", module, status=403)
        enable(True)
        if {m["id"] for m in api("modules") if m["state"] == "enabled"} != {"platform", "iam", "notes"}:
            raise RuntimeError("Unexpected enabled subset")
        api("objects/list", module, status=403)  # management does not imply execution
        roles = {r["builtin"]: r for r in api("iam/authorization")["roles"]}
        if len(roles) != 11:
            raise RuntimeError("Missing sample roles")
        password = secrets.token_urlsafe(24)
        temp = secrets.token_urlsafe(24)
        member = api("iam/members", dict(kind="person", handle="member",
                                         displayName="Member", initialPassword=temp))
        creds = dict(space="east", handle="member", password=temp)
        _, first = request(port, "/api/v1/login", creds)
        api("me/password", {"current": temp, "next": password}, first)
        _, user = request(port, "/api/v1/login", dict(creds, password=password))
        space = api("me", cookie=user)["space"]["id"]
        api("objects/list", module, user, 403)
        a = dict(project="A", environment="test", node="A1", object="alpha")
        b = dict(project="B", environment="test", node="B1", object="beta")
        custom = api("iam/roles/copy", dict(id=roles["developer"]["id"],
                                            revision=roles["developer"]["revision"], name="Readers"))
        for role, scope in ((roles["test_deployer"], a), (custom, b)):
            api("iam/bindings", dict(memberId=member["id"], roleId=role["id"],
                                     roleRevision=role["revision"], scopes=[scope]))
        alpha = dict(module, id=space + ".alpha")
        beta = dict(module, id=space + ".beta")
        listed = api("objects/list", module, user)
        count = api("objects/count", module, user)
        exported = api("objects/export", module, user)
        if (count["count"] != 1 or [item["scope"] for item in listed] != [b]
                or [item["scope"] for item in exported] != [b]
                or api("objects/detail", beta, user) != listed[0]):
            raise RuntimeError("Object projections differ")
        api("objects/detail", alpha, user, 403)
        api("objects/deploy", beta, user, 403)
        job = api("objects/deploy", alpha, user)
        # Observe the real worker without modifying the database or relying on
        # a fixed polling delay. Never print a raw identifier or credential.
        uri = f"file:{root}/db/matrestra.sqlite?mode=ro"
        with closing(sqlite3.connect(uri, uri=True)) as db:
            deadline = time.monotonic() + 20
            while True:
                effects = db.execute("SELECT operation,object_id,permission FROM sample_actions").fetchall()
                if effects:
                    if effects != [(job["id"], alpha["id"], "notes.deploy")]:
                        raise RuntimeError("Unexpected worker result")
                    break
                if time.monotonic() >= deadline:
                    raise RuntimeError("No worker result")
                time.sleep(.1)
        enable(False)
        api("objects/export", module, user, 403)
        api("objects/deploy", alpha, user, 403)
        return sorted(roles), listed[0]["scope"], job["sources"][0]["scope"]


def check_vault(api, port, request):
    # Only the installer assigns the duties. The operator has no route for
    # reading an original secret or sending arbitrary commands.
    first_password, password, value = (secrets.token_urlsafe(24) for _ in range(3))
    member = api("iam/members", dict(kind="person", handle="operator", displayName="OP",
                                     initialPassword=first_password))
    initial = dict(space="east", handle="operator", password=first_password)
    _, first = request(port, "/api/v1/login", initial)
    api("me/password", {"current": first_password, "next": password}, first)
    _, user = request(port, "/api/v1/login", dict(initial, password=password))
    role = api("iam/roles", dict(name="store", permissions=["vault.manage"]))
    api("iam/bindings", dict(memberId=member["id"], roleId=role["id"], roleRevision=role["revision"],
                             scopes=[dict(project="*", environment="*", node="*", object="*")]))
    change = dict(action="create", name="test", purpose="delivery")
    preview = api("vault/preview", change, user)
    review = api("vault/review", dict(change=change, value=value, proof=dict(password=password)), user)
    data = dict(change=change, value=value, token=review["token"])
    api("vault/apply", data, status=403)
    created = api("vault/apply", data, user)
    listed = api("vault", cookie=user)
    if [created] != listed or value in repr((preview, review, listed)):
        raise RuntimeError("Unexpected vault projection")
    api("vault/references", cookie=user, status=403)
    api("vault/apply", data, user, 409)
