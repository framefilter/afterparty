#!/usr/bin/env bash
# Kanal-Manifest (manifest.json und manifest.json.sig) aus fertigen, signierten Paketen: daraus erfahren Lautsprecher
# im Kanal stable oder beta, welche Version es gibt, wo die Pakete liegen und was neu ist (src/afterpartyd/update_auto.go).
#   tools/make-channel.sh --channel stable|beta --base-url <adresse der pakete> [--key <geheimer-schlüssel>]
# Schlüssel auch über AFTERPARTY_SIGNING_KEY (Inhalt, Base64). --after: das bisher veröffentlichte Manifest des
# Kanals (mit .sig daneben); die neue Version muss neuer sein (Kanäle gehen nur vorwärts). Ausgabe nach --out
# (Vorgabe: Verzeichnis der Pakete).
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
while [ $# -gt 0 ]; do
  case "$1" in
    --channel) CH=$2; shift 2 ;;
    --base-url) BASE=$2; shift 2 ;;
    --key) KEY=$2; shift 2 ;;
    --notes) NOTES=$2; shift 2 ;;
    --release-url) RELURL=$2; shift 2 ;;
    --title) TITLE=$2; shift 2 ;;
    --after) AFTER=$2; shift 2 ;;
    --out) OUT=$2; shift 2 ;;
    --) shift; break ;;
    -*) echo "unknown option $1" >&2; exit 2 ;;
    *) break ;;
  esac
done
[ -n "$CH" ] && [ -n "$BASE" ] || { echo "--channel and --base-url are required" >&2; exit 2; }
[ $# -gt 0 ] || { echo "no packages given" >&2; exit 2; }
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
args=(-channel "$CH" -version "$ver" -base-url "$BASE" -o "$OUT/manifest.json")
[ -n "$TITLE" ] && args+=(-title "$TITLE")
[ -n "$NOTES" ] && args+=(-notes-file "$(abs "$NOTES")")
[ -n "$RELURL" ] && args+=(-release-url "$RELURL")
relsign manifest "${args[@]}" "${pkgs[@]}"
relsign sign-manifest "$KEY" "$OUT/manifest.json"
relsign verify-manifest "$pub" "$OUT/manifest.json" "$CH" >/dev/null
echo "manifest $CH $ver: $OUT/manifest.json"
