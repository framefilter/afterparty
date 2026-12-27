#!/usr/bin/env bash
# Kanal-Manifest (manifest.json und manifest.json.sig) aus fertigen, signierten Paketen: daraus erfahren Lautsprecher
# im Kanal stable oder beta, welche Version es gibt, wo die Pakete liegen und was neu ist (src/afterpartyd/update_auto.go).
#   tools/make-channel.sh --channel stable|beta --base-url <adresse der pakete> [--key <geheimer-schlüssel>]
#       [--notes <datei>] [--release-url <seite>] [--title <titel>] [--after <altes manifest.json> | --new-channel]
#       [--out <verzeichnis>] dist/afterparty-<version>-*.tar.gz
# Schlüssel auch über AFTERPARTY_SIGNING_KEY (Inhalt, Base64). --after: das bisher veröffentlichte Manifest des
# Kanals (mit .sig daneben); die neue Version muss neuer sein (Kanäle gehen nur vorwärts). Ausgabe nach --out
# (Vorgabe: Verzeichnis der Pakete).
# Brücke (FORK_NOTES.md, "Signature header"): Lautsprecher bis Release 5 prüfen nur die alte Kopfzeile. Ein Paket mit
# der neuen kommt nur in einen Kanal, dessen veröffentlichtes Manifest (--after) schon bei Release 6 ($BRIDGE) oder
# neuer steht, oder in einen Kanal, der nie veröffentlicht war (--new-channel). So kommt jeder Lautsprecher im Kanal
# erst an Release 6 vorbei; einer, der noch bei 5 steht, braucht Release 6 von Hand (scripts/rollout.sh).
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
# First package published in this repository. Numbers before the history was rewritten (release 6 was 223) are higher and do
# not compare; every package from here on knows the new header.
BRIDGE=v1.0.4-139-gf296131
CH="" BASE="" KEY="" NOTES="" RELURL="" TITLE="" AFTER="" OUT="" NEWCH=0
while [ $# -gt 0 ]; do
  case "$1" in
    --channel) CH=$2; shift 2 ;;
    --base-url) BASE=$2; shift 2 ;;
    --key) KEY=$2; shift 2 ;;
    --notes) NOTES=$2; shift 2 ;;
    --release-url) RELURL=$2; shift 2 ;;
    --title) TITLE=$2; shift 2 ;;
    --after) AFTER=$2; shift 2 ;;
    --new-channel) NEWCH=1; shift ;;
    --out) OUT=$2; shift 2 ;;
    --) shift; break ;;
    -*) echo "unknown option $1" >&2; exit 2 ;;
    *) break ;;
  esac
done
[ -n "$CH" ] && [ -n "$BASE" ] || { echo "--channel and --base-url are required" >&2; exit 2; }
[ $# -gt 0 ] || { echo "no packages given" >&2; exit 2; }
[ $NEWCH = 0 ] || [ -z "$AFTER" ] || { echo "--new-channel and --after exclude each other" >&2; exit 2; }
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
if [ -z "$KEY" ] && [ -n "${AFTERPARTY_SIGNING_KEY:-}" ]; then
  KEY=$tmp/key; printf '%s\n' "$AFTERPARTY_SIGNING_KEY" > "$KEY"; chmod 600 "$KEY"
fi
[ -n "$KEY" ] || { echo "no signing key: --key <file> or AFTERPARTY_SIGNING_KEY" >&2; exit 2; }
abs(){ echo "$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"; }
relsign(){ (cd "$here/src/relsign" && go run . "$@"); }
KEY=$(abs "$KEY")
# Version aus dem ersten Paketnamen; alle Pakete müssen sie tragen (prüft relsign manifest)
re='^afterparty-(v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9]+-g[0-9a-f]+)?)-[a-z0-9-]+\.tar\.gz$'
[[ $(basename "$1") =~ $re ]] || { echo "$1: name is not afterparty-<v1.2.3>-<package>.tar.gz" >&2; exit 1; }
ver=${BASH_REMATCH[1]}
pkgs=(); for p in "$@"; do pkgs+=("$(abs "$p")"); done
[ -n "$OUT" ] || OUT=$(dirname "${pkgs[0]}")
mkdir -p "$OUT"; OUT=$(cd "$OUT" && pwd)
pub=$(relsign pub "$KEY")
if [ -n "$AFTER" ]; then
  # Das alte Manifest muss mit demselben Schlüssel signiert sein, sonst ist seine Version nicht belegt
  old=$(relsign verify-manifest "$pub" "$(abs "$AFTER")" "$CH" | awk '{print $2}') \
    || { echo "$AFTER: not a valid $CH manifest for this key" >&2; exit 1; }
  relsign newer "$ver" "$old" >/dev/null 2>&1 || { echo "$CH channel is at $old already: $ver is not newer" >&2; exit 1; }
fi
# neue Kopfzeile: nur über die Brücke (siehe oben)
newhdr=0
for p in "${pkgs[@]}"; do
  h=; { read -r h < "$p.sig"; } 2>/dev/null || :
  [ "$h" = afterparty-release-v2 ] && newhdr=1
done
if [ $newhdr = 1 ] && [ $NEWCH = 0 ]; then
  [ -n "$AFTER" ] || { echo "packages signed with the new header: give --after <published manifest> (release 6 or newer) or --new-channel" >&2; exit 1; }
  [ "$old" = "$BRIDGE" ] || relsign newer "$old" "$BRIDGE" >/dev/null 2>&1 ||
    { echo "$CH channel is at $old, before $BRIDGE: speakers there refuse the new header; publish $BRIDGE first" >&2; exit 1; }
fi
args=(-channel "$CH" -version "$ver" -base-url "$BASE" -o "$OUT/manifest.json")
[ -n "$TITLE" ] && args+=(-title "$TITLE")
[ -n "$NOTES" ] && args+=(-notes-file "$(abs "$NOTES")")
[ -n "$RELURL" ] && args+=(-release-url "$RELURL")
relsign manifest "${args[@]}" "${pkgs[@]}"
relsign sign-manifest "$KEY" "$OUT/manifest.json"
relsign verify-manifest "$pub" "$OUT/manifest.json" "$CH" >/dev/null
echo "manifest $CH $ver: $OUT/manifest.json"
