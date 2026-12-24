"""The management process supplies arguments. No request is shell source."""
import fcntl
import hashlib
import json
import os
import secrets
import stat
import subprocess
import sys
import tempfile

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


def command():
    args = req["Args"]
    if not os.access(args[0], os.X_OK):
        result.update(status="blocked", exit=-1)
        return
    if req["Check"]:
        return
    with tempfile.TemporaryFile() as capture:
        ended = subprocess.run(args, cwd="/", stdin=subprocess.DEVNULL, stdout=capture,
                               stderr=subprocess.STDOUT, timeout=8, check=False,
                               env={"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"})
        capture.seek(0)
        result.update(output=capture.read(16385).decode(errors="replace"), exit=ended.returncode)
        if ended.returncode:
            result.update(status="failed", retryable=ended.returncode == 75)


if req["Kind"] in ("read", "write"):
    files()
else:
    command()
print(json.dumps(result))
