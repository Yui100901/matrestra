"""Run the isolated #47 host checks and expose only their verified test names."""
import json
import os
from pathlib import Path
import platform
import subprocess
import sys

from recovery import PREFIX, report

ROOT = Path(__file__).resolve().parents[1]
COMMON = """
    R1RoleVersions R2WholeTupleAcrossHTTPAndWorker R3DynamicMembershipAndTargetLimits
    R3ReviewedScopeChangeAndDirectWithdrawal R3SeparateDelegation R4ConsumptionAndAuditAreAtomic
    R4IndependentPeopleAndSingleConsumption R4RecheckAuthorizationBeforeEffect R5LastAdministrator
    R6LiveBindingsAndReceipts R6ObjectGrantsRecheckedAtExecution R7NoImplicitUpgrade R7PrerequisiteChangesFailClosed
    AssistantModuleGate AssistantProductionApprovalIsolation AuthorizationAuditRollback
    BatchFrozenRevisionWavesAndRevocation BatchPauseAndReceiptAfterModuleStop BuildRetryRestartAndStop
    DeliveryExternalResumeSkipsPausedCycle HTTPInstallParity HTTPSObservationRevokedBeforeDelivery
    LicenseBatchBoundaryAndRestartReceipt LogSubscriptions MQTTBrokerRestartAndPause NotificationSuspendRestart
    OpenTenRooms OpenThresholdSubscriptionDoesNotImplyRead OpsIntervalSkipsBacklogAndRechecksTrust
    PlanFence ProductScheduleRestartAndRevoke RestartDuringDrain SceneRestrictedCallerRevokedAtDelivery
    SeatsSimultaneousAndRestart SessionSourceAndRevocation SpaceLifecycleScheduleIsolationAndNoCatchup WorkerDrain
""".split()
LINUX = """
    BatchMixedSettlementAndSafeRetry BatchRecoveryBeforeAndAfterIssue BatchRetryRechecksLatestBeforeNextWave
    BindingTransferRecallAndLowerLimits DeployLossUsesJournalInsteadOfReplayingWrites DeployPolicyAndPlatform
    DeviceReceiptIsAtomicWithEffect DeviceReceiptSurvivesRestart NoStandaloneDeliveryOrProductionReviewAPI
    OpenRestrictedCommandReceiptsAndUnknown ServiceReleaseSeparatesActivationFromAttempt
    ServiceReleaseShowsActivatedUnhealthy ServiceVersionCheckRejectsStaleProductionRequest
    SingleDeployRetry SingleDeployRetryGuards
""".split()


def required(system):
    if system not in ("Linux", "Windows"):
        raise ValueError("unsupported installation check platform")
    names = COMMON + (LINUX if system == "Linux" else [])
    return {(PREFIX + "host", "Test" + name) for name in names}


def verify(system, lines):
    return {"system": system, "passed": report(lines, required(system), {})["passed"]}


def incomplete(system, lines):
    # Report only allowlisted names, even on a malformed event or a timeout.
    missing = required(system)
    for line in lines:
        try:
            event = json.loads(line)
            if event.get("Action") == "pass":
                missing.discard((event.get("Package"), event.get("Test")))
        except (ValueError, AttributeError, TypeError):
            continue
    return sorted(test for _, test in missing)


def main():
    system = platform.system()
    tests = sorted(test for _, test in required(system))
    command = ["go", "test", "-tags", "complete", "-count=1", "-timeout", "20m", "-json",
               "-run", "^(" + "|".join(tests) + ")$", "./internal/host"]
    result = subprocess.run(command, env=dict(os.environ, CGO_ENABLED="0", GOMAXPROCS="3"),
                            cwd=ROOT, stdout=subprocess.PIPE)
    lines = result.stdout.splitlines()
    try:
        summary = verify(system, lines)
        if result.returncode:
            raise ValueError("test process failed")
    except (KeyError, TypeError, ValueError, AttributeError):
        print("Installation guard suite failed or incomplete. Rerun the cases in docs/issue-47.md.", file=sys.stderr)
        print(json.dumps({"missing": incomplete(system, lines)}), file=sys.stderr)
        return 1
    print(json.dumps(summary, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
