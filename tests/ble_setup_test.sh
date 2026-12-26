#!/bin/sh
# device/afterparty/services/blesetup.sh: wartet ohne eigenes Programm auf das Einrichtungsnetz des Lautsprechers, startet
# dann "afterpartyd -ble-setup", danach wartet er wieder. Beim Beenden endet auch das Programm (es stellt den Funk zurück).
#   sh tests/ble_setup_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); P=; trap '[ -z "$P" ] || kill $P 2>/dev/null; rm -rf "$T"' EXIT
mkdir -p "$T/d/bin"; fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
until_ok(){ i=0; while ! eval "$1" && [ $i -lt 50 ]; do sleep 0.1; i=$((i + 1)); done; eval "$1"; }
cat > "$T/d/bin/afterpartyd" <<X
#!/bin/sh
echo "\$*" >> "$T/calls"
trap 'echo end >> "$T/ended"; exit 0' TERM
[ -e "$T/stay" ] || exit \$(cat "$T/code" 2>/dev/null || echo 0)
while :; do sleep 0.1; done
X
chmod 755 "$T/d/bin/afterpartyd"
home='Iface\tDestination\tGateway\nwlan0\t00000000\t0102000A\nwlan0\t0002000A\t00000000\n'
printf "$home" > "$T/route"
AFTERPARTY_DIR=$T/d ROUTES=$T/route BLE_WAIT=0.1 sh "$ROOT/device/afterparty/services/blesetup.sh" & P=$!
sleep 1
check "im WLAN: Programm läuft nicht" '[ ! -e "$T/calls" ] && kill -0 $P'
touch "$T/stay"; printf 'Iface\tDestination\tGateway\nwlan0\t002BA8C0\t00000000\n' > "$T/route"
check "Einrichtungsnetz offen: Programm startet" 'until_ok "[ -e $T/calls ]" && [ "$(cat "$T/calls")" = -ble-setup ]'
kill $P; check "beendet: auch das Programm endet sauber" 'until_ok "[ -e $T/ended ]"'
check "der Dienst endet" 'until_ok "! kill -0 $P 2>/dev/null"'; P=
rm -f "$T/stay" "$T/calls"
AFTERPARTY_DIR=$T/d ROUTES=$T/route BLE_WAIT=0.1 sh "$ROOT/device/afterparty/services/blesetup.sh" & P=$!
check "nach dem Ende des Programms wartet der Dienst weiter und startet es wieder" 'until_ok "[ \$(wc -l < $T/calls 2>/dev/null || echo 0) -ge 2 ]" && kill -0 $P'
kill $P; until_ok "! kill -0 $P 2>/dev/null"; rm -f "$T/calls"
# Beigetreten (3): Das Einrichtungsnetz steht noch kurz; erst wenn es weg war und wiederkommt, geht es von vorn los.
echo 3 > "$T/code"
AFTERPARTY_DIR=$T/d ROUTES=$T/route BLE_WAIT=0.1 sh "$ROOT/device/afterparty/services/blesetup.sh" & P=$!
until_ok "[ -e $T/calls ]"; sleep 1
check "beigetreten: nicht noch einmal, solange das Einrichtungsnetz steht" '[ "$(wc -l < "$T/calls")" = 1 ] && kill -0 $P'
printf "$home" > "$T/route"; sleep 0.5; printf 'Iface\tDestination\tGateway\nwlan0\t002BA8C0\t00000000\n' > "$T/route"
check "Einrichtungsnetz neu: wieder" 'until_ok "[ \$(wc -l < $T/calls) = 2 ]"'
kill $P; until_ok "! kill -0 $P 2>/dev/null"; rm -f "$T/calls"
# fremdes Netz mit demselben Bereich (4): einmal sagen, nicht alle 10 s
echo 4 > "$T/code"
AFTERPARTY_DIR=$T/d ROUTES=$T/route BLE_WAIT=0.1 sh "$ROOT/device/afterparty/services/blesetup.sh" > "$T/log" & P=$!
until_ok "[ \$(wc -l < $T/calls 2>/dev/null || echo 0) -ge 3 ]" 2>/dev/null
check "nicht das eigene Einrichtungsnetz: eine Zeile im Protokoll" '[ "$(grep -c "not the speaker" "$T/log")" = 1 ]'
exit $fail
