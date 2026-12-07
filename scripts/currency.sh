#!/usr/bin/env bash
# currency reports every pin that trails its latest release: the mise tools, and the go directive
# and direct requirements of each module go.work lists. It prints one line for each,
# `<where>: <item> <pin> -> <latest>`, and exits 1 when there is any. A scan that fails exits
# nonzero with nothing on stdout and its diagnostics on stderr. It reads the network and writes
# nothing. Run it through `mise run currency`.
# See architecture/principles/rolling-currency.md
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
export GOWORK=off

latest_version() {
  local latest
  latest=$(mise latest "$1") || return
  if [ -z "$latest" ]; then
    echo "FAIL: mise latest $1 found no version; check the network or GitHub's rate limit, then rerun" >&2
    return 1
  fi
  echo "$latest"
}

trailing_tools() {
  local pins tool pin latest
  pins=$(mise ls --current --no-global --json |
    jq -r 'to_entries[] | .key as $tool | .value[] | "\($tool) \(.requested_version)"') || return
  while read -r -u 3 tool pin; do
    latest=$(latest_version "$tool") || return
    if [ "$pin" != "$latest" ]; then
      echo "mise.toml: $tool $pin -> $latest"
    fi
  done 3<<<"$pins"
}

trailing_requirements() {
  go list -m -u -f \
    "{{if and (not .Main) (not .Indirect) .Update}}$1: {{.Path}} {{.Version}} -> {{.Update.Version}}{{end}}" all
}

trailing_go_directive() {
  go mod edit -json |
    jq -r --arg where "$1" --arg latest "$go_minor" \
      '(.Go | split(".")[:2] | join(".")) | select(. != $latest) | "\($where): go \(.) -> \($latest)"'
}

go_minor=$(latest_version go | cut -d. -f1,2)
modules=$(go work edit -json go.work | jq -r '.Use[].DiskPath')
lines=$(trailing_tools)
trailing=${lines:+$lines$'\n'}
for mod in $modules; do
  cd "$root/$mod"
  where=$mod/go.mod
  where=${where#./}
  lines=$(trailing_requirements "$where")
  trailing+=${lines:+$lines$'\n'}
  lines=$(trailing_go_directive "$where")
  trailing+=${lines:+$lines$'\n'}
done
if [ -n "$trailing" ]; then
  printf '%s' "$trailing"
  exit 1
fi
