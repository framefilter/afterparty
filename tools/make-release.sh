#!/usr/bin/env bash
# Baut ein Release-Paket für Updates aus der Weboberfläche und install.sh --prebuilt:
#   dist/afterparty-<Version>-<Paket>.tar.gz (+ .sha256, + .sig wenn ein Signierschlüssel da ist)
# Paket je Zielgerät: "invoke" (vorher ./build.sh --no-tidal; ohne Tidal, proprietär, nicht weiterzugeben) oder
# "generic-<arch>" (vorher tools/build-generic.sh <arch> und tools/build-wake-models.sh).
#   tools/make-release.sh [--target invoke|generic] [--arch amd64|arm64|armv7] [--key <geheimer-schlüssel>]
# Schlüssel auch über AFTERPARTY_SIGNING_KEY (Inhalt, Base64)
# Schlüssel erzeugen: (cd src/relsign && go run . keygen ~/.config/afterparty/release.key); den ausgegebenen
# öffentlichen Schlüssel in docs/release-key.pub eintragen. Die Signatur deckt Version, Paket und Prüfsumme ab.
set -euo pipefail
cd "$(dirname "$0")/.."
KEY="" TARGET=invoke ARCH=""
while [ $# -gt 0 ]; do
  case $1 in
    --key) KEY=${2:?}; shift 2 ;;
    --target) TARGET=${2:?}; shift 2 ;;
    --arch) ARCH=${2:?}; shift 2 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
ver=$(sh tools/version.sh)
stage=$(mktemp -d); trap 'rm -rf "$stage"' EXIT
# Die Go-Programme aus src/ kommen fertig aus build/ (./build.sh überspringt vorhandene Ergebnisse). Ist eines älter
# als die letzte Änderung unter src/ (gemeinsame Module), käme es unbemerkt alt ins Paket: dann abbrechen.
if [ "$TARGET" = invoke ]; then
  src_time=$(git log -1 --format=%ct -- src 2>/dev/null || echo 0)
  for m in afterpartyd castrecv btagent; do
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
fi
if [ "$TARGET" = generic ]; then
  scripts/assemble.sh "$stage/data" --target generic ${ARCH:+--arch "$ARCH"}
  name=generic-$(cat "$stage/data/ARCH")
else
  scripts/assemble.sh "$stage/data" --target "$TARGET"
  name=$TARGET
fi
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
