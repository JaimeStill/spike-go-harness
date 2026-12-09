#!/usr/bin/env bash
# The check's Go step: in each module go.work lists, with GOWORK=off, the gates in order (build,
# vet, gofmt, fix, tidy, test, lint), stopping at the first that fails; no gate writes. Vet, fix, and
# lint take the integration tiers too, which no gate runs. A nested module that doesn't require the
# base module takes it through go.work: its gates run with the workspace on, and without tidy.
# See STANDARDS.md, "Dependencies and references"
# See architecture/standards/go-elemental/principles/release-and-ci.md
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
base=$(go mod edit -json | jq -r '.Module.Path')
modules=$(go work edit -json go.work | jq -r '.Use[].DiskPath')
for mod in $modules; do
  echo "check: $mod"
  cd "$root/$mod"
  export GOWORK=off
  if go mod edit -json | jq -e --arg base "$base" \
    '.Module.Path != $base and all(.Require[]?; .Path != $base)' >/dev/null; then
    GOWORK=$root/go.work
  fi
  go build -o /dev/null ./...
  go vet -tags integration ./...
  unformatted=$(gofmt -l .)
  if [ -n "$unformatted" ]; then
    echo "FAIL: unformatted files; run gofmt -w on them:" >&2
    echo "$unformatted" >&2
    exit 1
  fi
  go fix -tags integration -diff ./...
  if [ "$GOWORK" = off ]; then
    go mod tidy -diff
  fi
  go test -race ./...
  golangci-lint run --build-tags integration ./...
done
