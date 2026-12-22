#!/usr/bin/env bash
# Der Cross-gcc für sendspin-cli als vorgebautes Paket: einmal frisch aus den gepinnten, geprüften Quellen gebaut
# (tools/build-cross-gcc.sh), bestimmt gepackt (tools/ci-sendspin.sh toolchain-pack) und als Asset
# cross-gcc-<schlüssel>.tar.zst an das Vorab-Release toolchain-<schlüssel> gehängt. CI und Releases holen es
# (toolchain-fetch) und vertrauen nur dem SHA-256 in der Zeile "prebuilt cross-gcc" von tools/sendspin-cpp.versions.
# Von Hand, auf dem Rechner des Maintainers (gh mit Schreibrecht), nie in der CI; wie tools/publish-beta.sh.
#   tools/toolchain-publish.sh --repo <besitzer>/<name>            frisch bauen und packen, die prebuilt-Zeile ausgeben
#   tools/toolchain-publish.sh --repo <besitzer>/<name> --upload   dazu das Vorab-Release anlegen (nie "Latest": der
#                                         stabile Update-Kanal des Geräts liest releases/latest); ein vorhandenes wird
#                                         nie ersetzt
#   tools/toolchain-publish.sh --repo <besitzer>/<name> --verify   frisch bauen, Byte für Byte mit dem veröffentlichten
#                                         Inhalt vergleichen
# Ablauf beim Erneuern (neues gcc/binutils, geändertes build-cross-gcc.sh oder Dockerfile): FORK_NOTES, version pins.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
cd "$here"
repo="" mode=build
while [ $# -gt 0 ]; do
  case $1 in
    --repo) repo=${2:-}; shift 2 ;;
    --upload|--verify) mode=$1; shift ;;
    *) sed -n '2,13p' "$0" >&2; exit 2 ;;
  esac
done
[ -n "$repo" ] || { sed -n '2,13p' "$0" >&2; exit 2; }
k=$(bash tools/ci-sendspin.sh toolchain-key)
tag=toolchain-$k asset=cross-gcc-$k.tar.zst
out=$here/build/toolchain-publish; mkdir -p "$out"

if [ "$mode" = --upload ] && gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
  echo "$tag exists already and is never replaced (a changed cross gcc gets a new key)" >&2; exit 1
fi
[ -z "$(git status --porcelain -- tools/sendspin-cpp.versions tools/build-cross-gcc.sh tools/docker)" ] ||
  { echo "the cross gcc's inputs have uncommitted changes: commit them first" >&2; exit 1; }

# frisch: nie ein vorhandener Bau
rm -rf build/cross-gcc
bash tools/ci-sendspin.sh toolchain
bash tools/ci-sendspin.sh toolchain-pack "$out/$asset" | tee "$out/pack.txt"
sha=$(sha256sum "$out/$asset" | cut -c1-64)
content=$(sed -n 's/.*content, uncompressed tar: \([0-9a-f]\{64\}\)).*/\1/p' "$out/pack.txt")
echo "$sha  $asset" > "$out/$asset.sha256"
echo "$sha" > build/cross-gcc/SHA256

case $mode in
  --verify)
    tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
    gh release download "$tag" --repo "$repo" -p "$asset" -D "$tmp"
    theirs=$(zstd -q -dc "$tmp/$asset" | sha256sum | cut -c1-64)
    if [ "$theirs" = "$content" ]; then echo "verified: $tag has the same content as this build ($content)"
    else echo "DIFFERENT: $tag has content $theirs, this build $content" >&2; exit 1; fi ;;
  --upload)
    notes=$(printf 'Cross gcc (armhf, glibc 2.23 sysroot) for building sendspin-cli; built by tools/toolchain-publish.sh from the pinned sources in tools/sendspin-cpp.versions at commit %s.\n\nKey %s. Asset sha256 %s; content (uncompressed tar) sha256 %s.\n\nNot a firmware release.' \
      "$(git rev-parse HEAD)" "$k" "$sha" "$content")
    gh release create "$tag" --repo "$repo" --prerelease --latest=false --title "Cross gcc $k (build tool, not a firmware release)" \
      --notes "$notes" "$out/$asset" "$out/$asset.sha256"
    echo "published $tag" ;;
esac
echo "line for tools/sendspin-cpp.versions:"
echo "prebuilt cross-gcc $k $sha"
