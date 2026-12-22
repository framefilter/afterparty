#!/bin/sh
# Update aus einer Datei bis zum Rückfall, ohne Gerät: das echte afterpartyd (-update-file) packt nur Geänderte aus,
# das echte apply-update.sh setzt sie in Kraft und nimmt sie zurück. Danach ist der Stand Byte für Byte der alte.
# Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/update_rollback_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }
(cd "$ROOT/src/afterpartyd" && go build -o "$T/afterpartyd" .) || { echo "FEHLER Bau"; exit 1; }
D=$T/d R=$T/r
mkdir -p "$D/bin" "$D/services" "$R" "$T/pkg/bin" "$T/pkg/services"
# installierter Stand v1.0.0
echo gleich > "$D/bin/gleich"; echo alt > "$D/bin/anders"; echo weg > "$D/services/alt.sh"; echo v1.0.0 > "$D/VERSION"
cp "$ROOT/device/afterparty/apply-update.sh" "$D/apply-update.sh"
printf '#!/bin/sh\nexit 0\n' > "$D/boot.sh"; : > "$D/hook.log"
pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
printf 'TARGET="generic"\nUPDATE_PUBKEY="%s"\n' "$pub" > "$D/config"
state(){ (cd "$D" && find . -type f ! -name hook.log ! -name update-rolledback ! -name update-heldback ! -path "./.prev/*" | sort | xargs sha256sum); }
state > "$T/before"
# Paket v1.1.0: eine Datei gleich, eine geändert, eine neu, eine entfällt
arch=$(case $(uname -m) in x86_64) echo amd64 ;; aarch64) echo arm64 ;; *) echo armv7 ;; esac)
echo gleich > "$T/pkg/bin/gleich"; echo neu > "$T/pkg/bin/anders"; echo frisch > "$T/pkg/bin/hinzu"
echo v1.1.0 > "$T/pkg/VERSION"; echo services/alt.sh > "$T/pkg/.remove"
cp "$ROOT/device/afterparty/apply-update.sh" "$T/pkg/apply-update.sh"
P=$T/afterparty-v1.1.0-generic-$arch.tar.gz
tar -C "$T/pkg" --owner=0 --group=0 -czf "$P" .
relsign sign "$T/k" "$P" v1.1.0 "generic-$arch" || { echo "FEHLER sign"; exit 1; }

AFTERPARTY_DIR=$D AFTERPARTY_RUN=$R "$T/afterpartyd" -config "$D/config" -update-file "$P" > "$T/out" 2>&1
rc=$?
# bis apply-update.sh ganz fertig ist (Neustart der Dienste eingeschlossen): erst dann gibt es die Sperre frei
i=0; while [ $i -lt 100 ] && { ! grep -q "applied" "$D/hook.log" 2>/dev/null || [ -e "$R/afterparty-update.lock" ]; }; do sleep 0.1; i=$((i + 1)); done
check "Update angenommen und in Kraft" '[ $rc = 0 ] && [ "$(cat "$D/VERSION")" = v1.1.0 ] && [ "$(cat "$D/bin/anders")" = neu ] && [ "$(cat "$D/bin/hinzu")" = frisch ] && [ ! -e "$D/services/alt.sh" ]'
check "nur Geänderte ausgepackt (4: VERSION, .remove, geänderte, neue)" '[ ! -e "$D/.prev/bin/gleich" ] && [ "$(cat "$D/.prev/bin/anders")" = alt ] && grep -q "Update: 4 files" "$T/out"'
check "unter Beobachtung" '[ -e "$D/update-pending" ]'
AFTERPARTY_DIR=$D AFTERPARTY_RUN=$R sh "$D/apply-update.sh" rollback Test >/dev/null 2>&1
state > "$T/after"
check "Rückfall: Stand Byte für Byte wie vorher" 'diff "$T/before" "$T/after" >/dev/null'
check "Rückfall vermerkt, Beobachtung beendet" 'grep -q Test "$D/update-rolledback" && [ "$(cat "$D/update-heldback")" = v1.1.0 ] && [ ! -e "$D/update-pending" ] && [ ! -e "$D/.prev" ]'
[ "$fail" = 0 ] || { cat "$T/out"; cat "$D/hook.log"; }
exit $fail
