"""Inspect the real contents of the selected artifacts, including fresh databases."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import tempfile

from package_access import check_access
from retention import check_retention
from upgrade_ai import check_isolation, check_restore

ROOT = Path(__file__).resolve().parents[1]
EXE = ".exe" if os.name == "nt" else ""


def check(package, tag, expected, archive=None):
    env = dict(os.environ, CGO_ENABLED="0")
    flags = ["-tags", tag] if tag else []
    linked = subprocess.check_output(["go", "list", *flags, "-deps", "./cmd/matrestra"],
                                     env=env, text=True).splitlines()
    # A binary that omits the bundle must also omit its adapters and graph handlers.
    if any("/internal/modules/containers/acceptance" in dep for dep in linked):
        raise RuntimeError(f"{package}: linked the disposable Docker test fixture")
    contains_engine = any("/internal/modules/containers/" in dep or
                          dep.endswith("/internal/host/containersteps") for dep in linked)
    if contains_engine != ("containers" in expected):
        raise RuntimeError(f"{package}: unexpected container adapter selection")
    index = json.loads((ROOT / f"web/assemblies/{package}.json").read_text(encoding="utf-8"))
    if [item["id"] for item in index] != expected:
        raise RuntimeError(f"{package}: wrong web assembly")
    with tempfile.TemporaryDirectory(prefix="matrestra-pack-") as d:
        root = Path(d)
        bin_path = root / f"matrestra{EXE}"
        subprocess.run(["go", "build", "-trimpath", *flags, "-o", bin_path, "./cmd/matrestra"],
                       env=env, check=True)
        image = bin_path.read_bytes()
        if any(dep.endswith("/tools/executors/pack") for dep in linked):
            raise RuntimeError(f"{package}: linked a build tool into the controller")
        for module, folder in (("delivery", "internal/modules/delivery/runner/payload"),
                               ("ops", "internal/platform/remote/operations/payload")):
            payloads = sorted((ROOT / folder).glob("*.gz"))
            if module in expected and not payloads:
                raise RuntimeError(f"{package}: run go generate ./internal/host before packaging")
            for payload in payloads:
                if (payload.read_bytes() in image) != (module in expected):
                    raise RuntimeError(f"{package}: wrong {module} executor selection for {payload.name}")
        entries = json.loads(subprocess.check_output([bin_path, "modules"], cwd=root))
        if [entry["id"] for entry in entries] != expected:
            raise RuntimeError(f"{package}: manifest mismatch")
        subprocess.run([bin_path, "keygen", "key"], cwd=root, check=True)
        subprocess.run([bin_path, "migrate", "--data", "db", "--key-file", "key"],
                       cwd=root, check=True)
        db = sqlite3.connect(f"file:{root}/db/matrestra.sqlite?mode=ro", uri=True)
        try:
            tables = {row[0] for row in db.execute("SELECT name FROM sqlite_schema WHERE type='table'")}
            migrations = set(db.execute("SELECT module,version FROM platform_migrations"))
        finally:
            db.close()
        planned = {(item["id"], int(name.split("_")[0])) for item in index
                   for name in item["migrations"]}
        if migrations != planned:
            raise RuntimeError(f"{package}: migration inventory mismatch")
        for folder in sorted((ROOT / "internal/modules").iterdir()):
            module = folder.name
            if not folder.is_dir() or module == "iam":
                continue
            owned = json.loads((folder / "manifest.json").read_text(encoding="utf-8"))["tables"]
            page = (ROOT / f"internal/modules/{module}/page.json").read_bytes()
            present = module in expected
            checks = {
                "implementation": any(dep.endswith("/internal/modules/" + module) for dep in linked),
                "page": page in image,
                **{"table/" + table: table in tables for table in owned},
            }
            # Stateless transports have no schema or migration history.
            versioned = any((folder / "migrations").glob("*.sql"))
            if (("goose_" + module) in tables) != (present and versioned):
                raise RuntimeError(f"{package}/{module}: unexpected version table")
            if module == "notifications":
                checks["SMTP routes"] = b"/api/v1/notifications/smtp" in image
            if module == "notes":
                checks["object operations"] = "sample_actions" in tables
                checks["approval records"] = "sample_reviews" in tables
            if any(value != present for value in checks.values()):
                raise RuntimeError(f"{package}/{module}: {checks}")
        if archive is not None:
            shutil.copy2(bin_path, archive / f"{package}{EXE}")
        result = check_access(bin_path, root, package)
        if package == "ai":
            check_restore(bin_path)
        if package == "complete":
            check_isolation(bin_path)
        print(package, len(image), "bytes", expected, len(tables), "tables",
              "sha256", hashlib.sha256(image).hexdigest())
        return result


def check_p5():
    check("rooms", "rooms", ["platform", "iam", "catalog", "nodes", "identity", "actions", "batches", "projects", "scenes", "clients", "engine", "telemetry", "events", "https", "mqtt", "notices", "wss"])
    check("flows", "flows", ["platform", "iam", "catalog", "projects", "scenes", "clients", "engine"])
    check("iot", "iot", ["platform", "iam", "catalog", "nodes", "identity", "actions", "batches", "projects", "scenes", "clients", "telemetry", "events", "https", "mqtt", "notices", "wss"])
    check("mqtt", "mqtt", ["platform", "iam", "catalog", "nodes", "identity", "actions", "telemetry", "events", "mqtt", "notices"])
    check("wss", "wss", ["platform", "iam", "catalog", "nodes", "identity", "actions", "telemetry", "events", "notices", "wss"])
    check("sensors", "sensors", ["platform", "iam", "catalog", "nodes", "identity", "actions", "telemetry", "events", "https", "notices"])
    check("complete", "complete", ["platform", "iam", "catalog", "nodes", "identity", "actions", "vault", "ai", "batches", "projects", "scenes", "clients", "engine", "ssh", "delivery", "containers", "telemetry", "events", "https", "products", "licenses", "services", "logs", "mqtt", "notices", "notifications", "ops", "wss"])


def check_all():
    check("core", "", ["platform", "iam"])
    with tempfile.TemporaryDirectory(prefix="matrestra-swap-") as d:
        saved = Path(d)
        check("directory", "directory", ["platform", "iam", "catalog"], saved)
        check("inventory", "inventory", ["platform", "iam", "catalog", "nodes"], saved)
        check_retention(saved / f"inventory{EXE}", saved / f"directory{EXE}")
    check("license", "license", ["platform", "iam", "catalog", "nodes", "identity", "https", "products", "licenses"])
    check("engine", "engine", ["platform", "iam", "engine"])
    check("projects", "projects", ["platform", "iam", "catalog", "projects"])
    check("ssh", "ssh", ["platform", "iam", "catalog", "nodes", "vault", "ssh"])
    check("services", "services", ["platform", "iam", "catalog", "services"])
    check("logs", "logs", ["platform", "iam", "catalog", "services", "logs"])
    check("ops", "ops", ["platform", "iam", "catalog", "services", "logs", "nodes", "vault", "ssh", "ops"])
    check("delivery", "delivery", ["platform", "iam", "catalog", "projects", "engine", "nodes", "vault", "ssh", "delivery"])
    check("containers", "containers", ["platform", "iam", "catalog", "projects", "engine", "nodes", "vault", "ssh", "delivery", "containers"])
    check("notifications", "notifications", ["platform", "iam", "vault", "notifications"])
    check("ai", "ai", ["platform", "iam", "vault", "ai", "engine"])
    check_p5()
    check("resources", "resources", ["platform", "iam", "catalog", "nodes", "identity", "https", "vault"])
    slim = check("notes", "lab_notes", ["platform", "iam", "notes"])
    full = check("full", "lab_full", ["platform", "iam", "notes", "reports"])
    if not slim or slim != full:
        raise RuntimeError("Enabled subset differed from reduced package")
    print("Packaged module admission, scoped access, job execution and disable passed")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--p5", action="store_true", help="only check the seven device and scene packages")
    if parser.parse_args().p5:
        check_p5()
    else:
        check_all()
