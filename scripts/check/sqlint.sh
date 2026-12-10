#!/usr/bin/env bash
# The check's sqlint step: sqlint, the postgres module's tool, holds the module's statements and
# migrations to postgres/sqlint.toml, with GOWORK=off, writing nothing.
# See architecture/standards/go-elemental/principles/dsl-driven-services.md
set -euo pipefail
cd "$(dirname "$0")/../../postgres"
export GOWORK=off
echo "check: sqlint"
go mod download github.com/standards-lab/sqlate/postgres
go tool sqlint .
