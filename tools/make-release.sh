#!/usr/bin/env bash
# Baut ein Release-Paket für Updates aus der Weboberfläche und install.sh --prebuilt:
#   dist/afterparty-<Version>-<Paket>.tar.gz (+ .sha256, + .sig wenn ein Signierschlüssel da ist)
# Paket des Zielgeräts "invoke" (vorher ./build.sh --no-tidal; ohne Tidal, proprietär, nicht weiterzugeben).
#   tools/make-release.sh [--target invoke] [--key <geheimer-schlüssel>]
# Schlüssel auch über AFTERPARTY_SIGNING_KEY (Inhalt, Base64)
# Schlüssel erzeugen: (cd src/relsign && go run . keygen ~/.config/afterparty/release.key); den ausgegebenen
# öffentlichen Schlüssel in docs/release-key.pub eintragen. Die Signatur deckt Version, Paket und Prüfsumme ab.
set -euo pipefail
cd "$(dirname "$0")/.."
KEY="" TARGET=invoke
while [ $# -gt 0 ]; do
  case $1 in
    --key) KEY=${2:?}; shift 2 ;;
    --target) TARGET=${2:?}; shift 2 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
ver=$(sh tools/version.sh)
stage=$(mktemp -d); trap 'rm -rf "$stage"' EXIT
# Die Go-Programme aus src/ kommen fertig aus build/ (./build.sh überspringt vorhandene Ergebnisse). Ist eines älter
# als die letzte Änderung unter src/ (gemeinsame Module), käme es unbemerkt alt ins Paket: dann abbrechen.
if [ "$TARGET" = invoke ]; then
  src_time=$(git log -1 --format=%ct -- src 2>/dev/null || echo 0)
  for m in afterpartyd castrecv btagent keeper; do
    b=build/$m/$m
    [ -f "$b" ] && [ "$(stat -c %Y "$b")" -lt "${src_time:-0}" ] \
      && { echo "$b is older than the last change in src/: run tools/build-$m.sh" >&2; exit 1; }
  done
  # sendspin-cli ebenso gegen seine Versionen, Patches und das Bauskript
  b=build/sendspin-cpp/sendspin-cli
  cpp_time=$(git log -1 --format=%ct -- tools/sendspin-cpp.versions tools/build-sendspin-cpp.sh \
    'tools/patches/sendspin-cpp-*' 'tools/patches/sendspin-cli-*' 2>/dev/null || echo 0)
  [ -f "$b" ] && [ "$(stat -c %Y "$b")" -lt "${cpp_time:-0}" ] \
    && { echo "$b is older than its versions or patches: run tools/build-sendspin-cpp.sh" >&2; exit 1; }
  # sendspin-player (Go) ebenso; seine Patches heißen sendspin-*, ohne cpp und cli
  b=build/sendspin/sendspin-player
  go_time=$(git log -1 --format=%ct -- tools/build-sendspin.sh 'tools/patches/sendspin-*' \
    ':!tools/patches/sendspin-cpp*' ':!tools/patches/sendspin-cli-*' 2>/dev/null || echo 0)
  [ -f "$b" ] && [ "$(stat -c %Y "$b")" -lt "${go_time:-0}" ] \
    && { echo "$b is older than its patches or build script: run tools/build-sendspin.sh" >&2; exit 1; }
  # the sound chain's plugins (light ring tap, equalizer)
  for b in build/viztap/afterparty-viz-tap.so build/viztap/afterparty-eq.so; do
    tap_time=$(git log -1 --format=%ct -- "device/src/$(basename "$b" .so).c" tools/build-viztap.sh 2>/dev/null || echo 0)
    [ -f "$b" ] && [ "$(stat -c %Y "$b")" -lt "${tap_time:-0}" ] \
      && { echo "$b is older than its source: run tools/build-viztap.sh" >&2; exit 1; }
  done
  # gmediarender: ohne den Patch dämpfte es zusätzlich zur Lautstärke des Geräts
  b=build/gmrender/gmediarender
  gm_time=$(git log -1 --format=%ct -- tools/build-gmrender.sh 'tools/patches/gmrender-*' 2>/dev/null || echo 0)
  [ -f "$b" ] && [ "$(stat -c %Y "$b")" -lt "${gm_time:-0}" ] \
    && { echo "$b is older than its patch or build script: run tools/build-gmrender.sh" >&2; exit 1; }
  # the programs of others, among them SSH and Bluetooth: built the way the build script says now
  for p in dropbear/dropbearmulti bluez/bluetoothd shairport/shairport-sync librespot/librespot snapclient/snapclient; do
    m=${p%/*}; [ -f "build/$p" ] || continue
    [ "$(cat "build/$m/recipe" 2>/dev/null)" = "$(sh tools/recipe.sh "$m")" ] \
      || { echo "build/$p was built from another version of its build script or patches: run tools/build-$m.sh" >&2; exit 1; }
  done
fi
scripts/assemble.sh "$stage/data" --target "$TARGET"
# A program built before the project was renamed looks for its settings in a folder that does not exist: bluetoothd then
# ran without main.conf and took the Bluetooth setup's connection.
old=$(grep -rlaF /data/leuchtfeuer/ "$stage/data/bin" "$stage/data/bluez" "$stage/data/lib" 2>/dev/null || true)
[ -z "$old" ] || { echo "built with the old folder name, build again: ${old//$stage\/data\//}" >&2; exit 1; }
name=$TARGET
# Jedes Programm im Paket ist eigenes oder hat Lizenz und Quelle in tools/third-party.list
python3 tools/third-party.py check-stage "$stage/data"
mkdir -p dist
pkg=dist/afterparty-$ver-$name.tar.gz
tar -C "$stage/data" --owner=0 --group=0 --sort=name -czf "$pkg" .
(cd dist && sha256sum "$(basename "$pkg")" > "$(basename "$pkg").sha256")
if [ -n "$KEY" ] || [ -n "${AFTERPARTY_SIGNING_KEY:-}" ]; then
  # Die Signatur nennt Version und Zielgerät; Geräte nehmen nur höhere Versionen der Form v1.2.3 an
  echo "$ver" | grep -Eq '^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9]+-g[0-9a-f]+)?$' \
    || { echo "version $ver cannot be signed: needs a clean tree with a tag like v1.2.3" >&2; exit 1; }
  tools/sign-release.sh ${KEY:+--key "$KEY"} "$pkg"
else
  echo "Note: no signing key, no .sig (updates from the web interface need it)" >&2
fi
ls -la dist/
