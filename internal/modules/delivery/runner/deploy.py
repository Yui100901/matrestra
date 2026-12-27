"""Transfer and publish only verified payloads inside an operator-owned root."""
import errno
import fcntl
import json
import re
import subprocess
import sys


def subdir(fd, part, create=False):
    if create:
        try:
            os.mkdir(part, mode=0o700, dir_fd=fd)
            os.fsync(fd)
        except FileExistsError:
            pass
    return walk_dirs(fd, [part])


def put(parent, name, data, executable=False):
    fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                 0o700 if executable else 0o600, dir_fd=parent)
    with os.fdopen(fd, "wb") as dst:
        dst.write(data)
        dst.flush()
        os.fsync(fd)
    os.fsync(parent)


def inspect_slot(directory, slot, leaf="payload"):
    meta = os.stat(leaf, dir_fd=directory, follow_symlinks=False)
    kind = "directory" if stat.S_ISDIR(meta.st_mode) else "file"
    return dict(platform=platform_id(), slot=slot, kind=kind,
                **scan_content(directory, leaf, kind))


def empty():
    return dict(platform=platform_id(), slot="", kind="", digest="", executable=False)


def baseline(service):
    try:
        link = os.readlink("current", dir_fd=service)
    except FileNotFoundError:
        return empty()
    match = re.fullmatch(r"versions/([A-Z2-7]{26})/payload", link)
    if not match:
        raise ValueError()
    slot = match[1]
    directory = walk_dirs(service, ["versions", slot])
    try:
        return inspect_slot(directory, slot)
    finally:
        os.close(directory)


def exact(source, length):
    # Read only actual input. A forged path length cannot force a large
    # initial allocation. Only the relative name is ever held in memory.
    result = bytearray()
    while length:
        data = source.read(min(length, 128 * 1024))
        if not data:
            raise EOFError()
        length -= len(data)
        result.extend(data)
    return bytes(result)


def put_stream(parent, leaf, source, size, executable):
    raw = os.open(leaf, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                  0o700 if executable else 0o600, dir_fd=parent)
    with os.fdopen(raw, "wb") as dst:
        while size:
            data = source.read(min(size, 128 * 1024))
            if not data:
                raise EOFError()
            dst.write(data)
            size -= len(data)
        dst.flush()
        os.fsync(raw)
    os.fsync(parent)


def stage(fd, request, source):
    kind = request["Expected"]["kind"]
    if kind == "directory":
        os.mkdir(".incoming", 0o700, dir_fd=fd)
    elif kind != "file":
        raise ValueError()
    prior = None
    while True:
        mode = exact(source, 1)
        if mode == b"E":
            if (kind == "file" and prior is None) or source.read(1):
                raise ValueError()
            break
        if mode not in (b"F", b"X", b"D"):
            raise ValueError()
        length, size = struct.unpack(">QQ", exact(source, 16))
        path = exact(source, length).decode("utf-8")
        if prior is not None and path <= prior:
            raise ValueError()
        prior = path
        if kind == "file":
            if path or mode == b"D":
                raise ValueError()
            put_stream(fd, ".incoming", source, size, mode == b"X")
            continue
        parts = components(path)
        parent = walk_dirs(fd, [".incoming"] + parts[:-1])
        try:
            if mode == b"D":
                if size:
                    raise ValueError()
                os.mkdir(parts[-1], 0o700, dir_fd=parent)
                os.fsync(parent)
            else:
                put_stream(parent, parts[-1], source, size, mode == b"X")
        finally:
            os.close(parent)
    os.fsync(fd)


def discard(directory, name):
    # Refuse symlink traversal even during cleanup. Remove only the
    # incomplete slot owned by this attempt, in postorder.
    stack = [([name], False)]
    while stack:
        parts, visited = stack.pop()
        parent = walk_dirs(directory, parts[:-1])
        try:
            leaf = parts[-1]
            try:
                meta = os.stat(leaf, dir_fd=parent, follow_symlinks=False)
            except FileNotFoundError:
                continue
            if not stat.S_ISDIR(meta.st_mode):
                os.unlink(leaf, dir_fd=parent)
            elif visited:
                os.rmdir(leaf, dir_fd=parent)
            else:
                stack.append((parts, True))
                sub = walk_dirs(parent, [leaf])
                try:
                    with os.scandir(sub) as listing:
                        for child in listing:
                            stack.append((parts + [child.name], False))
                finally:
                    os.close(sub)
        finally:
            os.close(parent)
    os.fsync(directory)


def failure(error):
    if isinstance(error, OSError):
        return "target_full" if error.errno in (errno.ENOSPC, errno.EDQUOT) else "target_io"
    return "incomplete" if isinstance(error, EOFError) else "invalid_content"


def drain():
    while sys.stdin.buffer.read(128 * 1024):
        pass


def check(request):
    if not request["Probe"]:
        return True
    try:
        path = os.path.join(request["Root"], request["Service"], "current")
        return subprocess.run([request["Probe"], path], cwd="/", env={"PATH": "/usr/bin:/bin"},
                              stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                              stderr=subprocess.DEVNULL, timeout=20).returncode == 0
    except (OSError, subprocess.TimeoutExpired):
        return False


def result(state, actual):
    return {"State": state, "Actual": actual}


def perform(request):
    if os.geteuid() == 0 or not re.fullmatch(r"[a-z][a-z0-9_]{0,39}", request["Service"]):
        raise ValueError()
    action, slot = request["Action"], request["ID"]
    if not re.fullmatch(r"[A-Z2-7]{26}", slot) or action not in ("inspect", "stage", "activate", "reconcile"):
        raise ValueError()
    root = walk_dirs(os.open("/", os.O_RDONLY | os.O_DIRECTORY), components(request["Root"][1:]))
    try:
        service = subdir(root, request["Service"], action in ("stage", "reconcile"))
    except FileNotFoundError:
        if action == "inspect":
            return result("observed", empty())
        raise
    # The directory inode is the host-local fence across SSH aliases.
    # The controller also has a durable, cross-workspace target lock.
    fcntl.flock(service, fcntl.LOCK_EX | fcntl.LOCK_NB)
    active = baseline(service)
    if action == "inspect":
        return result("observed", active)
    if active != request["Before"] and action != "reconcile":
        return result("drift", active)
    if request["Expected"]["platform"] != platform_id():
        return result("drift", active)
    versions = subdir(service, "versions", action in ("stage", "reconcile"))
    if action == "stage":
        # O_EXCL semantics for the whole attempt. An interrupted copy is
        # never treated as complete or replaced by a second transmission.
        os.mkdir(slot, 0o700, dir_fd=versions)
        os.fsync(versions)
    directory = subdir(versions, slot, action == "reconcile")
    markers = os.listdir(directory)
    if action == "reconcile":
        if active == request["Expected"]:
            return result("healthy" if "healthy" in markers else "unchecked", active)
        if active != request["Before"]:
            return result("drift", active)
        # Persist a tombstone under the same lock before releasing a target.
        # Even a late stage/activate request now cannot change current.
        discard(directory, ".incoming")
        if "aborted" not in markers:
            put(directory, "aborted", b"")
        return result("aborted", active)
    if "aborted" in markers:
        return result("aborted", active)
    if action == "stage":
        try:
            stage(directory, request, sys.stdin.buffer)
            if inspect_slot(directory, slot, ".incoming") != request["Expected"]:
                raise ValueError()
            os.rename(".incoming", "payload", src_dir_fd=directory, dst_dir_fd=directory)
            os.fsync(directory)
        except (ValueError, EOFError, OSError) as error:
            discard(directory, ".incoming")
            # Retain the slot as a fence. Activation also requires a valid
            # payload, so even a failure to write the marker is fail-closed.
            discard(directory, "payload")
            put(directory, "aborted", b"")
            return dict(State="aborted", Actual=active, Reason=failure(error))
        return result("staged", active)
    if inspect_slot(directory, slot) != request["Expected"]:
        return result("mismatch", active)
    if baseline(service) != active:
        return result("drift", baseline(service))
    pending = ".switch-" + slot
    os.symlink("versions/" + slot + "/payload", pending, dir_fd=service)
    os.replace(pending, "current", src_dir_fd=service, dst_dir_fd=service)
    os.fsync(service)
    observed = baseline(service)
    if observed != request["Expected"]:
        return result("mismatch", observed)
    healthy = check(request)
    if baseline(service) != observed:
        return result("mismatch", baseline(service))
    marker = "healthy" if healthy else "unhealthy"
    put(directory, marker, b"")
    return result(marker, observed)


os.umask(0o077)
request = json.loads(sys.stdin.buffer.readline())
if request["Action"] == "stage":
    try:
        response = perform(request)
    except OSError as error:
        # The staging operation cannot change the active link. If the
        # baseline itself is unknown, keep the host fenced for reconciliation.
        response = dict(State="unknown", Reason=failure(error))
    drain()
else:
    if sys.stdin.buffer.read(1):
        raise ValueError()
    response = perform(request)
json.dump(response, sys.stdout)
