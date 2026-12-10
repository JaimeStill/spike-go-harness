#!/usr/bin/env bash
# Runs the store benchmarks on JSONL and on PostgreSQL, each with -count=6, and prints each
# backend's benchstat summary and their comparison. It refuses to start while any container, volume,
# or network of its Compose project exists, naming each and removing none. Once started, whether the
# run passes or fails, it removes the PostgreSQL service, its volume and network, the JSONL
# directory, and the raw output, then fails naming any of them left.
# See compose/measure.yml
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
compose=(docker compose -f compose/measure.yml)
project=spike-go-harness-measure
parent=$root/.measure

label=com.docker.compose.project=$project
found() {
  for c in $(docker ps -a --filter "label=$label" --format '{{.Names}}'); do left+=("container $c"); done
  for v in $(docker volume ls --filter "label=$label" --format '{{.Name}}'); do left+=("volume $v"); done
  for n in $(docker network ls --filter "label=$label" --format '{{.Name}}'); do left+=("network $n"); done
}

left=()
found
if [ "${#left[@]}" -gt 0 ]; then
  printf 'measure: Compose project %s already exists; remove it first:\n' "$project" >&2
  printf '  %s\n' "${left[@]}" >&2
  exit 1
fi

cleanup() {
  rc=$?
  trap - EXIT INT TERM
  if [ -n "${job:-}" ]; then
    kill -TERM -- "-$job" 2>/dev/null || true
    wait "$job" 2>/dev/null || true
  fi
  if [ "$rc" -ne 0 ] && [ -s "${out:-}" ]; then
    tail -n 40 "$out" >&2
  fi
  "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  rm -rf "${run:-}"
  rmdir "$parent" 2>/dev/null || true
  left=()
  found
  if [ -n "${run:-}" ] && [ -e "$run" ]; then left+=("directory $run"); fi
  if [ "${#left[@]}" -gt 0 ]; then
    printf 'measure: left behind: %s\n' "${left[@]}" >&2
    rc=1
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir -p "$parent"
run=$(mktemp -d "$parent/run.XXXXXX")
mkdir "$run/tmp"

"${compose[@]}" up -d --wait --wait-timeout 120 --build

set -m
bench() {
  out=$2
  TMPDIR="$run/tmp" go -C "$1" test -run '^$' -bench . -count=6 -timeout 0 ./test/ >"$2" &
  job=$!
  wait "$job"
  job=
}
GOWORK=off bench store/jsonl "$run/jsonl.txt"
GOWORK=$root/go.work POSTGRES_DSN="postgres://app:app@127.0.0.1:${POSTGRES_PORT:-5447}/app?sslmode=disable" \
  bench postgres "$run/postgres.txt"

benchstat() {
  GOWORK=off go -C postgres tool benchstat "$@"
}
echo "== JSONL"
benchstat "jsonl=$run/jsonl.txt"
echo
echo "== PostgreSQL"
benchstat "postgres=$run/postgres.txt"
echo
echo "== JSONL against PostgreSQL"
benchstat -ignore pkg "jsonl=$run/jsonl.txt" "postgres=$run/postgres.txt"
