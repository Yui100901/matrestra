"""Fixed SSH entry point for a dedicated unprivileged Linux build account."""
import base64
import fcntl
import errno
import hashlib
import shutil
import unicodedata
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


class SourceStream:
    """Consume exactly the declared tar bytes, including the closing blocks."""
    def __init__(self, source, size):
        self.source = source
        self.remaining = size
        self.digest = hashlib.sha256()

    def read(self, length):
        if not self.remaining:
            return b""
        data = self.source.read(min(length, self.remaining))
        if not data:
            raise ValueError()
        self.remaining -= len(data)
        self.digest.update(data)
        return data

    def finish(self, expected):
        while self.remaining:
            self.read(128 * 1024)
        if self.source.read(1) or self.digest.hexdigest() != expected:
            raise ValueError()


def checkout(root, source, size, digest):
    if size == 0 and not digest:
        if source.read(1):
            raise ValueError()
        return
    if size < 1024 or size % 512 or not digest:
        raise ValueError()
    data = SourceStream(source, size)
    with tarfile.open(fileobj=data, mode="r|", bufsize=128 * 1024) as files:
        for entry in files:
            parts = entry.name.split("/")
            if (entry.type != tarfile.REGTYPE or entry.size < 0 or entry.size > size or
                    entry.sparse is not None or entry.mode not in (0o644, 0o755) or
                    any(part in ("", ".", "..") or part.lower() in (".git", ".lfsconfig") or
                        ":" in part or "\\" in part or part.endswith(".") or part.strip() != part or
                        any(unicodedata.category(c) in ("Cc", "Cs") for c in part) for part in parts)):
                raise ValueError()
            # Component-at-a-time opens keep paths relative to our private
            # directory, including paths longer than a single OS path argument.
            fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
            try:
                for part in parts[:-1]:
                    try:
                        os.mkdir(part, 0o700, dir_fd=fd)
                    except FileExistsError:
                        pass
                    child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
                    os.close(fd)
                    fd = child
                raw = os.open(parts[-1], os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW,
                              0o700 if entry.mode & 0o111 else 0o600, dir_fd=fd)
                with os.fdopen(raw, "wb") as out, files.extractfile(entry) as f:
                    shutil.copyfileobj(f, out, 128 * 1024)
                    if out.tell() != entry.size:
                        raise ValueError()
            finally:
                os.close(fd)
            files.members.clear()
    data.finish(digest)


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


def build(request, base, archive):
    root = base / "work"
    try:
        root.mkdir()
        checkout(root, sys.stdin.buffer, request.get("ArchiveSize", 0), request.get("ArchiveDigest"))
    except (ValueError, EOFError, OSError, tarfile.TarError) as error:
        # Keep the SSH writer from getting a broken pipe before it can
        # receive this definite pre-execution failure.
        while sys.stdin.buffer.read(128 * 1024):
            pass
        full = isinstance(error, OSError) and error.errno in (errno.ENOSPC, errno.EDQUOT)
        reason = "source_full" if full else ("source_io" if isinstance(error, OSError) else "source_invalid")
        return dict(Status="failed", Exit=-1, Failure=reason)
    output = base / "value"
    env = dict(request["Env"], HOME=str(base), TMPDIR=str(base), LANG="C.UTF-8",
               PATH="/usr/local/bin:/usr/bin:/bin", MATRESTRA_WORKSPACE=str(root),
               MATRESTRA_OUTPUT=str(output))
    pins = request["Pins"] or []
    for pin in pins:
        if "=" not in pin["alias"]:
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
            i = 0
            try:
                reply["Output"] = read_value(output)
                reply["Platform"] = platform_id()
                fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
                try:
                    products = request.get("Products") or []
                    for i, v in enumerate(products, 1):
                        scan_content(fd, v["path"], v["kind"], archive)
                    archive.flush()
                    archive.seek(0)
                    reply["ProductCount"] = len(products)
                finally:
                    os.close(fd)
            except (ValueError, OSError) as error:
                reply.pop("Output", None)
                full = isinstance(error, OSError) and error.errno in (errno.ENOSPC, errno.EDQUOT)
                reply.update(Status="failed", FailedProduct=i,
                             Failure="product_full" if full else "product_capture")
        return reply
    finally:
        for fd in fds:
            os.close(fd)


if os.geteuid() == 0 or sys.platform != "linux":
    raise ValueError()
os.umask(0o077)
with tempfile.TemporaryDirectory(dir="/tmp", prefix="matrestra-") as tmp:
    # Capture to an anonymous local file. A later unsafe or unreadable
    # output cannot leave a success reply and a partial set on the wire.
    with tempfile.TemporaryFile(dir=tmp) as archive:
        result = build(json.loads(sys.stdin.buffer.readline()), Path(tmp), archive)
        sys.stdout.buffer.write(json.dumps(result).encode("utf-8") + b"\n")
        if result.get("ProductCount"):
            shutil.copyfileobj(archive, sys.stdout.buffer, 128 * 1024)
        sys.stdout.buffer.flush()
