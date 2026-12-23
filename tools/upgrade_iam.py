"""Exercise an existing #62 lab_full database against a newer lab_full host."""
from contextlib import contextmanager
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import time

from smoke import request


def upgrade(previous, current):
    with tempfile.TemporaryDirectory(prefix="matrestra-iam-upgrade-") as temp:
        root = Path(temp)
        options = ["--data", "db", "--key-file", "key"]
        env = {"PATH": "", "HOME": temp, "TMPDIR": temp}
        subprocess.run([previous, "keygen", "key"], cwd=root, env=env, check=True)
        code = subprocess.check_output([previous, "setup-code", *options],
                                       cwd=root, env=env, text=True).strip()
        login = {"space": "east", "handle": "creator", "password": secrets.token_urlsafe(24)}

        @contextmanager
        def serve(executable):
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                port = sock.getsockname()[1]
            cmd = [executable, "serve", *options, "--listen", f"127.0.0.1:{port}"]
            process = subprocess.Popen(cmd, cwd=root, env=env)
            try:
                end = time.monotonic() + 20
                while True:
                    try:
                        request(port, "/readyz")
                        break
                    except ConnectionRefusedError:
                        if process.poll() is not None or time.monotonic() >= end:
                            raise RuntimeError("isolated host failed to start")
                        time.sleep(.05)
                yield port
            finally:
                if process.poll() is None:
                    process.terminate()
                if process.wait(timeout=20) != 0:
                    raise RuntimeError("isolated host failed on shutdown")

        with serve(previous) as port:
            request(port, "/api/v1/setup", dict(login, code=code, displayName="creator", name="east", business=[]))
            _, cookie = request(port, "/api/v1/login", login)
            old, _ = request(port, "/api/v1/me", cookie=cookie)
        saved = None
        for _ in range(2):
            with serve(current) as port:
                _, cookie = request(port, "/api/v1/login", login)
                new, _ = request(port, "/api/v1/me", cookie=cookie)
                if (old["member"] != new["member"] or old["space"] != new["space"] or
                        old["permissions"] != new["permissions"]):
                    raise RuntimeError("membership or permissions changed")
                result, _ = request(port, "/api/v1/iam/authorization", cookie=cookie)
                if (len(result["roles"]) != 11 or len(result["bindings"]) != 2 or
                        len(result["limits"]) != len(result["permissions"])):
                    raise RuntimeError("unexpected IAM upgrade result")
                if saved is not None and result != saved:
                    raise RuntimeError("role or delegation state mutated on repeat startup")
                saved = result
    print("Previous database upgrade and repeat startup preserved identity, role and delegation state")


if __name__ == "__main__":
    upgrade(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve())
