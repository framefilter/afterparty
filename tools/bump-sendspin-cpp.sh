#!/usr/bin/env bash
# Hebt sendspin-cli in tools/sendspin-cpp.versions auf ein neueres Release (Standard: das neueste vX.Y.Z-Tag) und
# trägt dazu die sendspin-cpp-Version ein, die dieses Release verlangt, sowie die Tags und Commits der Abhängigkeiten,
# die sendspin-cpp bei diesem Tag selbst nennt.
#   tools/bump-sendspin-cpp.sh [cli-tag]
# Vorher wendet es alle Patches aus tools/patches/sendspin-cpp.series in dieser Reihenfolge auf die neuen
# Quellen an. Passt einer nicht, nennt es Patch und Tag, zeigt die Meldung von git apply und lässt die .versions-Datei
# unverändert (Exit 3): dann den Patch auf das neue Release umschreiben und erneut aufrufen.
# Danach: tools/build-sendspin-cpp.sh, die Tests (tools/test-sendspin-cpp.sh), Diff der .versions-Datei lesen,
# committen (Ablauf: FORK_NOTES, Abschnitt sendspin-cpp-cli). Werkzeugzeilen (gcc, binutils, cmake ...) ändert das
# Skript nicht: Ablauf in den Kommentaren der .versions-Datei.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
versions=$here/tools/sendspin-cpp.versions
src=$here/build/src-cpp
export GIT_CONFIG_GLOBAL=/dev/null

field() { awk -v n="$1" -v c="$2" '$1=="src" && $2==n {print $c}' "$versions"; }

# Klon unter build/src-cpp/NAME mit allen Tags
clone() {
  local name=$1 url=$2 d=$src/$1
  [ -d "$d/.git" ] || git clone -q --no-checkout "$url" "$d"
  git -C "$d" fetch -q --tags --force origin
}

# Commit eines Tags im entfernten Repository (annotierte Tags: der Commit dahinter)
remote_commit() {
  local url=$1 tag=$2 out
  out=$(git ls-remote "$url" "refs/tags/$tag" "refs/tags/$tag^{}")
  echo "$out" | awk '$2 ~ /\^\{\}$/ {print $1; f=1} END {exit !f}' || echo "$out" | awk 'NR==1 {print $1}'
}

mkdir -p "$src"
cli_url=$(field sendspin-cli 3); lib_url=$(field sendspin 3)
clone sendspin-cli "$cli_url"
cli_tag=${1:-$(git -C "$src/sendspin-cli" tag --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1)}
cli_commit=$(git -C "$src/sendspin-cli" rev-parse "refs/tags/$cli_tag^{commit}")
lib_tag=$(git -C "$src/sendspin-cli" show "$cli_commit:CMakeLists.txt" |
  awk '$1=="set(SENDSPIN_GIT_TAG" {gsub(/[")]/, "", $2); print $2; exit}')
[ -n "$lib_tag" ] || { echo "sendspin-cli $cli_tag: no SENDSPIN_GIT_TAG in CMakeLists.txt" >&2; exit 1; }
clone sendspin "$lib_url"
lib_commit=$(git -C "$src/sendspin" rev-parse "refs/tags/$lib_tag^{commit}")

new=$(mktemp); work=$(mktemp -d)
trap 'rm -f "$new"; rm -rf "$work"' EXIT

# Patches in Bau-Reihenfolge (tools/patches/sendspin-cpp.series) auf Kopien der neuen Quellen
git -C "$src/sendspin-cli" archive "$cli_commit" | (mkdir -p "$work/sendspin-cli" && tar -x -C "$work/sendspin-cli")
git -C "$src/sendspin" archive "$lib_commit" | (mkdir -p "$work/sendspin" && tar -x -C "$work/sendspin")
bad=0
while read -r dir patch; do
  case $dir in sendspin) at="sendspin-cpp $lib_tag" ;; *) at="sendspin-cli $cli_tag" ;; esac
  if ! msg=$(cd "$work/$dir" && git apply "$here/tools/patches/$patch" 2>&1); then
    printf '\nPATCH DOES NOT APPLY: tools/patches/%s against %s\n%s\n' "$patch" "$at" "$msg" >&2
    bad=1
  fi
done < <(grep -v '^#' "$here/tools/patches/sendspin-cpp.series" | grep .)
if [ $bad = 1 ]; then
  echo "tools/sendspin-cpp.versions left unchanged: rewrite the patch(es) above for sendspin-cli $cli_tag, then run again" >&2
  exit 3
fi
grep -v '^src \|^test ' "$versions" > "$new"
printf 'src %-12s %-52s %-7s %s\n' sendspin-cli "$cli_url" "$cli_tag" "$cli_commit" >> "$new"
printf 'src %-12s %-52s %-7s %s\n' sendspin "$lib_url" "$lib_tag" "$lib_commit" >> "$new"
# Abhängigkeiten aus cmake/host.cmake von sendspin-cpp bei diesem Tag: Name, Repository, Tag je FetchContent_Declare
git -C "$src/sendspin" show "$lib_commit:cmake/host.cmake" | awk '
  /FetchContent_Declare\(/ {d=1; name=""; url=""; next}
  d && name=="" && $1 ~ /^[A-Za-z_]+$/ {name=$1; next}
  d && $1=="GIT_REPOSITORY" {url=$2}
  d && $1=="GIT_TAG" {print name, url, $2; d=0}' |
while read -r name url tag; do
  if echo "$tag" | grep -qE '^[0-9a-f]{40}$'; then commit=$tag
  else commit=$(remote_commit "$url" "$tag"); fi
  [ -n "$commit" ] || { echo "$name: tag $tag not found at $url" >&2; exit 1; }
  printf 'src %-12s %-52s %-7s %s\n' "$name" "$url" "$tag" "$commit"
done >> "$new"
# googletest für die Testläufe (tools/test-sendspin-cpp.sh): den Tag, den sendspin-cli (GOOGLETEST_GIT_TAG) und die
# Tests von sendspin-cpp (tests/CMakeLists.txt) bei diesen Tags nennen
gt_tag() { # gt_tag <repo> <commit> <datei>: Tag aus GOOGLETEST_GIT_TAG oder dem GIT_TAG des googletest-Blocks
  git -C "$1" show "$2:$3" | awk '
    $1=="set(GOOGLETEST_GIT_TAG" {gsub(/[")]/, "", $2); v=$2}
    $1=="googletest" {b=1} b && $1=="GIT_REPOSITORY" {u=$2} b && $1=="GIT_TAG" {t=$2; b=0}
    END {if (t ~ /^\$/) t=v; print u, t}'
}
for which in cli lib; do
  if [ $which = cli ]; then read -r gt_url tag <<<"$(gt_tag "$src/sendspin-cli" "$cli_commit" CMakeLists.txt)"
  else read -r gt_url tag <<<"$(gt_tag "$src/sendspin" "$lib_commit" tests/CMakeLists.txt)"; fi
  [ -n "$tag" ] && [ -n "$gt_url" ] || { echo "googletest for the $which tests not found" >&2; exit 1; }
  commit=$(remote_commit "$gt_url" "$tag")
  [ -n "$commit" ] || { echo "googletest: tag $tag not found at $gt_url" >&2; exit 1; }
  printf 'test %-12s %-52s %-7s %s\n' "googletest-$which" "$gt_url" "$tag" "$commit"
done >> "$new"
cp "$new" "$versions"
git -C "$here" diff --stat -- tools/sendspin-cpp.versions
echo "sendspin-cli $cli_tag (sendspin-cpp $lib_tag) entered; next: tools/build-sendspin-cpp.sh and the tests"
