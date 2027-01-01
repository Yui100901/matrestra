"""Run the bounded loopback-only sample with a locally cached Go toolchain."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from capacity import Invalid, STEPS, check, verify

ROOT = Path(__file__).resolve().parents[1]


def run(directory, limit, mixed, mixed_only=False, linux_cgroup=False):
    # Never reuse a prior run or replace failed evidence. The executable,
    # databases, synthetic keys and certificates only live under tmp.
    directory.mkdir(mode=0o700)
    with tempfile.TemporaryDirectory(prefix="matrestra-capacity-") as tmp:
        binary = Path(tmp) / ("sample.exe" if os.name == "nt" else "sample")
        env = dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="3", GOTOOLCHAIN="local",
                   GOPROXY="off", GONOPROXY="none", TMPDIR=tmp, TEMP=tmp, TMP=tmp)
        env.pop("MATRESTRA_CAPACITY_DIR", None)
        env.pop("MATRESTRA_CAPACITY_MIX_DIR", None)
        env.pop("MATRESTRA_CAPACITY_MAX", None)
        subprocess.run(["go", "test", "-c", "-tags", "complete", "-o", str(binary), "./internal/host"],
                       cwd=ROOT, env=env, check=True)
        modes = []
        if not mixed_only:
            modes.append(("short", "TestCapacitySample", "MATRESTRA_CAPACITY_DIR"))
        if mixed or mixed_only:
            modes.append(("mixed", "TestCapacityMixedSample", "MATRESTRA_CAPACITY_MIX_DIR"))
        for profile, test, variable in modes:
            target = directory / profile
            expected = 20 if profile == "mixed" else limit
            child = {**env, variable: str(target), "MATRESTRA_CAPACITY_MAX": str(expected)}
            command = [str(binary), "-test.run=^" + test + "$", "-test.v", "-test.timeout=18m"]
            if linux_cgroup:
                from sample_capacity_linux import monitor, summarize
                counters = directory / (profile + "-linux.jsonl")
                monitor(counters, command, env=child, cwd=ROOT / "internal" / "host")
            else:
                subprocess.run(command, env=child, cwd=ROOT / "internal" / "host", check=True)
            report = verify(target, profile)
            check(report["reports"][-1]["clients"] == expected, "missing requested tier")
            with (directory / (profile + ".json")).open("x", encoding="utf-8") as out:
                json.dump(report, out, indent=2)
                out.write("\n")
            if linux_cgroup:
                system = summarize(counters, report)
                with (directory / (profile + "-linux.json")).open("x", encoding="utf-8") as out:
                    json.dump(system, out, indent=2)
                    out.write("\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, help="new directory for local evidence")
    parser.add_argument("--max-clients", type=int, choices=STEPS, help="license-only upper tier (default 40)")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--mixed", action="store_true", help="also run the independent 20-client mixture")
    mode.add_argument("--mixed-only", action="store_true", help="run only the independent 20-client mixture")
    parser.add_argument("--linux-cgroup", action="store_true", help="record per-second local cgroup v2 counters")
    args = parser.parse_args()
    if args.mixed_only and args.max_clients is not None:
        parser.error("--mixed-only always runs 20 clients")
    try:
        run(args.directory.resolve(), args.max_clients or 40, args.mixed, args.mixed_only, args.linux_cgroup)
    except FileExistsError:
        print("Use a new evidence directory.", file=sys.stderr)
        return 1
    except (OSError, subprocess.CalledProcessError, Invalid):
        print("Sample stopped. Retain partial records for diagnosis.", file=sys.stderr)
        return 1
    print("Short sample verified. Full capacity and soak targets remain untested.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
