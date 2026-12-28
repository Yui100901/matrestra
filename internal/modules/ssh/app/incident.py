"""Read bounded local Linux resource facts. No shell commands from callers."""
import ipaddress
import json
import os
import re
import subprocess
import sys
import time

notes = set()


def processes():
    result = {}
    scale = os.sysconf("SC_PAGE_SIZE")
    with os.scandir("/proc") as entries:
        for entry in entries:
            if not entry.name.isdecimal():
                continue
            if len(result) >= 8192:
                notes.add("process_limit")
                break
            try:
                with open(entry.path + "/stat", "rb") as f:
                    raw = f.read(8192)
                name = raw[raw.find(b"(") + 1:raw.rfind(b")")].decode(errors="replace")
                fields = raw[raw.rfind(b")") + 2:].split()
                result[int(entry.name)] = (fields[19], int(fields[11]) + int(fields[12]),
                                            name, max(0, int(fields[21])) * scale)
            except FileNotFoundError:
                pass
            except (OSError, ValueError, IndexError):
                notes.add("process_partial")
    return result


def unit(pid):
    try:
        with open("/proc/" + str(pid) + "/cgroup", "rb") as f:
            cgroup = f.read(8192).decode(errors="replace")
        units = re.findall(r"/([\w.@-]{1,100}\.service)(?=/|\n|$)", cgroup, re.ASCII)
        return units[-1] if units else ""
    except OSError:
        return ""


def sockets(sample):
    rows = []
    for protocol in ("tcp", "tcp6", "udp", "udp6"):
        try:
            with open("/proc/net/" + protocol, "rb") as table:
                next(table, None)
                for index, raw in enumerate(table):
                    if index >= 16384 or len(rows) >= 128:
                        notes.add("port_limit")
                        break
                    fields = raw.split()
                    if fields[3] != (b"0A" if protocol.startswith("tcp") else b"07"):
                        continue
                    host, port = fields[1].split(b":")
                    addr = bytes.fromhex(host.decode())
                    if sys.byteorder == "little":
                        addr = b"".join(addr[n:n+4][::-1] for n in range(0, len(addr), 4))
                    rows.append((fields[9].decode(), dict(protocol=protocol,
                                address=str(ipaddress.ip_address(addr)), port=int(port, 16))))
        except (OSError, ValueError, IndexError):
            notes.add("port_partial")
    missing = {inode for inode, _ in rows}
    owners = {}
    count = 0
    for pid, proc in sample.items():
        if not missing or count >= 32768:
            break
        try:
            with os.scandir("/proc/" + str(pid) + "/fd") as descriptors:
                for fd in descriptors:
                    count += 1
                    if count > 32768:
                        break
                    name = os.readlink(fd.path)
                    if name.startswith("socket:[") and name[8:-1] in missing:
                        inode = name[8:-1]
                        missing.remove(inode)
                        owners[inode] = dict(pid=pid, process=proc[2], unit=unit(pid))
        except OSError:
            pass
    if missing:
        notes.add("owner_partial")
    return sorted([dict(row, **owners.get(inode, {})) for inode, row in rows],
                  key=lambda row: (row["port"], row["protocol"]))


def snapshot():
    ticks = os.sysconf("SC_CLK_TCK")
    start = time.monotonic()
    before = processes()
    time.sleep(0.7)
    after = processes()
    elapsed = time.monotonic() - start
    items = []
    for pid, (stamp, used, name, rss) in after.items():
        prev = before.get(pid)
        if not prev or prev[0] != stamp or used < prev[1]:
            continue
        items.append(dict(pid=pid, name=name, rss=rss, cpu=round((used-prev[1])*100/ticks/elapsed, 2)))

    def top(key):
        return [dict(proc, unit=unit(proc["pid"])) for proc in
                sorted(items, key=lambda v: v[key], reverse=True)[:20]]

    ports = sockets(after)
    return dict(cpu=top("cpu"), memory=top("rss"), ports=ports, intervalMs=round(elapsed*1000),
                notes=sorted(notes))


def measure(root):
    if not os.path.isabs(root) or root == "/" or os.path.realpath(root) != root:
        return {}
    try:
        fd = os.open(root, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY)
        try:
            os.fchdir(fd)
            if os.getcwd() != root:
                return {}
            mount = subprocess.check_output(["df", "--output=target", "."], timeout=2,
                                            stderr=subprocess.DEVNULL).decode().splitlines()[-1]
            du = subprocess.run(["du", "-sx", "-B1", "."], timeout=8, stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL)
            if du.returncode != 0:
                return {}
            return dict(mount=mount, bytes=int(du.stdout.split()[0]), complete=True)
        finally:
            os.close(fd)
    except (OSError, ValueError, IndexError, subprocess.SubprocessError):
        return {}


if __name__ == "__main__":
    roots = json.loads(sys.stdin.buffer.readline(4096))
    print(json.dumps([measure(path) for path in roots] if roots else snapshot()))
