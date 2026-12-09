#!/usr/bin/env bash
# The check's browser step: the browser tier on the build in the pinned chrome-headless-shell. It
# reads dist/, so the build runs first.
set -euo pipefail
cd "$(dirname "$0")/../.."
scripts/preflight.sh browser
BROWSER_EXECUTABLE=$(mise which chrome-headless-shell) node --test 'test/browser/*.test.ts'
