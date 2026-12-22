#!/usr/bin/env bash
# Das CI-Image (tools/docker/ci.Dockerfile): bauen, als Datei sichern und laden, Prüfungen darin ausführen. Dieselben
# Befehle in GitHub Actions (ci.yml) und lokal (tools/ci-local.sh).
#   tools/ci-image.sh key                 Schlüssel: SHA-256 über alles, was ins Image geht (Cache-Schlüssel der CI)
#   tools/ci-image.sh tag                 afterparty-ci:<Schlüssel>
#   tools/ci-image.sh build               baut das Image (nur, wenn es mit diesem Schlüssel noch fehlt)
#   tools/ci-image.sh save|load <Datei>   als zstd-komprimiertes Archiv (Actions-Cache)
#   tools/ci-image.sh run [--committed] <Gruppe...>   tests/run.sh <Gruppe...> im Image
# run legt nichts vom Rechner in den Container: die Quellen gehen als tar über stdin hinein (die Dateien im Index und
# nicht ignorierte neue Dateien; --committed: nur HEAD), werden dort ein Git-Repository mit einem Commit, und der
# Container läuft ohne Netz (--network none) als Benutzer ci. Gleich unter Docker als root (Runner) und rootless podman.
# DOCKER=<Programm> wählt docker oder podman (Standard: docker, sonst podman).
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
DOCKER=${DOCKER:-$(command -v docker || command -v podman || echo docker)}

# Was ins Image geht, relativ zum Repository: Dockerfile, Python-Locks, go.mod/go.sum jedes Moduls
inputs() {
  cd "$here"
  echo tools/docker/ci.Dockerfile; ls tools/ci/requirements-*.txt 2>/dev/null || :
  ls src/*/go.mod src/*/go.sum 2>/dev/null
}
context() { # context <Ordner>
  local d=$1 f
  rm -rf "$d"; mkdir -p "$d"
  for f in $(inputs); do mkdir -p "$d/$(dirname "$f")"; cp "$here/$f" "$d/$f"; done
}
key() {
  local f
  for f in $(inputs | LC_ALL=C sort); do printf '%s %s\n' "$(sha256sum < "$here/$f" | cut -c1-64)" "$f"; done |
    sha256sum | cut -c1-16
}
tag() { echo "afterparty-ci:$(key)"; }

build() {
  local t; t=$(tag)
  if "$DOCKER" image inspect "$t" >/dev/null 2>&1; then echo "CI image $t already built"; return 0; fi
  local ctx; ctx=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$ctx'" RETURN
  context "$ctx"
  echo "building CI image $t (tools/docker/ci.Dockerfile)"
  local s; s=$(date +%s)
  "$DOCKER" build -q -t "$t" -f "$ctx/tools/docker/ci.Dockerfile" "$ctx" >/dev/null ||
    { echo "ERROR: building the CI image failed (tools/docker/ci.Dockerfile; messages above)" >&2; return 1; }
  echo "built $t in $(( $(date +%s) - s )) s"
}

sources() { # tar der Quellen nach stdout
  cd "$here"
  if [ "${1:-}" = --committed ]; then git archive --format=tar HEAD; return; fi
  git ls-files -z -co --exclude-standard | tar --null -T - --ignore-failed-read -c -f - 2>/dev/null
}

run() {
  local committed=""
  [ "${1:-}" = --committed ] && { committed=--committed; shift; }
  [ $# -gt 0 ] || { echo "usage: $0 run [--committed] <group...>" >&2; return 2; }
  local t; t=$(tag)
  "$DOCKER" image inspect "$t" >/dev/null 2>&1 || { echo "ERROR: CI image $t missing (tools/ci-image.sh build)" >&2; return 1; }
  local env=()
  [ "${GITHUB_ACTIONS:-}" = true ] && env=(-e GITHUB_ACTIONS=true)
  sources $committed | "$DOCKER" run --rm -i --network=none "${env[@]}" "$t" bash -c '
    set -e; mkdir w; cd w; tar -x -f -
    git init -q; git add -A
    git -c user.name=ci -c user.email=ci@example.invalid -c commit.gpgsign=false commit -q -m "CI source"
    exec tests/run.sh "$@"' _ "$@"
}

cmd=${1:-}; shift || true
case $cmd in
  key) key ;;
  tag) tag ;;
  inputs) inputs ;;
  context) context "$1" ;;
  build) build ;;
  save) [ $# = 1 ] || { echo "usage: $0 save <file>" >&2; exit 2; }
        "$DOCKER" save "$(tag)" | zstd -q -T0 -3 -o "$1" -f ;;
  load) [ $# = 1 ] || { echo "usage: $0 load <file>" >&2; exit 2; }
        zstd -q -dc "$1" | "$DOCKER" load -q >/dev/null
        "$DOCKER" image inspect "$(tag)" >/dev/null 2>&1 ||
          { echo "ERROR: $1 does not hold $(tag)" >&2; exit 1; }
        echo "loaded $(tag)" ;;
  run) run "$@" ;;
  *) sed -n '2,13p' "$0" >&2; exit 2 ;;
esac
