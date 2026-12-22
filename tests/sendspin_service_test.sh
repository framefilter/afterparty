#!/bin/sh
# device/afterparty/services/sendspin.sh: Sendspin-Player sendspin-cli (sendspin-cpp), sendspin-go nur noch auf Wunsch
# (SENDSPIN_CLIENT="go"), ohne festen Server (nur sendspin-go sucht per mDNS) oder wenn sendspin-cli fehlt. Ein
# Wechsel des Players wartet nicht: Music Assistant macht aus der neuen Kennung so oder so einen zweiten Player
# (FORK_NOTES.md, Zusammenführen von Hand), Warten hielte nur den Ton auf.
# Das Kopplungs-Token von sendspin-cli darf nie im Protokoll landen.
#   sh tests/sendspin_service_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }

# setup: frisches Installationsverzeichnis mit nachgebildeten Playern und sleep
setup(){
  rm -rf "$T/d" "$T/out"; mkdir -p "$T/d/bin" "$T/out"
  for p in sendspin-cli sendspin-player; do
  done
  # chown nur für die FIFO von alsa-quiet nachgebildet (ein Test ohne root kann keinen anderen Besitzer setzen)
  printf '#!/bin/sh\necho "$*" >> "%s/sleep"\n' "$T/out" > "$T/d/bin/sleep"
  chmod 755 "$T/d/bin/"*
  : > "$T/d/config"
}
ran(){ cat "$T/out/ran" 2>/dev/null; }
arg(){ grep -qx -- "$1" "$T/out/args"; }

setup
echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"
run
check "neu installiert: sendspin-cli" '[ "$(ran)" = sendspin-cli ]'
check "eigene Schlüssel in sendspin-cli/" '[ "$(cat "$T/out/home")" = "$T/d/sendspin-cli" ] && [ -d "$T/d/sendspin-cli" ]'
check "Server fest mit -s" 'arg -s && arg ma.local:8927'
check "Protokoll über -f: kein Kopplungs-Token, Filter von alsa-quiet bleibt" 'arg -f && arg /proc/self/fd/2'
check "Gerät freigeben, Gastzugang" 'arg --release-device && arg --allow-unpaired'
check "Steuer-Socket für den Pairing-Token (afterpartyd), nur für root" '! arg --no-control && arg --control-socket && arg "$T/r/sendspin-cli/control.sock" && [ "$(stat -c %a "$T/r/sendspin-cli")" = 700 ]'
check "nicht auf Stufe debug" '! arg debug'
check "keine Vermerk-Datei" '[ ! -e "$T/d/sendspin.client" ]'

# SENDSPIN_UID: sendspin-cli ohne root; Schlüssel und Kopplungen einmal aus $D/sendspin-cli übernommen (in ein
# Verzeichnis nur für root, darin eines des Benutzers), Tonkette als lesbare Kopie ohne Pfade in $D (nur für root
# zugänglich), Steuer-Socket in einem Verzeichnis, das root gehört (der Benutzer darf dort nur seinen Socket anlegen)
uidcfg(){ printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_UID="10952"\n' > "$T/d/config"; }
uidcfg; run 2>/dev/null
check "Schlüssel übernommen: root-Verzeichnis (711), darin das des Benutzers (700)" '[ "$(cat "$T/out/home")" = "$T/ss/home" ] && [ "$(cat "$T/ss/home/state.json")" = schluessel ] && [ "$(stat -c %a "$T/ss")" = 711 ] && [ "$(stat -c %a "$T/ss/home")" = 700 ]'
check "Steuer-Verzeichnis gehört root, nur Socket anlegen (1730)" '[ "$(stat -c "%u %a" "$T/r/sendspin-cli")" = "$(id -u) 1730" ]'
echo neu > "$T/ss/home/state.json"; run 2>/dev/null
check "zweiter Start: Schlüssel des Benutzers bleiben" '[ "$(cat "$T/ss/home/state.json")" = neu ]'
check "untergeschobener Verweis statt Verzeichnis: nicht benutzt" '[ ! -L "$T/ss" ] && [ "$(cat "$T/ss/home/state.json")" = schluessel ] && [ -z "$(ls "$T/elsewhere")" ]'
# Steuer-Verzeichnis: nie wiederverwendet, wenn es nicht genau so ist, wie root es anlegt; nie hinein gelöscht
rm -rf "$T/r/sendspin-cli"; mkdir -p "$T/r/sendspin-cli/sub"; chmod 777 "$T/r/sendspin-cli"; : > "$T/r/sendspin-cli/sub/keep"
run 2>/dev/null
check "Steuer-Verzeichnis mit anderen Rechten: beiseite, neu, nichts gelöscht" '[ "$(stat -c %a "$T/r/sendspin-cli")" = 1730 ] && [ ! -e "$T/r/sendspin-cli/sub" ] && ls "$T"/r/sendspin-cli.stale-*/sub/keep >/dev/null 2>&1'
rm -rf "$T/r/sendspin-cli" "$T"/r/sendspin-cli.stale-*; mkdir -p "$T/target"; : > "$T/target/keep"; ln -s "$T/target" "$T/r/sendspin-cli"
run 2>/dev/null
check "Steuer-Verzeichnis als Verweis: nicht benutzt, Ziel unberührt" '[ ! -L "$T/r/sendspin-cli" ] && [ -d "$T/r/sendspin-cli" ] && [ -e "$T/target/keep" ] && [ "$(stat -c %a "$T/target")" != 1730 ]'
# vom Benutzer angelegt (Besitzer 10952, hier über ein nachgebildetes stat)
printf '#!/bin/sh\nfor a; do l=$a; done\n[ "$l" = "%s" ] && { echo "10952 1730"; exit 0; }\nexec /usr/bin/stat "$@"\n' "$T/r/sendspin-cli" > "$T/d/bin/stat"; chmod 755 "$T/d/bin/stat"
: > "$T/r/sendspin-cli/marker"; run 2>/dev/null; rm -f "$T/d/bin/stat"
check "Steuer-Verzeichnis des Benutzers: beiseite, neu" '[ ! -e "$T/r/sendspin-cli/marker" ] && ls "$T"/r/sendspin-cli.stale-*/marker >/dev/null 2>&1'
mkdir -p "$T/r/sendspin-cli/control.sock/x"; run 2>/dev/null
check "Socket-Name als Verzeichnis: beiseite" '[ ! -e "$T/r/sendspin-cli/control.sock" ]'
# zurück zu root: das Verzeichnis des Benutzers wird nicht weiter benutzt
setup; printf 'SENDSPIN_SERVER="ma.local:8927"\n' > "$T/d/config"; run
check "ohne SENDSPIN_UID: Steuer-Verzeichnis neu, nur root (700)" '[ "$(stat -c "%u %a" "$T/r/sendspin-cli")" = "$(id -u) 700" ] && [ ! -e "$T/out/runas" ]'
# SENDSPIN_VOLUME="speaker": Lautstärke des Geräts (afterpartyd gleicht ab), sendspin-cli mit voller Verstärkung;
# ohne die Einstellung wie bisher eine eigene Verstärkung
check "Vorgabe: eigene Verstärkung" '! arg --external-volume'
setup
printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_VOLUME="speaker"\n' > "$T/d/config"
run
check "SENDSPIN_VOLUME=speaker: --external-volume" 'arg --external-volume'

# Gastzugang (Server ohne Kopplung) abschaltbar: SENDSPIN_UNPAIRED="off" lässt nur gekoppelte Server spielen
setup
printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_UNPAIRED="off"\n' > "$T/d/config"
run
check "SENDSPIN_UNPAIRED=off: kein Gastzugang" 'arg --release-device && ! arg --allow-unpaired'

setup
echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"
mkdir -p "$T/d/sendspin"   # sendspin-go lief hier schon (HOME des alten Dienstes)
run
check "Wechsel von sendspin-go: sofort, ohne Warten" '[ ! -e "$T/out/sleep" ] && [ "$(ran)" = sendspin-cli ]'

printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_CLIENT="go"\n' > "$T/d/config"
rm -f "$T/out/sleep"; run
check "SENDSPIN_CLIENT=go: zurück zu sendspin-go" '[ "$(ran)" = sendspin-player ] && [ "$(cat "$T/out/home")" = "$T/d/sendspin" ]'
check "sendspin-go wie bisher (48 kHz/24 bit)" 'arg --daemon && arg --max-sample-rate && arg 48000 && arg --max-bit-depth'
check "Wechsel zurück: sofort" '[ ! -e "$T/out/sleep" ]'

setup
echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"
rm -f "$T/d/bin/sendspin-cli"
run
check "ohne sendspin-cli: sendspin-go" '[ "$(ran)" = sendspin-player ]'

setup
run
check "ohne SENDSPIN_SERVER: sendspin-go (sucht per mDNS, sendspin-cli ist ohne gebaut)" '[ "$(ran)" = sendspin-player ] && ! arg --server'
# Ein Pairing-Token, den ein Player ausgibt (ältere Fassung ohne -f, sendspin-go, Fehlermeldung), landet weder über
# die Standard- noch über die Fehlerausgabe im Protokoll des Dienstes ($D/log/sendspin.log, vom Hook umgeleitet)
for c in sendspin-cli sendspin-player; do
  setup
  [ $c = sendspin-player ] && printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_CLIENT="go"\n' > "$T/d/config" \
    || echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"
  printf '#!/bin/sh\necho "I cli: token SP:0ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGH"\necho "E: SP:1ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGH" >&2\necho "SP:09ZX8100ABCDEFGHIJ8899KLMNOPQRSTUVWXYZ01"\necho weiter\n' > "$T/d/bin/$c"
  run > "$T/log" 2>&1; sleep 0.3
  check "$c: kein Pairing-Token im Protokoll" '! grep -q "SP:[0-9A-Za-z]\{32,\}" "$T/log" && grep -q weiter "$T/log"'
done

exit $fail
