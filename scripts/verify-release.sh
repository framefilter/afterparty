#!/bin/sh
# Prüft ein Release-Paket vor der Installation (install.sh --prebuilt): Signatur (.sig, src/relsign) über Version, Ziel
# und Prüfsumme, und dass es für dieses Zielgerät ist. Ohne Schlüssel oder ohne Python: Abbruch, nie ungeprüft.
#   scripts/verify-release.sh <öffentlicher-schlüssel-base64> <paket> <sig> <ziel>   gibt die signierte Version aus
set -eu
pub=$1 pkg=$2 sig=$3 target=$4
[ -n "$pub" ] || { echo "no release key (docs/release-key.pub)" >&2; exit 1; }
command -v python3 >/dev/null || { echo "python3 is missing" >&2; exit 1; }
root=$(cd "$(dirname "$0")/.." && pwd)
out=$(python3 -I "$root/scripts/verify-release.py" "$pub" "$pkg" "$sig") || exit 1
version=${out% *} got=${out#* }
[ "$got" = "$target" ] || { echo "package for $got, not $target" >&2; exit 1; }
echo "$version"
