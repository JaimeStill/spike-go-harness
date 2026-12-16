#!/usr/bin/env bash
# Runs a live tier uncached, with go test's flags given as arguments, such as -run TestSummary: the
# toolkit's, media's, skill's, or documents' when the first argument is toolkit, media, skill, or
# documents, and otherwise the base module's. No client bounds a whole reply, so go test's own timeout
# ends a run that hangs.
# See documents/integration/doc.go
# See integration/doc.go
# See media/integration/doc.go
# See skill/integration/doc.go
# See toolkit/integration/doc.go
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off
tier=./integration
case "${1:-}" in
  toolkit | media | skill | documents)
    GOWORK=$PWD/go.work
    tier=./$1/integration
    shift
    ;;
esac
go test -race -tags integration -count=1 -timeout 3h -v "$tier" "$@"
