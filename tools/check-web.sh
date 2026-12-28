#!/usr/bin/env bash
set -euo pipefail

suite=${1-all}
if (( $# > 1 )) || [[ $suite != all && $suite != web && $suite != web-integration && $suite != web-management ]]; then
  echo 'Usage: bash tools/check-web.sh [all|web|web-integration|web-management]' >&2
  exit 2
fi

if [[ $suite != web-integration ]]; then
  node tools/device-vectors.mjs
fi
go run ./tools/executors
# Build one host per assembly. Never carry it over to another checkout.
test_bins=$(mktemp -d)
export MATRESTRA_TEST_BIN_DIR="$test_bins"
trap 'rm -rf -- "$test_bins"' EXIT
cd web
npm ci --no-audit --no-fund

# Management flows have an isolated runner, database and executable cache.
check_graph_release() {
  local tag
  python3 -B ../internal/modules/delivery/protection/postgres_test.py
  go test -tags complete -count=1 -run '^Test(Delivery(HostCheck|ServiceRegistration|ProjectGraph|Settings|Variables|RepositoryLocks)|VariableBatch|ServerInventory|ProjectProtection|ServiceVersion|AssistantCatalog|DeviceConsoleListener|ContainerServer|RepositoryHistory)' ../internal/host
  for tag in delivery complete; do
    MATRESTRA_TEST_RELEASE_WEB="$tag" go test -tags "$tag" -count=1 -run '^TestReleaseConsole$' ../internal/host
  done
  MATRESTRA_TEST_OPS_WEB=complete go test -tags complete -count=1 -run '^TestOps(GroupSegmentsAndReceipts|GroupSegmentScheduleAndApproval|SegmentsConsole)$' ../internal/host
}
if [[ $suite == web-management ]]; then
  for tag in ssh sensors mqtt delivery complete projects ops; do
    npm run "build:$tag"
  done
  npm run test:management
  check_graph_release
  exit 0
fi

# The browser inventory requires every build. The integration worker starts
# clean and only builds the variants used by its adapter, browser and Go tests.
# layout.mjs also compares the lab bundles against the base dist/assets.
npm run build
if [[ $suite != web-integration ]]; then
  npm run build:inventory
  npm run build:resources
fi
npm run build:sensors
if [[ $suite != web-integration ]]; then
  npm run build:wss
  npm run build:mqtt
fi
npm run build:iot
npm run build:rooms
npm run build:flows
npm run build:license
if [[ $suite != web-integration ]]; then
  npm run build:projects
  npm run build:ssh
  npm run build:services
  npm run build:engine
  npm run build:logs
  npm run build:ops
fi
npm run build:delivery
npm run build:containers
npm run build:notifications
npm run build:ai
npm run build:complete
npm run build:lab

if [[ $suite != web ]]; then
  (cd .. && bash tools/check-agent.sh --console)
fi
case $suite in
  all)
    npm test
    npm run test:navigation
    ;;
  web) npm run test:console ;;
  web-integration) npm run test:integration ;;
esac
if [[ $suite != web-integration ]]; then
  node --test tests/read-recovery.test.mjs
  node tests/scene-roles.mjs
  node tests/installation-root.mjs
  node tests/module-sync.mjs
  node tests/experience.mjs
fi
if [[ $suite != web ]]; then
  for tag in notifications complete; do
    MATRESTRA_TEST_NOTIFICATION_WEB="$tag" go test -tags "$tag" -count=1 -run '^TestNotificationConsole$' ../internal/host
  done
  if [[ $suite == all ]]; then
    check_graph_release
  fi
  for tag in containers complete; do
    MATRESTRA_TEST_CONTAINER_WEB="$tag" go test -count=1 -run '^TestContainer(Console|ImageConsole)$' ../internal/host
  done
  MATRESTRA_TEST_CONTAINER_WEB=complete MATRESTRA_TEST_SERVICE_RUNTIME=complete go test -count=1 -tags complete -run '^Test(ContainerLog|ServiceRuntime)Console$' ../internal/host
fi
