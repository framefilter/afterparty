#!/bin/sh
# castrecv und btagent ändern sich selten. Ein Bau aus unveränderten Quellen muss nach einem neuen Commit dieselbe
# Datei ergeben, sonst liefert jedes Update sie neu aus und braucht doppelt Platz auf /data (dort werden nur
# geänderte Dateien bereitgelegt, update_stage.go). Go schreibt sonst den Commit in die Datei (vcs.revision).
#   sh tests/build_reproducible_test.sh   (braucht Go; ohne Go übersprungen)
set -u
command -v go >/dev/null || { echo "übersprungen: kein Go"; exit 0; }
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1   # ohne Signier- und Benutzereinstellungen des Rechners
cd "$T" && git init -q . && git config user.email t@example.invalid && git config user.name test
mkdir -p tools src
for m in castrecv btagent keeper; do cp "$ROOT/tools/build-$m.sh" tools/; done
cp -r "$ROOT/src/castrecv" "$ROOT/src/btagent" "$ROOT/src/keeper" "$ROOT/src/lfbus" "$ROOT/src/mediaurl" src/
git add -A && git commit -q -m eins
for m in castrecv btagent keeper; do bash tools/build-$m.sh > /dev/null 2>&1 && cp build/$m/$m $m.1; done
git commit -q --allow-empty -m zwei
for m in castrecv btagent keeper; do
  bash tools/build-$m.sh > /dev/null 2>&1
  check "$m: gleicher Bau nach einem neuen Commit" "[ -f $m.1 ] && cmp -s $m.1 build/$m/$m"
done
[ $fail = 0 ] && echo "Alle Prüfungen bestanden." || exit 1
