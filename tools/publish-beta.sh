#!/usr/bin/env bash
# Beta-Kanal auf GitHub vorwärts setzen: das Release "beta" (Vorabversion, immer dasselbe) bekommt ein neues
# manifest.json. Aus dem Release-Workflow: bei einer Testfassung (workflow_dispatch) mit den Paketen selbst (--upload),
# bei einer stabilen Version zeigt das Manifest auf die Pakete des Tags. Kanäle gehen nur vorwärts: ist beta schon
# gleich oder neuer, Rückgabe 3 und nichts geändert.
#   tools/publish-beta.sh --repo <besitzer/name> --sha <commit> --base-url <adresse der pakete> --notes <datei>
#       [--release-url <seite>] [--upload] dist/afterparty-<version>-*.tar.gz
# Schlüssel über AFTERPARTY_SIGNING_KEY (wie tools/sign-release.sh) oder --key.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
REPO="" SHA="" BASE="" NOTES="" RELURL="" UPLOAD=0 KEYARG=()
while [ $# -gt 0 ]; do
  case "$1" in
    --repo) REPO=$2; shift 2 ;;
    --sha) SHA=$2; shift 2 ;;
    --base-url) BASE=$2; shift 2 ;;
    --notes) NOTES=$2; shift 2 ;;
    --release-url) RELURL=$2; shift 2 ;;
    --key) KEYARG=(--key "$2"); shift 2 ;;
    --upload) UPLOAD=1; shift ;;
    -*) echo "unknown option $1" >&2; exit 2 ;;
    *) break ;;
  esac
done
[ -n "$REPO" ] && [ -n "$SHA" ] && [ -n "$BASE" ] && [ -n "$NOTES" ] && [ $# -gt 0 ] || { echo "usage: see the header of $0" >&2; exit 2; }
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/old" "$tmp/new"
after=()
# Kanal schon veröffentlicht: nur vorwärts und über die Brücke (make-channel.sh); --new-channel nur, wenn es das
# Release beta noch nicht gibt, nicht schon bei einem fehlgeschlagenen Herunterladen
if gh release download beta --repo "$REPO" -p manifest.json -p manifest.json.sig -D "$tmp/old" >/dev/null 2>&1; then
  after=(--after "$tmp/old/manifest.json")
elif gh release view beta --repo "$REPO" >/dev/null 2>&1; then
  echo "release beta exists, but its manifest could not be downloaded" >&2; exit 1
else
  after=(--new-channel)
fi
mc=(--channel beta --base-url "$BASE" --notes "$NOTES" --title "Afterparty beta" --out "$tmp/new")
[ -n "$RELURL" ] && mc+=(--release-url "$RELURL")
if ! out=$(bash "$here/tools/make-channel.sh" "${mc[@]}" "${KEYARG[@]}" "${after[@]}" "$@" 2>&1); then
  echo "$out" >&2
  case "$out" in *"is not newer"*) exit 3 ;; esac
  exit 1
fi
echo "$out"
ver=$(sed -n 's/^ "version": "\(.*\)",$/\1/p' "$tmp/new/manifest.json")
if ! gh release view beta --repo "$REPO" >/dev/null 2>&1; then
  gh release create beta --repo "$REPO" --prerelease --target "$SHA" --title "Afterparty beta" --notes-file "$NOTES"
fi
# Erst die Pakete, dann das Manifest, zuletzt alte Pakete weg: ein Lautsprecher sieht nie ein Manifest ohne Pakete
if [ "$UPLOAD" = 1 ]; then
  sigs=(); for p in "$@"; do sigs+=("$p.sig"); done
  gh release upload beta --repo "$REPO" --clobber "$@" "${sigs[@]}"
fi
gh release upload beta --repo "$REPO" --clobber "$tmp/new/manifest.json" "$tmp/new/manifest.json.sig"
gh release edit beta --repo "$REPO" --prerelease --title "Afterparty beta ($ver)" --notes-file "$NOTES"
keep=" "; if [ "$UPLOAD" = 1 ]; then for p in "$@"; do keep+="$(basename "$p") $(basename "$p").sig "; done; fi
gh release view beta --repo "$REPO" --json assets -q '.assets[].name' | while read -r a; do
  case "$a" in afterparty-*) [[ $keep == *" $a "* ]] || gh release delete-asset beta "$a" --repo "$REPO" --yes ;; esac
done
echo "beta channel at $ver"
