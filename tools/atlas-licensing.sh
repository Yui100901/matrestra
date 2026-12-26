#!/usr/bin/env bash
# Isolated product trial for #305. No customer files, keys or running services.
set -euo pipefail
if [[ $# -ne 1 ]]; then
  echo 'usage: bash tools/atlas-licensing.sh /path/to/noetic-atlas' >&2
  exit 2
fi
revision=de6f3ab0a88ede59479bfe5388da047693fa7cc3
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
git --no-replace-objects -C "$1" archive "$revision" -- server shared config tsconfig.server.json package.json package-lock.json LICENSE |
  tar -xf - -C "$root"
(
  cd "$root"
  npm ci --ignore-scripts --no-audit --no-fund --prefer-offline
  ./node_modules/.bin/tsc -p tsconfig.server.json
)
cd "$(dirname "$0")/../web"
unset SEED_PATH DATABASE_PATH MATRESTRA_BIN
echo "Simulated Noetic Atlas HTTP integration at $revision"
MATRESTRA_TEST_ATLAS="$root" node tests/atlas-licensing.mjs
