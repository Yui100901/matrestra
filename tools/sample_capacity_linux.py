"""Optional cgroup v2 counters for the bounded loopback sample, never a soak."""

import argparse
import hashlib
import json
import math
from pathlib import Path
import subprocess
import sys
import time

from capacity import Invalid, check, fields, line, verify

FORMAT = "matrestra-linux-sample-v1"
COUNTERS = ("cpu_us", "periods", "throttled_periods", "throttled_us", "oom_kills",
            "read_bytes", "written_bytes", "writes")
LIMITS = ("quota_us", "period_us", "memory_limit_bytes")


def local_group():
    check(sys.platform == "linux", "Linux only")
    for entry in Path("/proc/self/cgroup").read_text().splitlines():
        if entry.startswith("0::/"):
            path = Path("/sys/fs/cgroup") / entry[4:].lstrip("/")
            check(".." not in path.parts and (path / "cgroup.controllers").is_file(),
                  "cgroup v2 unavailable")
            return path
    raise Invalid("cgroup v2 unavailable")


def number(s):
    check(s.isascii() and s.isdecimal() and len(s) <= 19 and int(s) < 2**63, "invalid system counter")
    return int(s)


def sample(group):
    def stat(name):
        return dict(item.split() for item in (group / name).read_text().splitlines())

    def limit(value):
        return 0 if value == "max" else number(value)

    try:
        cpu = stat("cpu.stat")
        quota, period = (group / "cpu.max").read_text().split()
        memory = (group / "memory.max").read_text().strip()
        devices = {}
        for row in (group / "io.stat").read_text().splitlines():
            device, *values = row.split()
            check(device not in devices, "duplicate I/O device")
            devices[device] = dict(pair.split("=", 1) for pair in values)
        check(devices, "missing I/O counters")
        # Device identifiers are compared locally but never written to disk.
        def total(key):
            return sum(number(d[key]) for d in devices.values())

        return frozenset(devices), dict(
            quota_us=limit(quota), period_us=number(period), memory_limit_bytes=limit(memory),
            memory_bytes=number((group / "memory.current").read_text().strip()),
            oom_kills=number(stat("memory.events")["oom_kill"]),
            cpu_us=number(cpu["usage_usec"]), periods=number(cpu["nr_periods"]),
            throttled_periods=number(cpu["nr_throttled"]), throttled_us=number(cpu["throttled_usec"]),
            read_bytes=total("rbytes"), written_bytes=total("wbytes"), writes=total("wios"),
            at_ms=time.time_ns() // 1_000_000, monotonic_us=time.monotonic_ns() // 1000)
    except (KeyError, ValueError):
        raise Invalid("incomplete cgroup counters") from None


def monitor(output, command, **kwargs):
    group = local_group()
    initial, first = sample(group)
    with output.open("x", encoding="utf-8", newline="\n") as stream:
        def emit(record):
            print(json.dumps(record, separators=(",", ":")), file=stream, flush=True)

        emit(dict(format=FORMAT))
        emit(first)
        count = 1
        with subprocess.Popen(command, **kwargs) as child:
            try:
                while True:
                    try:
                        status = child.wait(timeout=1)
                    except subprocess.TimeoutExpired:
                        status = None
                    devices, point = sample(group)
                    check(devices == initial, "cgroup device set changed")
                    emit(point)
                    count += 1
                    if status is not None:
                        emit(dict(complete=status == 0, samples=count))
                        if status:
                            raise subprocess.CalledProcessError(status, command)
                        break
            finally:
                if child.poll() is None:
                    child.kill()


def load(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        def read():
            return line(stream, digest, limit=1024)

        check(read() == {"format": FORMAT}, "wrong system evidence format")
        points = []
        while len(points) <= 1200:
            row = read()
            if type(row) is dict and "complete" in row:
                fields(row, "samples", "complete")
                check(row["complete"] is True and row["samples"] == len(points) >= 2 and not stream.read(1),
                      "incomplete system evidence")
                return points, digest.hexdigest()
            fields(row, " ".join((*COUNTERS, *LIMITS, "memory_bytes", "at_ms", "monotonic_us")))
            check(row["period_us"] > 0 and row["memory_bytes"] > 0 and row["at_ms"] > 0,
                  "invalid cgroup sample")
            if points:
                previous = points[-1]
                elapsed = row["monotonic_us"] - previous["monotonic_us"]
                drift = (row["at_ms"] - points[0]["at_ms"]) * 1000 - (row["monotonic_us"] - points[0]["monotonic_us"])
                check(0 < elapsed <= 2_500_000 and row["at_ms"] >= previous["at_ms"] and abs(drift) <= 100_000,
                      "missing system samples or clock drift")
                check(all(row[k] >= previous[k] for k in COUNTERS) and all(row[k] == previous[k] for k in LIMITS),
                      "system counters reset or limits changed")
            points.append(row)
        raise Invalid("too many system samples")


def summarize(path, report):
    check(report["mode"] in ("short", "mixed") and report["evidence"] == "short-only",
          "system sampling is for local short runs")
    points, digest = load(path)
    base = points[0]
    windows = []
    for tier in report["reports"]:
        check(base["at_ms"] <= tier["start_ms"] <= tier["end_ms"] <= points[-1]["at_ms"],
              "system samples do not cover run")
        for wave in tier["by_wave"]:
            # Include the entire counter interval containing each endpoint.
            # A sub-second business sample must not be presented as a
            # sub-second measurement of system CPU or disk throughput.
            start = tier["start_ms"] + 60_000 * wave["wave"]
            end = start + max(1, math.ceil(wave["wave_ms"]))
            check(end <= points[-1]["at_ms"], "missing final system interval")
            i = max(i for i, v in enumerate(points) if v["at_ms"] <= start)
            j = next(j for j, v in enumerate(points) if v["at_ms"] >= end)
            left, right = points[i], points[j]
            delta = {k: right[k] - left[k] for k in COUNTERS}
            elapsed = right["monotonic_us"] - left["monotonic_us"]
            windows.append(dict(clients=tier["clients"], wave=wave["wave"], from_ms=left["at_ms"],
                                to_ms=right["at_ms"], elapsed_us=elapsed, p95_ms=wave["p95_ms"],
                                cpu_cores=round(delta["cpu_us"] / elapsed, 3),
                                max_memory_bytes=max(v["memory_bytes"] for v in points[i:j + 1]), **delta))
    return dict(mode=report["mode"], evidence="local-cgroup-only", deployment_approved=False,
                sha256=digest, samples=len(points), source_sha256=[t["sha256"] for t in report["reports"]],
                limits={key: base[key] for key in LIMITS}, windows=windows)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("mode", choices=("short", "mixed"))
    args = parser.parse_args()
    try:
        report = verify(args.directory / args.mode, args.mode)
        data = summarize(args.directory / (args.mode + "-linux.jsonl"), report)
    except (OSError, Invalid):
        sys.exit("Incomplete system or business evidence.")
    print(json.dumps(data, indent=2))


if __name__ == "__main__":
    main()
