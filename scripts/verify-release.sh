#!/bin/sh
# Prüft ein Release-Paket vor der Installation (install.sh --prebuilt): Signatur (.sig, src/relsign) über Version, Ziel
# und Prüfsumme, und dass es für dieses Zielgerät ist. Ohne Schlüssel oder ohne Go: Abbruch, nie ungeprüft.
#   scripts/verify-release.sh <öffentlicher-schlüssel-base64> <paket> <sig> <ziel>   gibt die signierte Version aus
set -eu
pub=$1 pkg=$2 sig=$3 target=$4
root=$(cd "$(dirname "$0")/.." && pwd)
out=$(cd "$root/src/relsign" && go run . verify "$pub" "$pkg" "$sig") || exit 1
version=${out% *} got=${out#* }
echo "$version"
