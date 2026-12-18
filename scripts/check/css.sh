#!/usr/bin/env bash
# The check's CSS step: the documents module's CSS held to the lab client's pinned Prettier and its
# settings, writing nothing. It fails when it finds no CSS, or naming mise run install when the
# client's tools are missing.
# See lab/client/README.md
set -euo pipefail
cd "$(dirname "$0")/../../lab/client"
echo "check: documents' CSS"
mise exec -- scripts/preflight.sh
mise exec -- pnpm exec prettier --config .prettierrc.json --check '../../documents/**/*.css'
