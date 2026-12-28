#!/usr/bin/env bash
# Exercise only the standalone inputs. Keep the install separate from build dependencies.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir "$tmp/build" "$tmp/run"
cp -R agent/{package.json,package-lock.json,tsconfig.json,src,tests,README.md,LICENSE} "$tmp/build/"
(
  cd "$tmp/build"
  npm ci --ignore-scripts --no-audit --no-fund
  npm run build
  npm test
  npm pack --silent --pack-destination ../run
)
(
  cd "$tmp/run"
  tar -xzf matrestra-agent-*.tgz
  test ! -d package/node_modules
  test ! -d package/src
  node --permission --no-addons --disable-proto=throw package/dist/worker.js --stdio > actual <<'INPUT'
{"version":1,"requestId":"p","sessionId":"s","kind":"hello","budgetMs":3000}
{"version":1,"requestId":"p","sessionId":"s","kind":"cancel"}
INPUT
  node --input-type=module -e '
    import assert from "node:assert/strict"
    import {readFileSync} from "node:fs"
    const result = readFileSync("actual","utf8").trim().split("\n").map(s => JSON.parse(s))
    assert.deepEqual(result, ["ready","cancelled"].map(kind => ({kind, version:1, requestId:"p", sessionId:"s"})))
  '
)
MATRESTRA_TEST_AGENT="$tmp/run/package/dist/worker.js" \
  go test -timeout 90s -count=1 ./internal/modules/ai/agent
MATRESTRA_TEST_AGENT="$tmp/run/package/dist/worker.js" \
  go test -timeout 90s -count=1 -run '^TestAssistant(Turns|DraftProposals|ProposalCredentialChange)$' ./internal/host
if [[ ${1:-} == --console ]]; then
  (cd web && MATRESTRA_TEST_AGENT="$tmp/run/package/dist/worker.js" node tests/ai.mjs)
  MATRESTRA_TEST_AI_WEB=complete \
    go test -tags complete -timeout 3m -count=1 -run '^TestAssistantProjectConsole$' ./internal/host
fi
