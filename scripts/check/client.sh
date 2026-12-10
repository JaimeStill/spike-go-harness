#!/usr/bin/env bash
# The check's client step, which runs first, as the lab's Go package embeds the client's build: the
# lab's web client built into its dist/, then the client's own check (ESLint, Prettier, shellcheck,
# the type-checks, the unit tier, the build, its size, and the browser tier), each through the
# client's mise tasks. It writes nothing outside the client's dist/, and fails naming
# mise run install when the client's tools or node_modules are missing.
# See lab/client/README.md
set -euo pipefail
cd "$(dirname "$0")/../.."
mise -C lab/client run build
mise -C lab/client run check
