#!/usr/bin/env bash
# Erzeugt tools/ci/requirements-<name>.txt aus requirements-<name>.in neu: alle Abhängigkeiten mit fester Version und
# Hashes, aufgelöst mit uv für das Python des CI-Images (Stufe "lock" in tools/docker/ci.Dockerfile). Danach
# installiert das CI-Image genau diese Dateien (pip --require-hashes), lokal tun es tests/homeassistant/run.sh und
# tests/esphome/run.sh ebenso.
#   tools/ci/lock.sh [name...]   Standard: alle (ha esphome tools)
# Eine Version anheben: die Zeile in requirements-<name>.in ändern, dieses Skript ausführen, Pull Request.
set -euo pipefail
here=$(cd "$(dirname "$0")/../.." && pwd)
DOCKER=${DOCKER:-$(command -v docker || command -v podman || echo docker)}
names=("$@"); [ ${#names[@]} -gt 0 ] || names=(ha esphome tools)
ctx=$(mktemp -d); trap 'rm -rf "$ctx"' EXIT
bash "$here/tools/ci-image.sh" context "$ctx"
"$DOCKER" build -q --target lock -t afterparty-ci-lock -f "$ctx/tools/docker/ci.Dockerfile" "$ctx" >/dev/null
for n in "${names[@]}"; do
  in=$here/tools/ci/requirements-$n.in
  [ -f "$in" ] || { echo "no $in" >&2; exit 2; }
  "$DOCKER" run --rm -i afterparty-ci-lock sh -c 'cat > /tmp/r.in && uv pip compile -q --generate-hashes \
      --python /usr/bin/python3 --no-header --custom-compile-command "tools/ci/lock.sh" /tmp/r.in -o /tmp/r.txt && cat /tmp/r.txt' \
    < "$in" > "$ctx/out.txt"
  { echo "# Erzeugt von tools/ci/lock.sh aus requirements-$n.in; nicht von Hand ändern."; cat "$ctx/out.txt"; } \
    > "$here/tools/ci/requirements-$n.txt"
  echo "tools/ci/requirements-$n.txt: $(grep -c '==' "$here/tools/ci/requirements-$n.txt") packages"
done
