"""Run from this directory on Linux with python3 -I -B mount_scan_test.py."""
import os
import runpy
import tempfile
from pathlib import Path

tool = runpy.run_path(str(Path(__file__).with_name("mount_scan.py")))
Scanner = tool["Scanner"]
Stop = tool["Stop"]


def allocated(path):
    return path.stat().st_blocks * 512


with tempfile.TemporaryDirectory() as base:
    root = Path(base)
    slot = root / "deployment"
    slot.mkdir()
    payload = slot / "payload"
    payload.mkdir()
    binary = payload / "binary"
    binary.write_bytes(b"x" * 65536)
    os.link(binary, slot / "hardlink")
    (slot / "symlink").symlink_to(base, target_is_directory=True)
    project = root / "workspace"
    project.mkdir()
    owned = project / "run-8"
    owned.mkdir()
    (owned / "source").write_bytes(b"y" * 65536)
    (project / "run-other-8").write_bytes(b"z" * 131072)

    fd = tool["pinned"](base)
    try:
        fs = os.fstatvfs(fd)
        with open("/proc/sys/kernel/random/boot_id", "r") as file:
            boot = file.read().strip()
        request = dict(mount=base, identity=tool["identity"](fd), boot=boot,
                       total=fs.f_blocks * fs.f_frsize)
    finally:
        os.close(fd)
    assert tool["observe"](request)["used"] > 0
    for field in ["boot", "identity", "total"]:
        try:
            tool["observe"]({**request, field: "changed"})
        except Stop as err:
            assert str(err) == "changed"
        else:
            raise AssertionError("accepted replaced mount")

    rows = [
        dict(paths=[str(slot)]), dict(paths=[str(payload)]),
        dict(paths=[str(project)], run="run"), dict(paths=[str(project)], run="absent"),
        dict(paths=[str(slot / "symlink" / "deployment")]),
        dict(paths=["/proc"]),
    ]
    result = Scanner(request).scan(rows)
    assert result[0] == dict(state="measured", bytes=allocated(slot))
    assert result[1] == dict(state="measured", bytes=allocated(payload) + allocated(binary))
    assert result[2] == dict(state="measured", bytes=allocated(owned) + allocated(owned / "source"))
    assert [r["state"] for r in result[3:]] == ["missing", "unreadable", "other"]

    limited = Scanner(request)
    limited.remaining = 1
    assert limited.scan(rows[:1]) == [dict(state="budget")]
    timed = Scanner(request)
    timed.deadline = 0
    assert timed.scan(rows[:1]) == [dict(state="budget")]

    class Changed(Scanner):
        def walk(self, fd, name, depth):
            size = super().walk(fd, name, depth)
            if depth == 0:
                owned.rename(project / "moved")
                owned.mkdir()
            return size

    assert Changed(request).scan(rows[2:3]) == [dict(state="changed")]
