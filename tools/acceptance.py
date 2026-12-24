"""Offline scenario fixtures. This prepares inputs and never reports business passes."""
import csv
import json
import secrets
import subprocess
import tempfile
from contextlib import contextmanager
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CASES = ROOT / "testdata/acceptance/scenarios.tsv"


def scenarios():
    with CASES.open(encoding="utf-8", newline="") as data:
        return list(csv.DictReader(data, delimiter="\t"))


def fixtures():
    return {
        "spaces": ["east", "west"],
        "team": ["manager", "developer", "tester", "publisher", "approver"],
        "projects": {"A": {"test": "A1"}, "B": {"test": "B1"}},
        "applications": {"tablet": ["room-01"], "wall": ["room-02"]},
        "license": {"products": ["editor", "viewer"], "seats": 2,
                    "instances": ["alpha", "beta", "gamma"]},
        "rooms": {f"room-{i:02}": [f"{kind}-{i:02}" for kind in
                                  ("probe", "light", "side-a", "side-b", "fan")]
                  for i in range(1, 11)},
        "lighting": {"offline": ["side-b-01"], "meeting": {"front": 65, "side": 30},
                     "max_brightness": {"tablet": 70, "wall": 40}},
        "thermal": {"above_c": 30, "seconds": 60, "below_c": 28, "fresh_seconds": 120,
                    "first_c": [31, 30] + [27] * 8},
        "network": "loopback",
    }


def evidence(case):
    return dict(case=case["id"], issues=case["issues"], commit=None, build=None,
                environment=None, configuration=None, compiled=None, enabled=None,
                role=None, inputs=case["input"], steps=[], expected=case["expect"],
                actual=None, trace=None, cleanup=None, status="untested", reason=None)


def valid(record):
    if record.get("status") in ("untested", "not_applicable"):
        return bool(record.get("reason"))
    return record.get("status") in ("pass", "fail") and all(
        record.get(key) for key in ("case", "commit", "build", "environment", "configuration",
                                    "compiled", "enabled", "role", "inputs", "steps",
                                    "expected", "actual", "trace", "cleanup")
    )


@contextmanager
def isolated():
    with tempfile.TemporaryDirectory(prefix="matrestra-") as tmp:
        root = Path(tmp)
        repo = root / "source"
        git = ["git", "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid",
               "-c", "commit.gpgSign=false", "-c", "core.hooksPath=/dev/null"]
        subprocess.run([*git, "init", "-q", "-b", "main", str(repo)], check=True)
        for version in "AB":
            (repo / "version.txt").write_text(version + "\n")
            subprocess.run([*git, "add", "version.txt"], cwd=repo, check=True)
            subprocess.run([*git, "commit", "-qm", version], cwd=repo, check=True)
        spec = fixtures()
        (root / "fixtures.json").write_text(json.dumps(spec, indent=2) + "\n")
        # Separate never-opened paths let each program run its own initial migrations.
        yield root, {profile: root / (profile + ".sqlite") for profile in ("license", "device")}, {
            user: secrets.token_urlsafe(24) for user in spec["team"]
        }


if __name__ == "__main__":
    print(json.dumps({"fixtures": fixtures(), "cases": list(map(evidence, scenarios()))},
                     ensure_ascii=False, indent=2))
