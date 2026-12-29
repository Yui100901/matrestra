"""Optional Linux check. Fill only a new 8 MiB tmpfs in a private mount namespace."""
from contextlib import contextmanager
import errno
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from backup_limits import exercise, require


SIZE = 8 * 1024**2


def available(directory):
    stat = os.statvfs(directory)
    return stat.f_bavail * stat.f_frsize


@contextmanager
def reserve(volume, remaining):
    # The source, key, TMPDIR and other user files are on a different device.
    before = available(volume)
    require(0 < remaining < before <= SIZE, "unexpected free space")
    with tempfile.TemporaryFile(dir=volume) as padding:
        os.posix_fallocate(padding.fileno(), 0, before - remaining)
        require(available(volume) == remaining, "unexpected block allocation")
        with tempfile.TemporaryFile(dir=volume) as probe:
            os.posix_fallocate(probe.fileno(), 0, remaining)
            require(available(volume) == 0, "volume is not full")
            try:
                os.pwrite(probe.fileno(), b"x", remaining)
            except OSError as error:
                if error.errno != errno.ENOSPC:
                    raise
            else:
                raise RuntimeError("expected ENOSPC")
        require(available(volume) == remaining, "probe leaked blocks")
        yield
        require(available(volume) == remaining, "failed copy leaked blocks")
    require(available(volume) == before, "reserve leaked blocks")


def isolated(binary):
    ids = Path("/proc/self/uid_map").read_text().split()
    require(len(ids) == 3 and ids[0] == "0" and int(ids[1]) > 0 and ids[2] == "1",
            "expected an unprivileged user namespace")
    for managed in (False, True):
        with tempfile.TemporaryDirectory(prefix="matrestra-enospc-", dir="/tmp") as folder:
            work = Path(folder)
            volume = work / "volume"
            volume.mkdir()
            subprocess.run(["/usr/bin/mount", "-t", "tmpfs", "-o",
                            f"size={SIZE},nosuid,nodev,noexec,mode=0700", "tmpfs", volume], check=True)
            try:
                require(volume.is_mount() and volume.stat().st_dev != work.stat().st_dev
                        and available(volume) == SIZE, "expected a private, empty 8 MiB tmpfs")
                exercise(binary, work, managed, destination=volume, reserve=reserve)
            finally:
                subprocess.run(["/usr/bin/umount", volume], check=True)
    print("Both ENOSPC probes, cleanup and retries passed for each sample")


if __name__ == "__main__":
    require(sys.platform == "linux" and len(sys.argv) in (2, 3), "expected one Linux CLI executable")
    exe = Path(sys.argv[1]).resolve(strict=True)
    if len(sys.argv) == 2:
        require(os.geteuid() != 0, "start as a non-root account")
        os.execv("/usr/bin/unshare", ["unshare", "--user", "--map-root-user", "--mount", "--fork",
                 "--propagation", "private", sys.executable, "-E", "-s", "-B",
                 str(Path(__file__).resolve()), str(exe), "--isolated"])
    require(sys.argv[2] == "--isolated", "unexpected argument")
    isolated(exe)
