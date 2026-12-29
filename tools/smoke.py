"""Exercise the packaged service, independent of the checkout and PATH."""
from contextlib import contextmanager
import http.client
import json
import os
from pathlib import Path
import re
import socket
import secrets
import signal
import subprocess
import sys
import tempfile
import time


# Public httpx, IAM and module lifecycle errors used by package checks.
PUBLIC_CODES = {
    "invalid_input", "invalid_request", "missing_enable", "json_required", "authentication_required",
    "permission_denied", "secure_transport_required", "setup_unavailable", "module_unavailable",
    "conflict", "space_stopped", "last_administrator", "refresh_impact", "retry_later",
    "configuration_impact_unavailable", "storage_busy", "internal_error",
}


def unexpected_status(response, expected):
    # Paths may include parameters. Never inspect a successful response for error details.
    message = f"HTTP expected {expected}, got {response.status}"
    header = response.getheader("X-Request-ID")
    problem = {}
    if 400 <= response.status < 600:
        try:
            data = response.read(1025)
            value = json.loads(data) if len(data) <= 1024 else None
            if isinstance(value, dict):
                problem = value
        except (ValueError, OSError, http.client.HTTPException, RecursionError):
            pass
    body = problem.get("requestId")
    request_id = header or body
    if header and body and header != body:
        message += " requestId=conflict"
    elif isinstance(request_id, str) and re.fullmatch("[A-Z2-7]{26}", request_id):
        message += f" requestId={request_id}"
    code = problem.get("code")
    if isinstance(code, str) and code in PUBLIC_CODES:
        message += f" code={code}"
    return message


def isolated_env(root):
    env = {"PATH": "", "HOME": str(root), "TMPDIR": str(root)}
    if os.name == "nt":
        env.update(SystemRoot=os.environ["SystemRoot"], TEMP=str(root), TMP=str(root))
    return env


def start_host(command, root, env):
    # Target only this host when sending a Windows console break.
    flags = subprocess.CREATE_NEW_PROCESS_GROUP if os.name == "nt" else 0
    return subprocess.Popen(command, cwd=root, env=env, creationflags=flags)


def stop_host(process):
    try:
        if process.poll() is None:
            if os.name == "nt":
                process.send_signal(signal.CTRL_BREAK_EVENT)
            else:
                process.terminate()
        if process.wait(timeout=20) != 0:
            raise RuntimeError("Host failed on shutdown")
    finally:
        if process.poll() is None:
            process.kill()
            process.wait()


def request(port, path, body=None, cookie=None, status=200):
    headers = {"Content-Type": "application/json"}
    if cookie:
        headers["Cookie"] = cookie
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    try:
        conn.request("POST" if body is not None else "GET", path, json.dumps(body) if body is not None else None, headers)
        response = conn.getresponse()
        if response.status != status:
            raise RuntimeError(unexpected_status(response, status))
        return json.load(response), response.getheader("Set-Cookie", "").split(";")[0]
    finally:
        conn.close()


@contextmanager
def serve(executable, root, env, options):
    """Run one isolated packaged host and require a clean shutdown."""
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    command = [executable, "serve", *options, "--listen", f"127.0.0.1:{port}"]
    process = start_host(command, root, env)
    try:
        deadline = time.monotonic() + 20
        while True:
            try:
                request(port, "/readyz")
                break
            except ConnectionRefusedError:
                if process.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError("Isolated host failed to start")
                time.sleep(.05)
        yield port
    finally:
        stop_host(process)


def smoke(executable):
    with tempfile.TemporaryDirectory() as temp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        env = isolated_env(temp)
        cmd = [executable, "serve", "--listen", f"127.0.0.1:{port}"]
        bad = subprocess.run(cmd, cwd=temp, env=env, capture_output=True, timeout=10)
        if not bad.returncode or b"data is required" not in bad.stderr:
            raise RuntimeError("missing configuration was accepted")
        subprocess.run([executable, "keygen", "master"], check=True, env=env, cwd=temp)
        options = ["--data", "db", "--key-file", "master"]
        for _ in range(2):
            subprocess.run([executable, "migrate", *options], check=True, env=env, cwd=temp)
        setup = [executable, "setup-code", *options]
        code = subprocess.check_output(setup, cwd=temp, env=env, timeout=10).decode().strip()
        process = start_host([*cmd, *options], temp, env)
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
            creds = {"space": "alpha", "handle": "operator", "password": secrets.token_urlsafe(24)}
            request(port, "/api/v1/setup", dict(creds, code=code, name="sample",
                                                displayName="operator", business=[]))
            _, session = request(port, "/api/v1/login", creds)
            profile, _ = request(port, "/api/v1/me", cookie=session)
            if profile["space"]["slug"] != "alpha":
                raise RuntimeError("unexpected login space")
        finally:
            stop_host(process)
        if subprocess.run(setup, cwd=temp, env=env, timeout=10, capture_output=True).returncode == 0:
            raise RuntimeError("setup remained open")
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
        process = start_host([*cmd, *restored], temp, env)
        try:
            end = time.monotonic() + 20
            while True:
                try:
                    request(port, "/api/v1/me", cookie=session, status=401)
                    break
                except ConnectionRefusedError:
                    if process.poll() is not None or time.monotonic() >= end:
                        raise RuntimeError("restored service did not start")
                    time.sleep(.05)
            request(port, "/api/v1/login", creds)
        finally:
            stop_host(process)
    print("Isolated startup, bootstrap, login, shutdown and restored session invalidation passed")


if __name__ == "__main__":
    smoke(str(Path(sys.argv[1]).resolve()))
