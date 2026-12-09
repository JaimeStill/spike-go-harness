#!/usr/bin/env bash
# The check's unit step: the unit tier under node --test.
set -euo pipefail
cd "$(dirname "$0")/../.."
scripts/preflight.sh
node --test 'test/unit/*.test.ts'
