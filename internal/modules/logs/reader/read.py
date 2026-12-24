"""Read one bounded chunk. All path components must be real directories."""
import hashlib
import json
import os
import stat
import subprocess
import sys
import time

request = json.load(sys.stdin)
selector = request["Selector"]
cursor = request["Cursor"]
out = {"Next": cursor, "Lines": [], "Notice": "", "More": False}


def checkpoint(fd, offset):
    start = max(0, offset - 64)
    return hashlib.sha256(os.pread(fd, offset - start, start)).hexdigest()


def file_batch():
    parts = selector.split("/")
    if parts[:3] != ["", "var", "log"] or any(p in ("", ".", "..") for p in parts[1:]):
        raise ValueError()
    directory = os.open("/", os.O_DIRECTORY)
    for component in parts[1:-1]:
        parent = directory
        directory = os.open(component, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
        os.close(parent)
    fd = os.open(parts[-1], os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
    st = os.fstat(fd)
    if not stat.S_ISREG(st.st_mode) or st.st_nlink != 1:
        raise ValueError()
    identity = "%d:%d" % (st.st_dev, st.st_ino)
    start = cursor["Offset"]
    discard = cursor["Bookmark"].startswith("skip:")
    if cursor["Epoch"] and cursor["Epoch"] != identity:
        out["Notice"] = "rotation"
    elif start and (start > st.st_size or checkpoint(fd, start) != cursor["Bookmark"].split(":")[-1]):
        out["Notice"] = "truncated"
    if out["Notice"] or not cursor["Epoch"]:
        start = max(st.st_size - 65536, 0)
        discard = start > 0
        if discard and not out["Notice"]:
            out["Notice"] = "gap"
    buf = os.pread(fd, 65536, start)
    pos = 0
    while pos < len(buf) and len(out["Lines"]) < 128:
        end = buf.find(b"\n", pos)
        if end < 0:
            if len(buf) - pos > 2048 or discard:
                if not discard:
                    out["Lines"].append({"At": int(time.time()*1000), "Text": "[已脱敏]"})
                pos, discard = len(buf), True
            break
        if not discard:
            text = buf[pos:end].rstrip(b"\r")
            try:
                text = text.decode() if len(text) <= 2048 else "[已脱敏]"
            except UnicodeError:
                text = "[已脱敏]"
            out["Lines"].append({"At": int(time.time()*1000), "Text": text})
        discard = False
        pos = end + 1
    start += pos
    out["More"] = pos > 0 and start < st.st_size and (len(buf) == 65536 or len(out["Lines"]) == 128)
    bookmark = ("skip:" if discard else "") + checkpoint(fd, start)
    out["Next"] = {"Epoch": identity, "Offset": start, "Bookmark": bookmark}


def journal_batch():
    args = ["journalctl", "--no-pager", "--quiet", "--output=json", "--unit", selector]
    bookmark = cursor["Bookmark"]
    if bookmark:
        args.extend(["--cursor", bookmark])
    else:
        args.extend(["--lines", "64"])
    with subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as proc:
        try:
            for i in range(130):
                raw = proc.stdout.readline(65536)
                if not raw:
                    break
                item = json.loads(raw)
                point = item["__CURSOR"]
                if i == 0 and bookmark:
                    if point == bookmark:
                        continue
                    out["Notice"] = "gap"
                if len(out["Lines"]) == 128:
                    out["More"] = True
                    proc.terminate()
                    break
                epoch = item.get("_BOOT_ID", "")
                if cursor["Epoch"] and epoch != cursor["Epoch"]:
                    out["Notice"] = "rotation"
                cursor.update(Epoch=epoch, Bookmark=point)
                msg = item.get("MESSAGE")
                if not isinstance(msg, str) or len(msg) > 2048:
                    msg = "[已脱敏]"
                out["Lines"].append({"At": int(item["__REALTIME_TIMESTAMP"]) // 1000, "Text": msg})
            if not out["More"] and proc.wait() != 0:
                raise ValueError()
            if bookmark and i == 0 and not raw:
                out["Notice"] = "gap"
                cursor.update(Epoch="", Bookmark="")
        finally:
            if proc.poll() is None:
                proc.terminate()


if request["Kind"] == "file":
    file_batch()
elif request["Kind"] == "journal":
    journal_batch()
else:
    raise ValueError()
print(json.dumps(out, ensure_ascii=False))
