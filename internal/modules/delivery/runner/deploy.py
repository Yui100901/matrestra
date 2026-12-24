"""Transfer and publish only verified payloads inside an operator-owned root."""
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


def inspect_slot(directory, slot):
    meta = os.stat("payload", dir_fd=directory, follow_symlinks=False)
    kind = "directory" if stat.S_ISDIR(meta.st_mode) else "file"
    actual = read_content(directory, "payload", kind, [16 << 20], include=False)
    return dict(platform=platform_id(), slot=slot, kind=kind, digest=actual["digest"],
                executable=kind == "file" and actual["files"][0]["executable"])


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


def stage(fd, request):
    files = request["Content"]["files"]
    if request["Expected"]["kind"] == "file":
        if len(files) != 1 or files[0]["path"] or files[0]["directory"]:
            raise ValueError()
        put(fd, "payload", base64.b64decode(files[0]["data"], validate=True), files[0]["executable"])
    else:
        os.mkdir("payload", 0o700, dir_fd=fd)
        for item in files:
            parts = components(item["path"])
            parent = walk_dirs(fd, ["payload"] + parts[:-1])
            try:
                if item["directory"]:
                    os.mkdir(parts[-1], 0o700, dir_fd=parent)
                else:
                    put(parent, parts[-1], base64.b64decode(item["data"], validate=True), item["executable"])
                os.fsync(parent)
            finally:
                os.close(parent)
    os.fsync(fd)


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
        if "aborted" not in markers:
            put(directory, "aborted", b"")
        return result("aborted", active)
    if "aborted" in markers:
        return result("aborted", active)
    if action == "stage":
        stage(directory, request)
    if inspect_slot(directory, slot) != request["Expected"]:
        return result("mismatch", active)
    if action == "stage":
        return result("staged", active)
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
json.dump(perform(json.load(sys.stdin)), sys.stdout)
