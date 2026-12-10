#!/usr/bin/env bash
# The check's source type-check: tsc over tsconfig.json, the app, its Vite config, and its ESLint
# config.
set -euo pipefail
cd "$(dirname "$0")/../.."
scripts/preflight.sh
tsc -p .
