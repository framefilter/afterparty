#!/usr/bin/env bash
# Schritte der sendspin-cpp-Prüfung, dieselben in GitHub Actions (sendspin-cpp.yml, release.yml) und lokal
# (tools/ci-local.sh sendspin). Läuft auf dem Rechner und startet die Bau-Container aus tools/docker selbst.
#   tools/ci-sendspin.sh toolchain-key   Schlüssel des Cross-gcc: seine Werkzeugzeilen, sein Bauskript, seine Images
#   tools/ci-sendspin.sh toolchain-check die Zeile "prebuilt cross-gcc" in tools/sendspin-cpp.versions passt zum Schlüssel
#   tools/ci-sendspin.sh toolchain       Cross-gcc bauen (nichts, wenn build/cross-gcc schon dazu passt; lokal)
#   tools/ci-sendspin.sh toolchain-fetch den vorgebauten Cross-gcc holen (Release-Asset, Prüfsumme aus der prebuilt-Zeile;
#                                        Repository: GITHUB_REPOSITORY, lokal AFTERPARTY_REPO)
#   tools/ci-sendspin.sh toolchain-pack <datei>          build/cross-gcc als tar.zst, Byte für Byte bestimmt durch den
#                                                        Inhalt (sortiert, Zeiten 0, Besitzer 0); gibt beide SHA-256 aus
#   tools/ci-sendspin.sh toolchain-unpack <datei> <sha>  nur mit dieser SHA-256 und passendem Stempel nach build/cross-gcc
#   tools/ci-sendspin.sh build           sendspin-cli für das Gerät; passt ein Patch nicht: "PATCH DOES NOT APPLY"
#   tools/ci-sendspin.sh test            sendspin-cli und die Unit-Tests gebaut, Tests unter qemu-arm (aus dem Image)
#   tools/ci-sendspin.sh compare <a> <b> beide SHA-256 von sendspin-cli gleich (Reproduzierbarkeit)
# build und test geben die SHA-256 von build/sendspin-cpp/sendspin-cli aus (in der CI auch als Ausgabe "sha").
# Der Cross-gcc wird in der CI nie gebaut: er liegt als Asset cross-gcc-<schlüssel>.tar.zst am Vorab-Release
# toolchain-<schlüssel> (tools/toolchain-publish.sh, von Hand); vertraut wird nur der SHA-256 in der prebuilt-Zeile.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
cd "$here"
versions=tools/sendspin-cpp.versions
repo=${GITHUB_REPOSITORY:-${AFTERPARTY_REPO:-}}   # <besitzer>/<name>; in der CI vom Lauf
sha_out() {
  local sha; sha=$(sha256sum build/sendspin-cpp/sendspin-cli | cut -c1-64)
  echo "sendspin-cli sha256 $sha"
  [ -z "${GITHUB_OUTPUT:-}" ] || echo "sha=$sha" >> "$GITHUB_OUTPUT"
}
err() { echo "$2" >&2; [ "${GITHUB_ACTIONS:-}" = true ] && echo "::error title=$1::$2"; exit 1; }
key() {
  { grep -E '^tool (binutils|gcc|gmp|mpfr|mpc) ' "$versions"
    cat tools/build-cross-gcc.sh tools/docker/xenial-armhf.Dockerfile tools/docker/xenial-armhf-gcc.Dockerfile; } |
    sha256sum | cut -c1-16
}
# prebuilt cross-gcc <schlüssel> <sha256 des Assets>
prebuilt() { awk '$1=="prebuilt" && $2=="cross-gcc" { print $3, $4; f=1 } END { exit !f }' "$versions"; }
# check: setzt K (Schlüssel) und S (SHA-256 des Assets) oder bricht mit einer Erklärung ab
check() {
  local pk="" psha=""; K=$(key)
  read -r pk psha <<<"$(prebuilt || :)"
  [ -n "$pk" ] && [ ${#psha} = 64 ] || err "cross gcc" "$versions: no line 'prebuilt cross-gcc <key> <sha256>'"
  S=$psha
  [ "$pk" = "$K" ] || err "cross gcc" "the cross gcc's inputs changed (tool lines, build-cross-gcc.sh or its Dockerfiles: key $K, prebuilt $pk): publish a new one with tools/toolchain-publish.sh and put its line into $versions (FORK_NOTES, version pins)"
}
unpack() {
  local got; got=$(sha256sum "$1" | cut -c1-64)
  [ "$got" = "$2" ] || err "cross gcc" "TOOLCHAIN CHANGED: $1 has sha256 $got, expected $2"
  rm -rf build/cross-gcc && mkdir -p build && zstd -q -dc "$1" | tar -C build -xf -
  [ "$(cat build/cross-gcc/STAMP)" = "$(bash tools/build-cross-gcc.sh --stamp)" ] ||
    err "cross gcc" "$1 was built from other tool lines"
  echo "cross gcc (sha256 $got): $(head -1 build/cross-gcc/VERSIONS)"
}
case ${1:-} in
  toolchain-key) key ;;
  toolchain-check) check; echo "prebuilt cross gcc matches its inputs: toolchain-$K, sha256 $S" ;;
  toolchain) bash tools/build-cross-gcc.sh ;;
  toolchain-fetch)
    check
    if [ "$(cat build/cross-gcc/SHA256 2>/dev/null)" = "$S" ]; then echo "cross gcc toolchain-$K already here"; exit 0; fi
    [ -n "$repo" ] || err "cross gcc" "toolchain-fetch: set AFTERPARTY_REPO=<owner>/<name> (the repository with the toolchain-$K release)"
    tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
    gh release download "toolchain-$K" --repo "$repo" -p "cross-gcc-$K.tar.zst" -D "$tmp" ||
      err "cross gcc" "could not download cross-gcc-$K.tar.zst from release toolchain-$K of $repo"
    unpack "$tmp/cross-gcc-$K.tar.zst" "$S"
    echo "$S" > build/cross-gcc/SHA256 ;;
  toolchain-pack)
    [ $# = 2 ] || { echo "toolchain-pack: need the output file" >&2; exit 2; }
    [ "$(cat build/cross-gcc/STAMP 2>/dev/null)" = "$(bash tools/build-cross-gcc.sh --stamp)" ] ||
      { echo "toolchain-pack: build/cross-gcc is missing or does not match the tool lines" >&2; exit 1; }
    tar -C build --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner --format=gnu --exclude=cross-gcc/SHA256 \
      -cf "$2.tar" cross-gcc
    content=$(sha256sum "$2.tar" | cut -c1-64)
    zstd -q -T0 -12 --rm -f "$2.tar" -o "$2"
    sha=$(sha256sum "$2" | cut -c1-64)
    echo "cross gcc: $2, $(du -m "$2" | cut -f1) MB, sha256 $sha (content, uncompressed tar: $content)" ;;
  toolchain-unpack)
    [ $# = 3 ] && [ -n "$3" ] || { echo "toolchain-unpack: need the file and its SHA-256 (got '${3:-}')" >&2; exit 2; }
    unpack "$2" "$3" ;;
  build) bash tools/build-sendspin-cpp.sh; cat build/sendspin-cpp/sources.txt; sha_out ;;
  test) SENDSPIN_QEMU=image bash tools/test-sendspin-cpp.sh; sha_out ;;
  compare)
    [ $# = 3 ] && [ -n "$2" ] && [ -n "$3" ] || { echo "compare: need two SHA-256 values (got '${2:-}' '${3:-}')" >&2; exit 2; }
    if [ "$2" = "$3" ]; then echo "reproducible: both builds give $2"
    else err "sendspin-cli not reproducible" "NOT REPRODUCIBLE: sendspin-cli built twice from the same sources differs: $2 vs $3"; fi ;;
  *) sed -n '2,17p' "$0" >&2; exit 2 ;;
esac
