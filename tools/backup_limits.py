"""Exercise offline backup publication under Linux file and volume limits."""
from contextlib import closing, contextmanager, nullcontext
import ctypes
import errno
import hashlib
import os
from pathlib import Path
import resource
import signal
import sqlite3
import struct
import subprocess
import sys
import tempfile


DATABASE = "matrestra.sqlite"
PAYLOAD = "files/fixture.bin"
MASKED = b"matrestra: backup operation failed: check source, free space and new destination"


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def capped_child(limit, command):
    # This process becomes the CLI. Its parent and the retry stay unrestricted.
    signal.signal(signal.SIGXFSZ, signal.SIG_IGN)
    resource.setrlimit(resource.RLIMIT_FSIZE, (limit, limit))
    with tempfile.TemporaryFile() as probe:
        require(os.pwrite(probe.fileno(), b"x", limit - 1) == 1, "write below limit failed")
        try:
            os.pwrite(probe.fileno(), b"x", limit)
        except OSError as error:
            if error.errno != errno.EFBIG:
                raise
        else:
            raise RuntimeError("file limit not enforced")
    os.write(1, b"EFBIG\n")
    os.execv(command[0], command)


@contextmanager
def staged_failure(root, destination):
    """Check even short-lived names. A failed copy must never publish its destination."""
    libc = ctypes.CDLL(None)
    fd = libc.inotify_init1(os.O_CLOEXEC | os.O_NONBLOCK)
    require(fd >= 0, "cannot observe staging directory")
    try:
        create, delete, moved_from, moved_to = 0x100, 0x200, 0x40, 0x80
        mask = create | delete | moved_from | moved_to
        require(libc.inotify_add_watch(fd, os.fsencode(root), mask) >= 0, "cannot observe publication")
        yield
        try:
            events = os.read(fd, 65536)
        except BlockingIOError:
            raise RuntimeError("backup did not reach staging") from None
        header = struct.Struct("iIII")
        offset, staged = 0, []
        while offset < len(events):
            _, flags, _, size = header.unpack_from(events, offset)
            offset += header.size
            name = events[offset:offset + size].split(b"\0", 1)[0]
            offset += size
            require(not flags & 0x4000, "inotify queue overflowed")
            require(name != os.fsencode(destination), "partial destination published")
            if name.startswith(b".matrestra-"):
                staged.append((name, flags & mask))
        require([flags for _, flags in staged] == [create, delete] and staged[0][0] == staged[1][0],
                "expected a single staging directory to be created and removed")
    finally:
        os.close(fd)


def digests(root):
    return {p.relative_to(root).as_posix(): hashlib.sha256(p.read_bytes()).digest()
            for p in root.rglob("*") if p.is_file()}


def identity(root, frozen):
    wal = root / (DATABASE + "-wal")
    require(not wal.exists() or not wal.stat().st_size, "unexpected pending WAL")
    uri = (root / DATABASE).as_uri() + "?mode=ro&immutable=1"
    with closing(sqlite3.connect(uri, uri=True)) as db:
        require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)], "integrity check failed")
        require(not db.execute("PRAGMA foreign_key_check").fetchall(), "foreign key violation")
        row = db.execute("SELECT instance_id, frozen FROM platform_instance WHERE id=1").fetchone()
        require(row and row[1] == frozen, "unexpected isolation state")
        return row[0]


def exercise(executable, root, large_file, *, destination=None, reserve=None):
    scratch = root / "scratch"
    scratch.mkdir()
    env = dict(PATH="", HOME=str(root), TMPDIR=str(scratch), GOMAXPROCS="2")
    output = destination or root
    source, snapshot, restored = root / "source", output / "snapshot", output / "restored"

    def cli(*args, limit=None, rejected=False):
        cmd = [str(executable), *args]
        if limit is not None:
            cmd = [sys.executable, "-I", "-B", str(Path(__file__).resolve()), "--capped", str(limit), *cmd]
        result = subprocess.run(cmd, cwd=root, env=env, capture_output=True, timeout=30)
        if rejected:
            require(result.returncode == 1 and result.stderr.strip() == MASKED, "unexpected backup error")
            require(result.stdout == (b"EFBIG\n" if limit is not None else b""), "unexpected failure output")
        else:
            require(result.returncode == 0, "unrestricted operation failed")
        require(not any(scratch.iterdir()) and not any(output.glob(".matrestra-*")), "temporary files remain")

    cli("keygen", "test.key")
    key = ["--key-file", "test.key"]
    cli("migrate", "--data", source.name, *key)
    instance = identity(source, 0)
    size = (source / DATABASE).stat().st_size
    require(65536 < size < 4 * 1024**2, "unexpected size for test database")
    limit = size // 8192 * 4096
    if large_file:
        limit = max(2 * size, 1024**2)
        (source / PAYLOAD).parent.mkdir(exist_ok=True)
        (source / PAYLOAD).write_bytes(b"x" * (limit + 65536))

    original = digests(source)
    create = ["backup", "create", str(snapshot), "--data", source.name, *key]
    verify = ["backup", "verify", str(snapshot), "--data", source.name, *key]
    restore = ["backup", "restore", str(snapshot), "--data", str(restored), *key]

    def fail_copy(command, target):
        # Run one restriction at a time. The existing source and the CLI's
        # temporary working directory stay outside a constrained volume.
        capacity = reserve(output, limit) if reserve else nullcontext()
        with capacity, staged_failure(output, target.name):
            cli(*command, limit=None if reserve else limit, rejected=True)

    fail_copy(create, snapshot)
    require(not snapshot.exists() and digests(source) == original, "failed creation changed input or output")
    cli(*create)
    saved = digests(snapshot)
    oversized = [name for name in saved if (snapshot / name).stat().st_size > limit]
    require(oversized == [PAYLOAD if large_file else DATABASE], "ambiguous sample size")
    cli(*verify)
    cli(*create, rejected=True)
    require(digests(snapshot) == saved, "occupied snapshot changed")

    fail_copy(restore, restored)
    require(not restored.exists() and digests(snapshot) == saved, "failed restore changed input or output")
    cli(*verify)
    cli(*restore)
    require(identity(restored, 1) == instance, "instance changed during recovery")
    copy = digests(restored)
    if large_file:
        require(original[PAYLOAD] == saved[PAYLOAD] == copy[PAYLOAD], "managed file changed")
    cli(*restore, rejected=True)
    require(digests(restored) == copy, "occupied restore destination changed")
    require(digests(source) == original and digests(snapshot) == saved, "input files changed")
    restriction = "free space" if reserve else "file limit"
    print(f"Backup and restore passed for {oversized[0]} at {limit} bytes ({restriction}), including retries")


if __name__ == "__main__":
    if sys.argv[1:2] == ["--capped"]:
        capped_child(int(sys.argv[2]), sys.argv[3:])
    require(len(sys.argv) == 2 and sys.platform == "linux", "expected one Linux CLI executable")
    binary = Path(sys.argv[1]).resolve(strict=True)
    before = resource.getrlimit(resource.RLIMIT_FSIZE)
    for managed in (False, True):
        with tempfile.TemporaryDirectory(prefix="matrestra-limit-") as temp:
            exercise(binary, Path(temp), managed)
    require(resource.getrlimit(resource.RLIMIT_FSIZE) == before, "parent file limit changed")
