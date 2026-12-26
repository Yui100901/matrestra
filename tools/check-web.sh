#!/usr/bin/env bash
set -euo pipefail
node tools/device-vectors.mjs
node --test integrations/noetic-atlas/licensing.test.mjs
cd web
npm ci --no-audit --no-fund
npm run build
npm run build:inventory
npm run build:resources
npm run build:sensors
npm run build:wss
npm run build:mqtt
npm run build:iot
npm run build:rooms
npm run build:flows
npm run build:license
npm run build:projects
npm run build:ssh
npm run build:services
npm run build:engine
npm run build:logs
npm run build:ops
npm run build:delivery
npm run build:containers
npm run build:notifications
npm run build:ai
npm run build:complete
npm run build:lab
(cd .. && bash tools/check-agent.sh --console)
npm test
node tests/graph-signals.mjs
node tests/installation-root.mjs
node tests/experience.mjs
for tag in notifications complete; do
  MATRESTRA_TEST_NOTIFICATION_WEB="$tag" go test -tags "$tag" -count=1 -run '^TestNotificationConsole$' ../internal/host
done
for tag in delivery complete; do
  MATRESTRA_TEST_RELEASE_WEB="$tag" go test -count=1 -run '^TestReleaseConsole$' ../internal/host
done
for tag in containers complete; do
  MATRESTRA_TEST_CONTAINER_WEB="$tag" go test -count=1 -run '^TestContainerConsole$' ../internal/host
done
