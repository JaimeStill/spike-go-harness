#!/usr/bin/env bash
# The check's format step: Prettier's check of the code, the JSON, and the CSS, the scope
# .prettierignore sets.
set -euo pipefail
cd "$(dirname "$0")/../.."
scripts/preflight.sh
pnpm exec prettier --check .
