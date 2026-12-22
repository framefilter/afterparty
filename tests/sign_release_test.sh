#!/bin/sh
# tools/sign-release.sh: signiert fertige Pakete aus dist/ nachträglich, mit Version und Zielgerät aus dem Dateinamen
# (so kann der Release-Workflow ohne Schlüssel bauen und der Schlüssel bleiben, wo der Maintainer ihn hat).
# Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/sign_release_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }
v="$ROOT/scripts/verify-release.sh" s="$ROOT/tools/sign-release.sh"

pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
# sign-release.sh prüft gegen diesen Testschlüssel, nicht gegen den veröffentlichten des Forks
printf '%s\n' "$pub" > "$T/k.pub"; export AFTERPARTY_RELEASE_PUB="$T/k.pub"
printf 'a' > "$T/afterparty-v1.2.0-invoke.tar.gz"
# zweites Paket: Name eines Zielgeräts nur für den Test, mit Bindestrich und describe-Version
printf 'b' > "$T/afterparty-v1.2.0-3-gabc1234-standin-arm64.tar.gz"
check "signiert beide Pakete" 'bash "$s" --key "$T/k" "$T"/afterparty-*.tar.gz >/dev/null 2>&1'
check "invoke: Version und Zielgerät aus dem Namen" '[ "$(sh "$v" "$pub" "$T/afterparty-v1.2.0-invoke.tar.gz" "$T/afterparty-v1.2.0-invoke.tar.gz.sig" invoke 2>/dev/null)" = v1.2.0 ]'
g="$T/afterparty-v1.2.0-3-gabc1234-standin-arm64.tar.gz"
check "standin-arm64 mit describe-Version" '[ "$(sh "$v" "$pub" "$g" "$g.sig" standin-arm64 2>/dev/null)" = v1.2.0-3-gabc1234 ]'
printf 'c' > "$T/afterparty-dev-invoke.tar.gz"
check "Name ohne gültige Version abgelehnt" '! bash "$s" --key "$T/k" "$T/afterparty-dev-invoke.tar.gz" >/dev/null 2>&1 && [ ! -e "$T/afterparty-dev-invoke.tar.gz.sig" ]'
check "ohne Schlüssel abgelehnt" '! bash "$s" "$T/afterparty-v1.2.0-invoke.tar.gz" >/dev/null 2>&1'
exit $fail
