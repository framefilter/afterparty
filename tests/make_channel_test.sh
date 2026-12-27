#!/bin/sh
# tools/make-channel.sh: Kanal-Manifest aus signierten Paketen, signiert; der Kanal geht nur vorwärts, und Pakete mit
# der neuen Kopfzeile kommen nur in einen Kanal, der schon bei Release 6 (der Brücke) oder neuer steht.
# Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/make_channel_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }
m="$ROOT/tools/make-channel.sh" s="$ROOT/tools/sign-release.sh"
pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
# sign-release.sh prüft gegen diesen Testschlüssel, nicht gegen den veröffentlichten des Forks
printf '%s\n' "$pub" > "$T/k.pub"; export AFTERPARTY_RELEASE_PUB="$T/k.pub"
relsign keygen "$T/k2" >/dev/null
mkdir -p "$T/a" "$T/b" "$T/c"
# zweites Paket: Name eines Zielgeräts nur für den Test, mit Bindestrich (wie <ziel>-<arch>)
printf 'a' > "$T/a/afterparty-v1.2.0-invoke.tar.gz"; printf 'b' > "$T/a/afterparty-v1.2.0-standin-arm64.tar.gz"
check "ohne Signatur der Pakete abgelehnt" '! bash "$m" --channel stable --base-url https://x/r --key "$T/k" "$T"/a/*.tar.gz >/dev/null 2>&1'
bash "$s" --key "$T/k" "$T"/a/*.tar.gz >/dev/null 2>&1
check "neue Kopfzeile ohne --after oder --new-channel: abgelehnt" '! bash "$m" --channel stable --base-url https://x/r --key "$T/k" "$T"/a/*.tar.gz >/dev/null 2>&1 && [ ! -e "$T/a/manifest.json" ]'
check "Manifest signiert" 'bash "$m" --channel stable --base-url https://x/r --key "$T/k" --new-channel "$T"/a/*.tar.gz >/dev/null 2>&1 &&
  [ "$(relsign verify-manifest "$pub" "$T/a/manifest.json" stable)" = "stable v1.2.0" ]'
check "Adressen der Pakete" 'grep -q "\"url\": \"https://x/r/afterparty-v1.2.0-invoke.tar.gz\"" "$T/a/manifest.json" && grep -q "\"standin-arm64\"" "$T/a/manifest.json"'
check "anderer Kanal: Signatur passt nicht" '! relsign verify-manifest "$pub" "$T/a/manifest.json" beta >/dev/null 2>&1'
printf 'c' > "$T/b/afterparty-v1.2.0-4-gabc1234-invoke.tar.gz"; bash "$s" --key "$T/k" "$T"/b/*.tar.gz >/dev/null 2>&1
bash "$m" --channel beta --base-url https://x/beta --key "$T/k" --new-channel --out "$T/c" "$T"/a/*.tar.gz >/dev/null 2>&1
check "beta vorwärts (v1.2.0 -> v1.2.0-4-g...)" 'bash "$m" --channel beta --base-url https://x/beta --key "$T/k" --after "$T/c/manifest.json" "$T"/b/*.tar.gz >/dev/null 2>&1'
check "beta nicht zurück" '! bash "$m" --channel beta --base-url https://x/beta --key "$T/k" --after "$T/b/manifest.json" --out "$T/c" "$T"/a/*.tar.gz >/dev/null 2>&1'
check "altes Manifest mit anderem Schlüssel: abgelehnt" '! bash "$m" --channel beta --base-url https://x/beta --key "$T/k2" --after "$T/c/manifest.json" --out "$T/b2" "$T"/b/*.tar.gz >/dev/null 2>&1'
# Brücke: ein Kanal vor Release 6 (Lautsprecher dort prüfen nur die alte Kopfzeile) bekommt kein neu signiertes Paket
mkdir -p "$T/d" "$T/e"
printf 'd' > "$T/d/afterparty-v1.0.4-130-gc2fe489-invoke.tar.gz"; bash "$s" --key "$T/k" "$T"/d/*.tar.gz >/dev/null 2>&1
bash "$m" --channel stable --base-url https://x/r --key "$T/k" --new-channel "$T"/d/*.tar.gz >/dev/null 2>&1
check "Kanal vor dem ersten Paket hier: Paket mit neuer Kopfzeile abgelehnt" '! bash "$m" --channel stable --base-url https://x/r --key "$T/k" --after "$T/d/manifest.json" --out "$T/e" "$T"/a/*.tar.gz >/dev/null 2>&1'
printf 'e' > "$T/e/afterparty-v1.0.4-139-gf296131-invoke.tar.gz"; bash "$s" --key "$T/k" "$T"/e/*.tar.gz >/dev/null 2>&1
bash "$m" --channel stable --base-url https://x/r --key "$T/k" --new-channel "$T"/e/*.tar.gz >/dev/null 2>&1
check "Kanal beim ersten Paket hier (Brücke): Paket mit neuer Kopfzeile angenommen" 'bash "$m" --channel stable --base-url https://x/r --key "$T/k" --after "$T/e/manifest.json" --out "$T/f" "$T"/a/*.tar.gz >/dev/null 2>&1'
check "--new-channel und --after zusammen: abgelehnt" '! bash "$m" --channel stable --base-url https://x/r --key "$T/k" --new-channel --after "$T/e/manifest.json" --out "$T/g" "$T"/a/*.tar.gz >/dev/null 2>&1'
check "ohne Schlüssel abgelehnt" '! bash "$m" --channel stable --base-url https://x/r "$T"/a/*.tar.gz >/dev/null 2>&1'
exit $fail
