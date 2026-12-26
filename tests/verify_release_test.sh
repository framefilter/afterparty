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

mkdir "$T/nogo"; for c in sh dirname python3; do ln -s "$(command -v $c)" "$T/nogo/$c"; done
check "ohne Go: gleiche Prüfung" '[ "$(PATH=$T/nogo sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null)" = v1.1.0 ]'
check "Ed25519: Beispiele aus RFC 8032, veränderte und fremde Unterschriften" 'python3 -I "$ROOT/tests/ed25519_test.py" "$ROOT/scripts/verify-release.py"'
other=$(relsign keygen "$T/k2")
check "fremder Schlüssel abgelehnt" '! sh "$v" "$other" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null'
sed "s/^version: .*/version: v9.9.9/" "$T/p.tar.gz.sig" > "$T/v.sig"
check "veränderte Version abgelehnt" '! sh "$v" "$pub" "$T/p.tar.gz" "$T/v.sig" invoke 2>/dev/null'
{ cat "$T/p.tar.gz.sig"; echo "target: x"; } > "$T/v.sig"
check "zusätzliche Zeile abgelehnt" '! sh "$v" "$pub" "$T/p.tar.gz" "$T/v.sig" invoke 2>/dev/null'
check "gültig: gibt die Version aus" '[ "$(sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null)" = v1.1.0 ]'
check "anderes Zielgerät abgelehnt" '! sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" standin-arm64 2>/dev/null'
check "ohne Schlüssel abgelehnt" '! sh "$v" "" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null'
printf 'Paket' > "$T/p.tar.gz"
check "verändertes Paket abgelehnt" '! sh "$v" "$pub" "$T/p.tar.gz" "$T/p.tar.gz.sig" invoke 2>/dev/null'
exit $fail
