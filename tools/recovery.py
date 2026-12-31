"""Run the isolated recovery suite. Publish only known test IDs and timing fields."""
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
PREFIX = "github.com/Yui100901/matrestra/internal/"
CHECKS = {
    "host": """
        HTTPSActionsRecoveryAndLateResult DeployLossUsesJournalInsteadOfReplayingWrites
        GraphLostLeaseNoSecondSend SeatsSimultaneousAndRestart MQTTBrokerRestartAndPause
        HTTPSNodeRestartAndTrust HTTPSNodeSnapshotRecovery HTTPSNodeDiagnosticDrain
        RecoverySnapshotChannels RecoverySnapshotProbe RecoverySnapshotDeliveryFiles
        RecoverySnapshotInFlightEffects RecoverySnapshotImageFiles RecoverySnapshotLicenseRevokedAfterBackup
        RecoverySnapshotNodeGroups RecoverySnapshotRetainedNodeGroups RecoverySnapshotOps
        RecoverySnapshotQueuedEffects RecoverySnapshotDisablesRestoredAutomation
        RecoverySnapshotSceneReceipt RecoverySnapshotSceneWaitingWithoutDevices RecoverySnapshotSceneBeforeRelease
        RecoverySnapshotDeliverySchedules RecoverySnapshotServerExit RecoverySnapshotOutstandingRequest
        RecoverySnapshotConsumedApproval RecoverySnapshotSSH RestorePendingAuthority""",
    "platform/remote": "RecoverySnapshotSSHDisconnectAfterInput",
    "platform/work": "CrashBeforeDelivery RestoredWorkRequiresReconciliation",
    "platform/store": "BackupVerifyRestore RecoverySnapshotWALAndPageLimit",
    "modules/ssh/transport": "CancelDuringHandshake",
    "modules/containers/app": "OnlineImageReferences",
    "modules/delivery/blob": "OnlineDeliveryReferences",
    "modules/ai/agent": "InstalledAdapter RejectedWorker AgentIsolationAndExit",
}
REQUIRED = {(PREFIX + package, "Test" + test)
            for package, names in CHECKS.items() for test in names.split()}
DURATION = r"[0-9]+(?:\.[0-9]+)?(?:ns|µs|ms|s)"
TIMINGS = {
    "TestRecoverySnapshotInFlightEffects": {
        "backup_verify": rf"backup and verify ({DURATION}), modules ([0-9]+)",
        "restore_open": rf"restore and open isolated ({DURATION})",
    },
    "TestRecoverySnapshotWALAndPageLimit": {"wal_reopen": rf"reopened ([0-9]+)-byte WAL in ({DURATION})"},
    "TestRecoverySnapshotServerExit": {"restart": rf"matrestra-test-restart ({DURATION})"},
}


def report(lines, required=REQUIRED, timings=TIMINGS):
    passed, samples = set(), {}
    for line in lines:
        event = json.loads(line)
        if event["Action"] in ("fail", "skip", "build-fail"):
            raise ValueError("failed or skipped check")
        key = event.get("Package"), event.get("Test")
        if key not in required:
            continue
        if event["Action"] == "pass":
            if key in passed:
                raise ValueError("duplicate check")
            passed.add(key)
        if event["Action"] == "output":
            message = event["Output"].strip().partition(": ")[2]
            for name, pattern in timings.get(key[1], {}).items():
                match = re.fullmatch(pattern, message)
                if match:
                    if name in samples:
                        raise ValueError("duplicate measurement")
                    samples[name] = match.groups()
    if passed != required or set(samples) != {name for fields in timings.values() for name in fields}:
        raise ValueError("incomplete recovery evidence")
    return {"passed": sorted(test for _, test in passed), "measurements": samples}


def main():
    worker = ROOT / "agent/dist/worker.js"
    if not worker.is_file():
        print("Build the optional agent first.", file=sys.stderr)
        return 1
    env = dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="3", MATRESTRA_TEST_AGENT=str(worker))
    # Include new snapshot tests as well. Pin the existing cases so renames,
    # build exclusions and an uninstalled optional worker cannot silently pass.
    pattern = "^TestRecoverySnapshot|^(" + "|".join(sorted(test for _, test in REQUIRED)) + ")$"
    command = ["go", "test", "-tags", "complete", "-count=1", "-timeout", "20m", "-json",
               "-run", pattern, *("./internal/" + name for name in CHECKS)]
    result = subprocess.run(command, env=env, cwd=ROOT, stdout=subprocess.PIPE)
    try:
        data = report(result.stdout.splitlines())
        if result.returncode:
            raise ValueError("test process failed")
    except (KeyError, TypeError, ValueError):
        print("Recovery check failed or incomplete. Rerun the documented cases locally.", file=sys.stderr)
        return 1
    print(json.dumps({"system": platform.system(), **data}, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
