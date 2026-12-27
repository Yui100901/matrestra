# Shared by sender and receiver. Never resolve an untrusted path with the
# process working directory or follow symlinks in any path component.
import hashlib
import heapq
import struct
import unicodedata
import os
import stat


def platform_id():
    arch = os.uname().machine
    arch = {"x86_64": "amd64", "aarch64": "arm64", "armv7l": "arm", "i686": "386"}.get(arch, arch)
    return "linux/" + arch


def components(name):
    parts = name.split("/")
    if any(p in ("", ".", "..") or p.lower() in (".git", ".lfsconfig") or
           "\\" in p or ":" in p or p.strip() != p or p.endswith(".") or
           any(unicodedata.category(c) in ("Cc", "Cs") for c in p) for p in parts):
        raise ValueError()
    return parts


def walk_dirs(parent, parts):
    fd = os.dup(parent)
    try:
        for part in parts:
            child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = child
        return fd
    except BaseException:
        os.close(fd)
        raise


# Iterate in the same UTF-8 path order as the host. Use descriptor-relative
# opens, not recursion or one open directory handle per ancestor. A heap is
# needed because 'a-1' sorts before 'a/file' but after 'a'.
def scan_content(parent, name, kind, output=None):
    parts = components(name)
    if kind not in ("file", "directory"):
        raise ValueError()
    start = walk_dirs(parent, parts[:-1])
    root = parts[-1]
    tree = hashlib.sha256(b"tree-v1\x00")
    pending = [""]
    digest = None
    executable = False
    try:
        while pending:
            path = heapq.heappop(pending)
            relative = [root] + (components(path) if path else [])
            directory = walk_dirs(start, relative[:-1])
            leaf = relative[-1]
            try:
                before = os.stat(leaf, dir_fd=directory, follow_symlinks=False)
                is_dir = stat.S_ISDIR(before.st_mode)
                if not is_dir and (not stat.S_ISREG(before.st_mode) or before.st_nlink != 1):
                    raise ValueError()
                if not path and ((kind == "directory") != is_dir):
                    raise ValueError()
                flags = os.O_NOFOLLOW | os.O_RDONLY | os.O_NONBLOCK
                fd = os.open(leaf, flags | (os.O_DIRECTORY if is_dir else 0), dir_fd=directory)
            finally:
                os.close(directory)
            try:
                meta = os.fstat(fd)
                if not os.path.samestat(meta, before) or meta.st_ctime_ns != before.st_ctime_ns:
                    raise ValueError()
                if is_dir and not path:
                    with os.scandir(fd) as listing:
                        for child in listing:
                            heapq.heappush(pending, child.name)
                else:
                    mode = b"D" if is_dir else (b"X" if meta.st_mode & 0o111 else b"F")
                    if not path:
                        executable = mode == b"X"
                    raw = path.encode("utf-8")
                    size = 0 if is_dir else meta.st_size
                    if output is not None:
                        output.write(mode + struct.pack(">QQ", len(raw), size))
                        output.write(raw)
                    tree.update(mode + b"\x00" + raw + b"\x00")
                    if is_dir:
                        with os.scandir(fd) as listing:
                            for child in listing:
                                heapq.heappush(pending, path + "/" + child.name)
                    else:
                        if meta.st_nlink != 1:
                            raise ValueError()
                        checksum = hashlib.sha256()
                        remaining = size
                        while remaining:
                            data = os.read(fd, min(128 * 1024, remaining))
                            if not data:
                                raise ValueError()
                            checksum.update(data)
                            if output is not None:
                                output.write(data)
                            remaining -= len(data)
                        if os.read(fd, 1):
                            raise ValueError()
                        digest = checksum.hexdigest()
                        tree.update(digest.encode("ascii") + b"\x00")
                if meta.st_ctime_ns != os.fstat(fd).st_ctime_ns:
                    raise ValueError()
            finally:
                os.close(fd)
    finally:
        os.close(start)
    if kind == "directory":
        digest = tree.hexdigest()
    if output is not None:
        output.write(b"E")
        output.write(bytes.fromhex(digest))
    return dict(digest=digest, executable=executable)
