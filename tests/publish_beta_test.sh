#!/bin/sh
# tools/publish-beta.sh mit einer gh-Attrappe: Reihenfolge Pakete -> Manifest -> alte Pakete weg, nur vorwärts.
# Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/publish_beta_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }
p="$ROOT/tools/publish-beta.sh" s="$ROOT/tools/sign-release.sh"
relsign keygen "$T/k" >/dev/null || { echo "FEHLER keygen"; exit 1; }
# gh-Attrappe: das Release "beta" ist ein Verzeichnis; jeder Aufruf landet in calls
mkdir -p "$T/bin" "$T/rel"
cat > "$T/bin/gh" <<'GH'
#!/bin/sh
echo "$*" >> "$GHT/calls"
case "$1 $2" in
  "release download") [ -f "$GHT/rel/manifest.json" ] || exit 1; while [ $# -gt 0 ]; do [ "$1" = -D ] && d=$2; shift; done
    cp "$GHT/rel/manifest.json" "$GHT/rel/manifest.json.sig" "$d/" ;;
  "release view") [ -f "$GHT/rel/.exists" ] || exit 1
    case "$*" in *assets*) ls "$GHT/rel" ;; esac ;;
  "release create") touch "$GHT/rel/.exists" ;;
  "release upload") shift 2; for a in "$@"; do [ -f "$a" ] && cp "$a" "$GHT/rel/"; done ;;
  "release delete-asset") rm -f "$GHT/rel/$4" ;;
esac
exit 0
GH
chmod +x "$T/bin/gh"
printf 'n' > "$T/notes.md"
mk(){ mkdir -p "$T/$1"; printf '%s' "$1" > "$T/$1/afterparty-$2-invoke.tar.gz"; bash "$s" --key "$T/k" "$T/$1"/*.tar.gz >/dev/null 2>&1; }
run(){ GHT=$T PATH=$T/bin:$PATH bash "$p" --repo o/r --sha abc --base-url https://x/beta --notes "$T/notes.md" --key "$T/k" "$@" >/dev/null 2>&1; }
mk a v1.2.0-3-gaaaaaaa; mk b v1.2.0-5-gbbbbbbb
check "erste Testfassung: Release angelegt, Pakete und Manifest" 'run --upload "$T"/a/*.tar.gz && [ -f "$T/rel/.exists" ] && [ -f "$T/rel/afterparty-v1.2.0-3-gaaaaaaa-invoke.tar.gz.sig" ] &&
  [ "$(relsign verify-manifest "$(relsign pub "$T/k")" "$T/rel/manifest.json" beta)" = "beta v1.2.0-3-gaaaaaaa" ]'
: > "$T/calls"
check "nächste Testfassung: neue Pakete, alte entfernt" 'run --upload "$T"/b/*.tar.gz && [ -f "$T/rel/afterparty-v1.2.0-5-gbbbbbbb-invoke.tar.gz" ] && [ ! -e "$T/rel/afterparty-v1.2.0-3-gaaaaaaa-invoke.tar.gz" ]'
check "Reihenfolge: Pakete vor dem Manifest, Löschen zuletzt" 'awk "/upload.*tar.gz /{p=NR} /upload.*manifest.json /{m=NR} /delete-asset/{d=NR} END{exit !(p && p<m && m<d)}" "$T/calls"'
: > "$T/calls"
run "$T"/a/*.tar.gz; rc=$?
check "ältere Fassung: Rückgabe 3, nichts hochgeladen" '[ $rc = 3 ] && ! grep -q upload "$T/calls" && grep -q "v1.2.0-5-gbbbbbbb" "$T/rel/manifest.json"'
mk c v1.3.0
check "stabile Version: Manifest zeigt auf das Tag, ohne Pakete hochzuladen" 'GHT=$T PATH=$T/bin:$PATH bash "$p" --repo o/r --sha abc --base-url https://x/download/v1.3.0 --notes "$T/notes.md" --key "$T/k" "$T"/c/*.tar.gz >/dev/null 2>&1 &&
  grep -q "https://x/download/v1.3.0/afterparty-v1.3.0-invoke.tar.gz" "$T/rel/manifest.json" && ! ls "$T/rel" | grep -q "^afterparty-"'
# Release beta gibt es, das Manifest lässt sich nicht laden: kein neuer Kanal (sonst ginge es an der Brücke vorbei)
rm -f "$T/rel/manifest.json"; ls "$T/rel" > "$T/before.txt"
check "Manifest nicht ladbar: abgelehnt, nichts hochgeladen" '! GHT=$T PATH=$T/bin:$PATH bash "$p" --repo o/r --sha abc --base-url https://x/download/v1.4.0 --notes "$T/notes.md" --key "$T/k" "$T"/c/*.tar.gz >/dev/null 2>&1 && [ "$(ls "$T/rel")" = "$(cat "$T/before.txt")" ]'
exit $fail
