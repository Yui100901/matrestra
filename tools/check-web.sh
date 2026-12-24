#!/usr/bin/env bash
set -euo pipefail
node tools/device-vectors.mjs
cd web
npm ci --no-audit --no-fund
npm run build
npm run build:inventory
npm run build:resources
npm run build:license
npm run build:projects
npm run build:ssh
npm run build:services
npm run build:engine
npm run build:logs
npm run build:ops
npm run build:delivery
npm run build:complete
npm run build:lab
npm test
