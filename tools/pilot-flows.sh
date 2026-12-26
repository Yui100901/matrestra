#!/usr/bin/env bash
# Reuse only the recorded veyops fixtures. No online database or customer flows.
set -euo pipefail
if [[ $# -gt 1 ]]; then
  echo 'usage: bash tools/pilot-flows.sh [/path/to/veyops]' >&2
  exit 2
fi
if [[ $# -eq 1 ]]; then
  revision=82c347cb7f2eb77c7ed391a3223523b17ea15567
  root=$(mktemp -d)
  trap 'rm -rf -- "$root"' EXIT
  git --no-replace-objects -C "$1" archive "$revision" | tar -xf - -C "$root"
  (
    cd "$root"
    unset VEYOPS_TEST_POSTGRES_URL
    echo "Legacy templates and simulated control flows at $revision"
    export GOWORK=off
    cat >pilot-catalog.go <<'GO'
package main

import (
	"fmt"

	"github.com/Yui100901/veyops/internal/flowsteps"
)

func main() {
	steps := flowsteps.Catalog(nil)
	var historical int
	for _, step := range steps {
		if step.Historical {
			historical++
		}
	}
	fmt.Printf("legacy catalog: %d type versions, %d historical\n", len(steps), historical)
}
GO
    go run -mod=readonly pilot-catalog.go
    go test -mod=readonly -count=1 -v -p=1 \
      ./internal/graphdraft ./internal/graphadvance ./internal/taskworker ./internal/control \
      -run '^(TestTemplatesMatchTypeScript|TestFrozenBranches|TestGraphRetryPolicy|TestGraphTemperatureAlerts|TestGraphLogSignal|TestGraphRecipientRevalidation|TestGraphQueryLimits)$'
  )
fi
cd "$(dirname "$0")/.."
go test -tags complete ./internal/host -count=1 -v \
  -run '^TestHTTPSObservation(AlarmCycles|RevokedBeforeDelivery|TriggersLinkedRule)$|^TestLogSubscriptions$|^TestGraph(LostLeaseNoSecondSend|WaitRestartAndCancel)$|^TestRuleInvocationRevocationAndRepublish$|^TestNotificationSourcesDevice$'
cd web
unset MATRESTRA_BIN
for tag in engine complete; do
  test -f "dist-$tag/index.html" || { echo "Run npm run build:$tag in web first" >&2; exit 1; }
  MATRESTRA_TEST_FLOWS_TAG=$tag node tests/pilot-flows.mjs
done
