#!/usr/bin/env bash
# currency reports every pin that trails its latest release: the mise tools, the go directive and
# direct requirements of each module go.work lists, the lab client's mise tools and package.json
# pins, its layers' release tags among them, and each compose/*/Dockerfile's FROM tag, compared with
# the image's newest numbered tag with the pin's suffix, such as -alpine, if it has one. It prints
# one line for each, `<where>: <item> <pin> -> <latest>`, and exits 1 when there is any. A scan that
# fails exits nonzero with nothing on stdout and its diagnostics on stderr. It reads the network and
# writes nothing. Run it through `mise run currency`.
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

trailing_client_tools() {
  local pins tool pin latest
  pins=$(cd "$root/$client" && mise ls --current --no-global --json |
    jq -r --arg source "$root/$client/mise.toml" \
      'to_entries[] | .key as $tool | .value[] | select(.source.path == $source) | "\($tool) \(.requested_version)"') ||
    return
  while read -r -u 3 tool pin; do
    latest=$(cd "$root/$client" && latest_version "$tool") || return
    if [ "$pin" != "$latest" ]; then
      echo "$client/mise.toml: $tool $pin -> $latest"
    fi
  done 3<<<"$pins"
}

npm_view() {
  PATH=$client_path pnpm --dir "$root/$client" view "$@"
}

newest_in_range() {
  npm_view "$1@$2" version --json | jq -r 'if type == "array" then .[] else . end' | sort -V | tail -n 1
}

trailing_packages() {
  local manifest=$root/$client/package.json pins package pin spec latest range
  pins=$(jq -r '.dependencies + .devDependencies | to_entries[] | "\(.key) \(.value)"' "$manifest") || return
  while read -r -u 3 package pin; do
    case $pin in
      github:*)
        spec=${pin#github:}
        pin=${spec#*#}
        latest=$(gh api "repos/${spec%%#*}/releases/latest" --jq .tag_name) || return
        ;;
      *)
        case $package in
          # typescript is held to the newest version typescript-eslint's peer range accepts, and
          # rolldown to the newest vite's dependency range accepts, so the build runs the one vite
          # tests.
          typescript)
            range=$(npm_view "typescript-eslint@$(jq -r '.devDependencies["typescript-eslint"]' "$manifest")" \
              peerDependencies.typescript) || return
            latest=$(newest_in_range typescript "$range") || return
            ;;
          rolldown)
            range=$(npm_view "vite@$(jq -r '.devDependencies.vite' "$manifest")" dependencies.rolldown) || return
            latest=$(newest_in_range rolldown "$range") || return
            ;;
          *)
            latest=$(npm_view "$package" version) || return
            ;;
        esac
        ;;
    esac
    if [ -z "$latest" ]; then
      echo "FAIL: found no latest version of $package; check the network or GitHub's rate limit, then rerun" >&2
      return 1
    fi
    if [ "$pin" != "$latest" ]; then
      echo "$client/package.json: $package $pin -> $latest"
    fi
  done 3<<<"$pins"
}

latest_numbered_tag() {
  local image=$1 pin=$2 suffix pattern tags latest
  suffix=${pin#"${pin%%[!0-9.]*}"}
  pattern=${suffix//./\\.}
  tags=$(crane ls "$image") || return
  latest=$(grep -E "^[0-9]+(\.[0-9]+)+$pattern\$" <<<"$tags" | sed "s/$pattern\$//" | sort -V | tail -n 1) || true
  if [ -z "$latest" ]; then
    echo "FAIL: found no numbered tag${suffix:+ ending in $suffix} of $image; check the network or the registry, then rerun" >&2
    return 1
  fi
  echo "$latest$suffix"
}

trailing_dockerfile_bases() {
  local dockerfile ref image pin latest
  for dockerfile in compose/*/Dockerfile; do
    if [ ! -e "$dockerfile" ]; then
      continue
    fi
    ref=$(sed -n '/^FROM /{s/^FROM  *\([^ ]*\).*/\1/p;q;}' "$dockerfile") || return
    image=${ref%:*}
    pin=${ref##*:}
    latest=$(latest_numbered_tag "$image" "$pin") || return
    if [ "$pin" != "$latest" ]; then
      echo "$dockerfile: $image $pin -> $latest"
    fi
  done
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

client=lab/client
client_path=$(mise -C "$client" exec -- printenv PATH)
go_minor=$(latest_version go | cut -d. -f1,2)
modules=$(go work edit -json go.work | jq -r '.Use[].DiskPath')
lines=$(trailing_tools)
trailing=${lines:+$lines$'\n'}
lines=$(trailing_client_tools)
trailing+=${lines:+$lines$'\n'}
lines=$(trailing_packages)
trailing+=${lines:+$lines$'\n'}
lines=$(trailing_dockerfile_bases)
trailing+=${lines:+$lines$'\n'}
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
