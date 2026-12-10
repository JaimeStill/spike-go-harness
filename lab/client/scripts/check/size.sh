#!/usr/bin/env bash
# The check's size step: the build's raw, gzip, and brotli totals, a report with no budget. It
# reads dist/, so the build runs first.
set -euo pipefail
cd "$(dirname "$0")/../.."
node scripts/size.ts
