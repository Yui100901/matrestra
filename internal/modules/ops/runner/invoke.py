"""The management process supplies arguments. No request is shell source."""
import fcntl
import hashlib
import json
import os
import secrets
import selectors
import signal
import stat
import subprocess
import sys
import time

req = json.load(sys.stdin)
result = {"status": "success", "exit": 0}


def read_file(directory, name):
    try:
        fd = os.open(name, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW, dir_fd=directory)
    except FileNotFoundError:
        return "missing", b""
    with os.fdopen(fd, "rb") as f:
        st = os.fstat(fd)
        if not stat.S_ISREG(st.st_mode) or st.st_nlink != 1 or st.st_size > 16384:
            raise ValueError()
        payload = f.read(16385)
        if len(payload) > 16384:
            raise ValueError()
    return hashlib.sha256(payload).hexdigest(), payload


def files():
    parts = req["Root"].strip("/").split("/") + req["Path"].split("/")
    if any(p in ("", "..", ".") for p in parts):
        raise ValueError()
    directory = os.open("/", os.O_DIRECTORY)
    for component in parts[:-1]:
        parent = directory
        directory = os.open(component, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
        os.close(parent)
    fcntl.flock(directory, fcntl.LOCK_EX | fcntl.LOCK_NB)
    name = parts[-1]
    before, content = read_file(directory, name)
    result.update(before=before, after=before,
                  changed=bool(req["Baseline"]) and req["Baseline"] != before)
    if req["Kind"] == "read":
        if before == "missing":
            raise ValueError()
        if not req["Check"]:
            result["output"] = content.decode()
        return
    payload = req["Content"].encode()
    digest = hashlib.sha256(payload).hexdigest()
    result["changed"] = before != digest
    if req["Check"]:
        if not os.access(".", os.W_OK, dir_fd=directory):
            raise PermissionError()
        return
    if before != req["Expected"] or (req["Baseline"] and before != req["Baseline"]):
        result.update(status="blocked", exit=-1)
        return
    if before == digest:
        return
    tmp = ".matrestra-" + secrets.token_hex(12)
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=directory)
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(payload)
            f.flush()
            os.fsync(f.fileno())
        if read_file(directory, name)[0] != before:
            result.update(status="blocked", exit=-1)
            return
        os.replace(tmp, name, src_dir_fd=directory, dst_dir_fd=directory)
        os.fsync(directory)
        result["after"] = read_file(directory, name)[0]
        if result["after"] != digest:
            raise RuntimeError()
    finally:
        try:
            os.unlink(tmp, dir_fd=directory)
        except FileNotFoundError:
            pass


def captured(data):
    if len(data) > 16384:
        return "[输出超限]"
    try:
        return data.decode()
    except UnicodeDecodeError:
        return "[已脱敏]"


def command():
    args = req["Args"]
    if not os.access(args[0], os.X_OK):
        result.update(status="blocked", exit=-1)
        return
    if req["Check"]:
        return
    started = time.monotonic()
    timeout = req.get("Timeout", 8)
    deadline = started + timeout
    stdout, stderr = bytearray(), bytearray()
    with subprocess.Popen(args, cwd="/", stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, start_new_session=True,
                          env={"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}) as proc:
        # Drain both streams even after the display limit. Never buffer the
        # full output on the remote disk or let a full stderr pipe deadlock.
        try:
            with selectors.DefaultSelector() as streams:
                streams.register(proc.stdout, selectors.EVENT_READ, stdout)
                streams.register(proc.stderr, selectors.EVENT_READ, stderr)
                while streams.get_map():
                    remaining = deadline - time.monotonic()
                    if remaining <= 0:
                        raise subprocess.TimeoutExpired(args, timeout)
                    for key, _ in streams.select(remaining):
                        chunk = os.read(key.fd, 65536)
                        if not chunk:
                            streams.unregister(key.fileobj)
                        else:
                            key.data.extend(chunk[:16385 - len(key.data)])
            code = proc.wait(timeout=max(0, deadline - time.monotonic()))
            result.update(exit=code)
            if code:
                result.update(status="failed", retryable=code == 75)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            proc.wait()
            result.update(status="timeout", exit=-1)
    result.update(output=captured(stdout), stderr=captured(stderr),
                  durationMs=max(1, int((time.monotonic() - started) * 1000)))


if req["Kind"] in ("read", "write"):
    files()
else:
    command()
print(json.dumps(result))
