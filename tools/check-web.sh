#!/usr/bin/env bash
set -euo pipefail
cd web
npm ci --no-audit --no-fund
npm run build
npm run build:resources
npm run build:lab
npm test
