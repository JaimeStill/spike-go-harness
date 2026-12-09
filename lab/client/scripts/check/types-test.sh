#!/usr/bin/env bash
# The check's test type-check: tsc over tsconfig.test.json, the tests, the scripts, and the agent
# area, which node runs as TypeScript.
set -euo pipefail
cd "$(dirname "$0")/../.."
scripts/preflight.sh
tsc -p tsconfig.test.json
