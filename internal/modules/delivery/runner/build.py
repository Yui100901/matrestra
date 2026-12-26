"""Fixed SSH entry point for a dedicated unprivileged Linux build account."""
import base64
import fcntl
import io
import json
import os
import selectors
import signal
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path


def sealed(name, data):
    fd = os.memfd_create(name, os.MFD_ALLOW_SEALING)
    with os.fdopen(fd, "wb", closefd=False) as stream:
        stream.write(data)
    os.lseek(fd, 0, os.SEEK_SET)
    fcntl.fcntl(fd, fcntl.F_ADD_SEALS, fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW |
                fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL)
    return fd


def checkout(root, archive):
    data = base64.b64decode(archive, validate=True)
    if len(data) > 16 * 1024 * 1024:
        raise ValueError()
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:") as files:
        for entry in files:
            if (entry.type != tarfile.REGTYPE or entry.name.startswith("/") or
                    any(part in ("", ".", "..") for part in entry.name.split("/")) or
                    entry.size < 0 or entry.size > len(data)):
                raise ValueError()
            name = root / entry.name
            name.parent.mkdir(parents=True, exist_ok=True)
            with name.open("xb") as out:
                out.write(files.extractfile(entry).read())
            name.chmod(0o700 if entry.mode & 0o111 else 0o600)


def execute(cmd, env, fds, timeout, private):
    # Drain both streams without unbounded in-memory capture. Never retain
    # child output from a task allowed to read a credential.
    deadline = time.monotonic() + timeout
    log = bytearray()
    status = "timeout"
    with subprocess.Popen(["/bin/sh", "-eu", cmd], cwd=env["MATRESTRA_WORKSPACE"],
                          stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, env=env, start_new_session=True,
                          pass_fds=tuple(fds)) as child:
        try:
            with selectors.DefaultSelector() as poller:
                poller.register(child.stdout, selectors.EVENT_READ)
                while time.monotonic() < deadline:
                    if not poller.select(max(0, deadline - time.monotonic())):
                        break
                    data = os.read(child.stdout.fileno(), 65536)
                    if not data:
                        code = child.wait(timeout=max(0, deadline - time.monotonic()))
                        status = "success" if code == 0 else "failed"
                        break
                    if not private:
                        log.extend(data[:max(0, 16385 - len(log))])
        except subprocess.TimeoutExpired:
            pass
        finally:
            try:
                os.killpg(child.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            child.wait()
    if len(log) > 16384:
        log = log.rpartition(b"\n")[0] + b"\n[truncated]"
    return {"Status": status, "Exit": child.returncode, "Log": log.decode("utf8", "replace")}


def read_value(path):
    try:
        fd = os.open(path, os.O_NOFOLLOW | os.O_RDONLY | os.O_NONBLOCK)
    except FileNotFoundError:
        return ""
    with os.fdopen(fd, "rb") as stream:
        meta = os.fstat(fd)
        if not stat.S_ISREG(meta.st_mode) or meta.st_nlink != 1 or meta.st_size > 4097:
            raise ValueError()
        return stream.read(4098).decode("utf8").removesuffix("\n")


def build(request, base):
    root = base / "work"
    root.mkdir()
    if request.get("Archive"):
        checkout(root, request["Archive"])
    output = base / "value"
    env = dict(request["Env"], HOME=str(base), TMPDIR=str(base), LANG="C.UTF-8",
               PATH="/usr/local/bin:/usr/bin:/bin", MATRESTRA_WORKSPACE=str(root),
               MATRESTRA_OUTPUT=str(output))
    pins = request["Pins"] or []
    for pin in pins:
        env["MATRESTRA_REPO_" + pin["alias"].upper() + "_DIR"] = str(root / pin["directory"])
    manifest = json.dumps(dict(parameters=request["Parameters"], repositories=pins)).encode()
    fds = []

    def mount(name, data):
        fd = sealed(name, data)
        fds.append(fd)
        return "/proc/self/fd/" + str(fd)

    try:
        env["MATRESTRA_MANIFEST"] = mount("manifest", manifest)
        private = bool(request.get("Secret"))
        if private:
            env["MATRESTRA_SECRET_FILE"] = mount("input", base64.b64decode(request["Secret"], validate=True))
        script = mount("step", request["Script"].encode())
        reply = execute(script, env, fds, request["Timeout"], private)
        if reply["Status"] == "success" and not private:
            try:
                reply["Output"] = read_value(output)
                reply["Platform"] = platform_id()
                budget = [PRODUCT_BYTES]
                fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
                try:
                    products = []
                    for i, v in enumerate(request.get("Products") or [], 1):
                        products.append(read_content(fd, v["path"], v["kind"], budget))
                    reply["Products"] = products
                finally:
                    os.close(fd)
            except CapacityOverflow as error:
                reply.pop("Output", None)
                reply["Capacity"] = dict(Code=error.code, Used=error.used, Product=i)
                reply["Status"] = "failed"
            except (ValueError, OSError):
                reply["Status"] = "failed"
        return reply
    finally:
        for fd in fds:
            os.close(fd)


if os.geteuid() == 0 or sys.platform != "linux":
    raise ValueError()
os.umask(0o077)
with tempfile.TemporaryDirectory(dir="/tmp", prefix="matrestra-") as tmp:
    result = build(json.load(sys.stdin), Path(tmp))
json.dump(result, sys.stdout)
