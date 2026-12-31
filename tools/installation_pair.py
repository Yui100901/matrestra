"""Bind the two #47 reports to the same native executables and expected commits."""
import argparse
import json
from pathlib import Path

import installation_matrix as matrix
import installation_upgrade as upgrade
from installation_matrix import require


def check(installs, upgrades, previous, current):
    matrix.verify(installs)
    upgrade.verify(upgrades)
    system = upgrades["system"]
    require(upgrades["previous"]["complete"]["commit"] == previous, "wrong baseline")
    require(upgrades["current"]["complete"]["commit"] == current, "wrong candidate")
    for row in installs:
        package = row["package"]
        program = upgrades["current"][package]
        env = row["environment"].split()
        require([env[0], env[2], env[3]] == [system, upgrades["release"], program["go"]],
                "installation and upgrade ran on different platforms")
        require(row["commit"] == current and row["build"][package] == program["sha256"],
                "installation and upgrade used different executables")
    return dict(system=system, commit=current, installations=len(installs), upgrades=len(upgrades["cases"]),
                transitions=sum(row["trace"]["transitions"] for row in installs),
                creations=sum(len(row["trace"]["writes"]) for row in installs),
                routes=len(matrix.routes()))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("results", type=Path)
    parser.add_argument("--previous", required=True)
    parser.add_argument("--current", required=True)
    args = parser.parse_args()
    for system in ("windows", "linux"):
        directory = args.results / system
        installs = json.loads((directory / "install.json").read_text(encoding="utf-8"))
        upgrades = json.loads((directory / "upgrade.json").read_text(encoding="utf-8"))
        summary = check(installs, upgrades, args.previous, args.current)
        require(summary["system"] == system, "reports swapped")
        print(json.dumps(summary, sort_keys=True))


if __name__ == "__main__":
    main()
