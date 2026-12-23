"""Exercise the packaged service, independent of the checkout and PATH."""
import http.client
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time


def smoke(executable):
    with tempfile.TemporaryDirectory() as temp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        env = {"PATH": "", "HOME": temp, "TMPDIR": temp}
        cmd = [executable, "serve", "--listen", f"127.0.0.1:{port}"]
        bad = subprocess.run(cmd, cwd=temp, env=env, capture_output=True, timeout=10)
        if not bad.returncode or b"data is required" not in bad.stderr:
            raise RuntimeError("missing configuration was accepted")
        subprocess.run([executable, "keygen", "master"], check=True, env=env, cwd=temp)
        options = ["--data", "db", "--key-file", "master"]
        for _ in range(2):
            subprocess.run([executable, "migrate", *options], check=True, env=env, cwd=temp)
        process = subprocess.Popen([*cmd, *options], env=env, cwd=temp)
        try:
            end = time.monotonic() + 20
            for path, value in (("/readyz", "ready"), ("/healthz", "ok")):
                while True:
                    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
                    try:
                        conn.request("GET", path)
                        result = conn.getresponse()
                        if result.status != 200 or json.load(result) != {"status": value}:
                            raise RuntimeError(path)
                        break
                    except ConnectionRefusedError:
                        if process.poll() is not None or time.monotonic() >= end:
                            raise RuntimeError("server did not start")
                        time.sleep(.05)
                    finally:
                        conn.close()
            process.terminate()
            if process.wait(timeout=20) != 0:
                raise RuntimeError("unclean shutdown")
        finally:
            if process.poll() is None:
                process.kill()
                process.wait()
        backup = [executable, "backup"]
        for action in ("create", "verify", "restore"):
            target = "restored" if action == "restore" else "db"
            subprocess.run([*backup, action, "snap", "--data", target, "--key-file", "master"],
                           cwd=temp, env=env, timeout=20, check=True)
        frozen = subprocess.run([*cmd, "--data", "restored", "--key-file", "master"],
                                cwd=temp, env=env, timeout=10, capture_output=True)
        if not frozen.returncode or b"reconciliation required" not in frozen.stderr:
            raise RuntimeError("restored database did not fail closed")
        reconcile = [executable, "reconcile"]
        restored = ["--data", "restored", "--key-file", "master"]
        report = json.loads(subprocess.check_output([*reconcile, "list", *restored], cwd=temp, env=env))
        if not report["Frozen"] or report["Pending"]:
            raise RuntimeError("unexpected recovery report")
        subprocess.run([*reconcile, "resume", report["Instance"], *restored],
                       cwd=temp, env=env, timeout=10, check=True)
        checked = json.loads(subprocess.check_output([*reconcile, "list", *restored], cwd=temp, env=env))
        if checked["Frozen"]:
            raise RuntimeError("database remained frozen")
    print("Isolated startup, readiness and SIGTERM passed")


if __name__ == "__main__":
    smoke(str(Path(sys.argv[1]).resolve()))
