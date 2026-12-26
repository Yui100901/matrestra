# Shared by sender and receiver. Never resolve an untrusted path with the
# process working directory or follow symlinks in any path component.
import base64
import hashlib
import os
import stat


PRODUCT_BYTES = 16 << 20
PRODUCT_ENTRIES = 2048


class CapacityOverflow(ValueError):
    def __init__(self, code, used):
        self.code = code
        self.used = used


def platform_id():
    arch = os.uname().machine
    arch = {"x86_64": "amd64", "aarch64": "arm64", "armv7l": "arm", "i686": "386"}.get(arch, arch)
    return "linux/" + arch


def components(name):
    parts = name.split("/")
    if (any(p in ("", ".", "..") or "\\" in p for p in parts) or
            len(parts) > 32 or len(name.encode()) > 512):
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


def read_content(parent, name, kind, budget, include=True):
    files = []
    entries = []

    def visit(directory, leaf, path, expected):
        if path:
            components(path)
        before = os.stat(leaf, dir_fd=directory, follow_symlinks=False)
        is_dir = stat.S_ISDIR(before.st_mode)
        if not is_dir and (not stat.S_ISREG(before.st_mode) or before.st_nlink != 1):
            raise ValueError()
        if expected and ((expected == "directory") != is_dir):
            raise ValueError()
        flags = os.O_NOFOLLOW | os.O_RDONLY | os.O_NONBLOCK
        fd = os.open(leaf, flags | (os.O_DIRECTORY if is_dir else 0), dir_fd=directory)
        try:
            meta = os.fstat(fd)
            if not os.path.samestat(meta, before):
                raise ValueError()
            if len(entries) >= PRODUCT_ENTRIES:
                raise CapacityOverflow("product_entries", len(entries) + 1)
            if is_dir:
                if path:
                    entries.append((path, "D", None, None))
                with os.scandir(fd) as stream:
                    for child in stream:
                        visit(fd, child.name, path + "/" + child.name if path else child.name, None)
            else:
                if meta.st_nlink != 1:
                    raise ValueError()
                if budget[0] < meta.st_size:
                    raise CapacityOverflow("product_bytes", PRODUCT_BYTES - budget[0] + meta.st_size)
                budget[0] -= meta.st_size
                with os.fdopen(fd, "rb", closefd=False) as f:
                    data = f.read(meta.st_size + 1)
                if len(data) != meta.st_size:
                    raise ValueError()
                digest = hashlib.sha256(data).hexdigest()
                encoded = base64.b64encode(data).decode("ascii") if include else None
                entries.append((path, "X" if meta.st_mode & 0o111 else "F", digest, encoded))
            if meta.st_ctime_ns != os.fstat(fd).st_ctime_ns:
                raise ValueError()
        finally:
            os.close(fd)

    parts = components(name)
    start = walk_dirs(parent, parts[:-1])
    try:
        visit(start, parts[-1], "", kind)
    finally:
        os.close(start)
    tree = hashlib.sha256(b"tree-v1\x00")
    for path, flag, digest, data in sorted(entries):
        tree.update(flag.encode() + b"\x00" + path.encode() + b"\x00")
        if digest:
            tree.update(digest.encode() + b"\x00")
        files.append(dict(path=path, directory=flag == "D", executable=flag == "X", data=data))
    value = tree.hexdigest() if kind == "directory" else entries[0][2]
    return dict(digest=value, files=files)
