#!/usr/bin/env bash
set -euo pipefail

# Keep the historical URL matrix independent of the main browser job.
# Both hosts are rebuilt from this checkout. No running site is needed.
cd web
npm ci --no-audit --no-fund
npm run build
npm run build:complete
npm run test:navigation
