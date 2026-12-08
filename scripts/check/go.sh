#!/usr/bin/env bash
# The check's Go step: in each module go.work lists, with GOWORK=off, the gates in order (build,
# vet, gofmt, fix, tidy, test, lint), stopping at the first that fails; no gate writes. Vet, fix, and
# lint take the integration tier too, which no gate runs.
# See architecture/standards/go-elemental/principles/release-and-ci.md
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
export GOWORK=off
modules=$(go work edit -json go.work | jq -r '.Use[].DiskPath')
for mod in $modules; do
  echo "check: $mod"
  cd "$root/$mod"
  go build -o /dev/null ./...
  go vet -tags integration ./...
  unformatted=$(gofmt -l .)
  if [ -n "$unformatted" ]; then
    echo "FAIL: unformatted files; run gofmt -w on them:" >&2
    echo "$unformatted" >&2
    exit 1
  fi
  go fix -tags integration -diff ./...
  go mod tidy -diff
  go test -race ./...
  golangci-lint run --build-tags integration ./...
done
