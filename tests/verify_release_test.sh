#!/bin/sh
# scripts/verify-release.sh (install.sh --prebuilt): ein Paket gilt nur mit gültiger Signatur für das richtige Zielgerät;
# ohne Schlüssel bricht es ab statt ungeprüft zu installieren. Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/verify_release_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }

printf 'paket' > "$T/p.tar.gz"
pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
relsign sign "$T/k" "$T/p.tar.gz" v1.1.0 invoke || { echo "FEHLER sign"; exit 1; }
v="$ROOT/scripts/verify-release.sh"

check "gültig: gibt die Version aus" '[ "$(sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null)" = v1.1.0 ]'
check "anderes Zielgerät abgelehnt" '! sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" standin-arm64 2>/dev/null'
check "ohne Schlüssel abgelehnt" '! sh "$v" "" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null'
printf 'Paket' > "$T/p.tar.gz"
check "verändertes Paket abgelehnt" '! sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null'
exit $fail
