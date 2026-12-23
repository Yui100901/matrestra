"""Replace a real package while retaining only authorized catalog summaries."""
from contextlib import closing
from pathlib import Path
import secrets
import sqlite3
import subprocess
import tempfile

from smoke import request, serve


def check_retention(inventory, directory):
    with tempfile.TemporaryDirectory(prefix="matrestra-retain-") as temp:
        root = Path(temp)
        env = {"PATH": "", "HOME": temp, "TMPDIR": temp}
        options = ["--data", "db", "--key-file", "key"]

        def command(exe, *args, ok=True):
            run = subprocess.run([exe, *args, *options], env=env, cwd=root,
                                 capture_output=True, text=True, timeout=20)
            if (run.returncode == 0) != ok:
                raise RuntimeError(f"{exe.name} {args[0]} unexpected exit {run.returncode}")
            return run.stdout.strip()

        subprocess.run([inventory, "keygen", "key"], cwd=root, env=env, check=True)
        setup = command(inventory, "setup-code")
        owner = dict(space="east", handle="owner", password=secrets.token_urlsafe(24))
        account = dict(space="east", handle="reader", password=secrets.token_urlsafe(24))
        query = dict(limit=5, includeRetired=True)

        def api(path, body=None, cookie=None, status=200):
            return request(port, "/api/v1/" + path, body, cookie or admin, status)[0]

        def switch(name, value):
            plan = api("modules/" + name + "/preview", {"enable": value})
            api("modules/apply", {"token": plan["token"]})

        with serve(inventory, root, env, options) as port:
            request(port, "/api/v1/setup", dict(owner, code=setup, name="East", displayName="Owner", business=[]))
            _, admin = request(port, "/api/v1/login", owner)
            switch("catalog", True)
            switch("nodes", True)
            password = secrets.token_urlsafe(24)
            member = api("iam/members", dict(kind="person", handle=account["handle"], displayName="Reader",
                                             initialPassword=password))
            _, first = request(port, "/api/v1/login", dict(account, password=password))
            api("me/password", {"current": password, "next": account["password"]}, first)
            _, user = request(port, "/api/v1/login", account)
            for name, points in (("read", ["catalog.read"]), ("write", ["nodes.types", "nodes.define",
                                                                         "nodes.create", "nodes.read"])):
                role = api("iam/roles", dict(name=name, permissions=points))
                api("iam/bindings", dict(memberId=member["id"], roleId=role["id"], roleRevision=role["revision"],
                                         scopes=[dict(project="*", environment="*", node="*", object="*")]))
            schema = dict(properties=[], events=[], actions=[])
            definition = api("nodes/types/publish", dict(definition=dict(kind="server", name="server", schema=schema)), user)
            change = dict(action="create", name="east-server", typeId=definition["id"], version=1, endpoints=[])
            node = api("nodes/save", dict(change=change), user)
            before = api("catalog/search", query, user)
            if before["total"] != 1 or before["items"][0]["id"] != node["id"]:
                raise RuntimeError("Missing resource projection")

        command(inventory, "archive-module", "nodes", ok=False)
        with serve(inventory, root, env, options) as port:
            _, admin = request(port, "/api/v1/login", owner)
            switch("nodes", False)
        command(directory, "migrate", ok=False)
        command(inventory, "archive-module", "iam", ok=False)
        command(inventory, "archive-module", "nodes")
        with serve(directory, root, env, options) as port:
            _, admin = request(port, "/api/v1/login", owner)
            _, user = request(port, "/api/v1/login", account)
            api("nodes", cookie=user, status=404)
            api("modules/nodes/preview", {"enable": True}, status=404)
            api("catalog/search", query, status=403)
            before["items"][0]["historical"] = True
            if api("catalog/suggest", query, user)["total"] != 0:
                raise RuntimeError("Offline target was suggested")
            if api("catalog/search", query, user) != before:
                raise RuntimeError("Retained summary changed")

        command(directory, "backup", "create", "retained")
        command(directory, "backup", "verify", "retained")
        db = root / "db/matrestra.sqlite"
        with closing(sqlite3.connect(db)) as conn:
            conn.execute("INSERT INTO schedules VALUES('waiting','nodes','test',1,1)")
            conn.commit()
            command(inventory, "archive-module", "nodes", ok=False)
            command(directory, "migrate", ok=False)
            conn.execute("DELETE FROM schedules WHERE id='waiting'")
            conn.commit()
            signature, = conn.execute("SELECT signature FROM module_archives WHERE module='nodes'").fetchone()
            conn.execute("UPDATE module_archives SET signature='bad'")
            conn.commit()
            command(directory, "migrate", ok=False)
            conn.execute("UPDATE module_archives SET signature=?", (signature,))
            checksum, = conn.execute("SELECT checksum FROM platform_migrations WHERE module='nodes' AND version=1").fetchone()
            conn.execute("UPDATE platform_migrations SET checksum='bad' WHERE module='nodes' AND version=1")
            conn.commit()
            command(directory, "migrate", ok=False)
            command(inventory, "migrate", ok=False)
            conn.execute("UPDATE platform_migrations SET checksum=? WHERE module='nodes' AND version=1", (checksum,))
            conn.commit()

        with serve(inventory, root, env, options) as port:
            _, admin = request(port, "/api/v1/login", owner)
            _, user = request(port, "/api/v1/login", account)
            api("nodes", cookie=user, status=403)
            switch("nodes", True)
            if api("nodes", cookie=user) != [node]:
                raise RuntimeError("Node history was lost")
            switch("nodes", False)
        command(directory, "migrate", ok=False)  # previous archive is stale
        print("Retained catalog summary, restricted package and verified reinstall passed")
