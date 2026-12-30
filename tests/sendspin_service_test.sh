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
    printf '#!/bin/sh\necho %s > "%s/ran"; echo "$HOME" > "%s/home"; echo "$ALSA_CONFIG" > "%s/alsa"\necho "${SENDSPIN_PLAYER_VOLUME_FILE:-}" > "%s/volfile"; echo "${SENDSPIN_PLAYER_EXTERNAL_VOLUME:-} ${SENDSPIN_PLAYER_CONTROL_SOCKET:-}" > "%s/ext"\nfor a; do echo "$a"; done > "%s/args"\n' \
      "$p" "$T/out" "$T/out" "$T/out" "$T/out" "$T/out" "$T/out" > "$T/d/bin/$p"
  done
  # afterpartyd -run-as <uid> <programm>: Aufruf merken, Programm starten (Rechte abgeben kann der Test nicht)
  # -on-wifi <programm>: ohne WLAN ($T/nowifi) startet nichts
  printf '#!/bin/sh\n[ "$1" != -read-state ] || exec cat "$3"\nif [ "$1" = -on-wifi ]; then echo x >> "%s/waited"; [ ! -e "%s/nowifi" ] || exit 0; shift; exec "$@"; fi\necho "$*" > "%s/runas"\nshift 2\nexec "$@"\n' "$T/out" "$T" "$T/out" > "$T/d/bin/afterpartyd"
  # chown nur für die FIFO von alsa-quiet nachgebildet (ein Test ohne root kann keinen anderen Besitzer setzen)
  printf '#!/bin/sh\ncase "$2" in /proc/*/fd/*) echo "$*" > "%s/fifo-chown"; exit 0 ;; esac\nexec %s "$@"\n' "$T/out" "$(command -v chown)" > "$T/d/bin/chown"
  rm -rf "$T/ss"
  printf '#!/bin/sh\necho "$*" >> "%s/sleep"\n' "$T/out" > "$T/d/bin/sleep"
  chmod 755 "$T/d/bin/"*
  cp "$ROOT/device/afterparty/bin/alsa-quiet" "$ROOT/device/afterparty/bin/chain-copy" "$ROOT/device/afterparty/bin/player-user" "$T/d/bin/"
  : > "$T/d/config"
}
run(){ AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r AFTERPARTY_SENDSPIN_HOME=$T/ss sh "$ROOT/device/afterparty/services/sendspin.sh"; }
ran(){ cat "$T/out/ran" 2>/dev/null; }
arg(){ grep -qx -- "$1" "$T/out/args"; }

# Ohne WLAN startet kein Player: sendspin-go suchte sonst ohne Pause nach einem Server und lastete den Lautsprecher aus
touch "$T/nowifi"
for s in '' 'SENDSPIN_SERVER="ma.local:8927"'; do
  setup; echo "$s" > "$T/d/config"; run
  check "ohne WLAN: kein Player (${s:-Suche})" '[ -e "$T/out/waited" ] && [ ! -e "$T/out/ran" ]'
done
rm "$T/nowifi"

setup
echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"
run
check "neu installiert: sendspin-cli" '[ "$(ran)" = sendspin-cli ]'
check "eigene Schlüssel in sendspin-cli/" '[ "$(cat "$T/out/home")" = "$T/d/sendspin-cli" ] && [ -d "$T/d/sendspin-cli" ]'
check "Server fest mit -s" 'arg -s && arg ma.local:8927'
setup; echo 'SENDSPIN_SERVER="a b * -x"' > "$T/d/config"; run
check "server setting stays one argument" 'grep -qxF -- "a b * -x" "$T/out/args"'
setup; echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"; run
check "Protokoll über -f: kein Kopplungs-Token, Filter von alsa-quiet bleibt" 'arg -f && arg /proc/self/fd/2'
check "Gerät freigeben, Gastzugang" 'arg --release-device && arg --allow-unpaired'
check "Steuer-Socket für den Pairing-Token (afterpartyd), nur für root" '! arg --no-control && arg --control-socket && arg "$T/r/sendspin-cli/control.sock" && [ "$(stat -c %a "$T/r/sendspin-cli")" = 700 ]'
check "nicht auf Stufe debug" '! arg debug'
check "keine Vermerk-Datei" '[ ! -e "$T/d/sendspin.client" ]'

check "Vorgabe: als root wie bisher" '[ ! -e "$T/out/runas" ]'

# SENDSPIN_UID: sendspin-cli ohne root; Schlüssel und Kopplungen einmal aus $D/sendspin-cli übernommen (in ein
# Verzeichnis nur für root, darin eines des Benutzers), Tonkette als lesbare Kopie ohne Pfade in $D (nur für root
# zugänglich), Steuer-Socket in einem Verzeichnis, das root gehört (der Benutzer darf dort nur seinen Socket anlegen)
uidcfg(){ printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_UID="10952"\n' > "$T/d/config"; }
setup
mkdir -p "$T/d/sendspin-cli" "$T/d/lib/ladspa"; echo schluessel > "$T/d/sendspin-cli/state.json"; : > "$T/d/lib/ladspa/afterparty-eq.so"
printf 'path "%s/lib/ladspa"\n<%s/output.conf>\n' "$T/d" "$T/d" > "$T/d/asound-music.conf"; : > "$T/d/output.conf"
uidcfg; run 2>/dev/null
check "SENDSPIN_UID: über afterpartyd -run-as, Programm außerhalb von \$D (nur root)" '[ "$(cut -d" " -f1-3 "$T/out/runas")" = "-run-as 10952 $T/r/afterparty-players/sendspin/bin/sendspin-cli" ] && [ "$(ran)" = sendspin-cli ]'
check "SENDSPIN_UID: FIFO von alsa-quiet gehört dem Benutzer (sonst scheitert -f /proc/self/fd/2)" 'grep -q "^10952 /proc/[0-9]*/fd/3$" "$T/out/fifo-chown"'
check "Schlüssel übernommen: root-Verzeichnis (711), darin das des Benutzers (700)" '[ "$(cat "$T/out/home")" = "$T/ss/home" ] && [ "$(cat "$T/ss/home/state.json")" = schluessel ] && [ "$(stat -c %a "$T/ss")" = 711 ] && [ "$(stat -c %a "$T/ss/home")" = 700 ]'
check "Tonkette lesbar, ohne Pfade in \$D" 'a=$(cat "$T/out/alsa"); [ "$a" != "$T/d/asound-music.conf" ] && [ -f "$a" ] && ! grep -q "$T/d/" "$a" && [ -f "$(dirname "$a")/lib/ladspa/afterparty-eq.so" ]'
check "Steuer-Verzeichnis gehört root, nur Socket anlegen (1730)" '[ "$(stat -c "%u %a" "$T/r/sendspin-cli")" = "$(id -u) 1730" ]'
echo neu > "$T/ss/home/state.json"; run 2>/dev/null
check "zweiter Start: Schlüssel des Benutzers bleiben" '[ "$(cat "$T/ss/home/state.json")" = neu ]'
rm -rf "$T/ss"; mkdir -p "$T/elsewhere"; ln -s "$T/elsewhere" "$T/ss"; run 2>/dev/null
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
# The target's own number when the setting is empty; "root" and sound to a Bluetooth speaker: root. The keys go along
export AFTERPARTY_SENDSPIN_UID=10952
K=.local/state/sendspin-cli
setup; echo 'SENDSPIN_SERVER="ma.local:8927"' > "$T/d/config"; run 2>/dev/null
check "empty setting: the target's own user" 'grep -q "^-run-as 10952 .*/bin/sendspin-cli" "$T/out/runas" && [ "$(cat "$T/out/home")" = "$T/ss/home" ]'
mkdir -p "$T/ss/home/$K"; echo key1 > "$T/ss/home/$K/state"; rm -f "$T/out/runas"
echo '    type bluealsa' > "$T/d/output.conf"; run 2>/dev/null
check "to a Bluetooth speaker: as root, same keys" '! grep -q "bin/sendspin-cli" "$T/out/runas" && [ "$(cat "$T/out/home")" = "$T/d/sendspin-cli" ] && [ "$(cat "$T/d/sendspin-cli/$K/state")" = key1 ]'
echo key2 > "$T/d/sendspin-cli/$K/state"; run 2>/dev/null
check "second start as root: its own newer keys stay" '[ "$(cat "$T/d/sendspin-cli/$K/state")" = key2 ]'
: > "$T/d/output.conf"; run 2>/dev/null
check "back without root: with the newer keys" '[ "$(cat "$T/out/home")" = "$T/ss/home" ] && [ "$(cat "$T/ss/home/$K/state")" = key2 ]'
echo key3 > "$T/ss/home/$K/state"; run 2>/dev/null
check "next start without root: the user's own newer keys" '[ "$(cat "$T/ss/home/$K/state")" = key3 ] && [ "$(cat "$T/d/sendspin-cli/$K/state")" = key3 ]'
# an older version played as root and knows nothing of .synced
echo key4 > "$T/d/sendspin-cli/$K/state"; run 2>/dev/null
check "after going back and updating again: the pairing made in between stays" '[ "$(cat "$T/ss/home/$K/state")" = key4 ] && [ "$(cat "$T/d/sendspin-cli/$K/state")" = key4 ]'
for bad in empty missing; do
  if [ $bad = empty ]; then : > "$T/ss/home/$K/state"; else rm "$T/ss/home/$K/state"; fi; run 2>/dev/null
  check "the user's file is $bad (power loss): the keys come from the copy" '[ "$(cat "$T/ss/home/$K/state")" = key4 ] && [ "$(cat "$T/d/sendspin-cli/$K/state")" = key4 ]'
done
# without .synced: a number set by hand means the user played last, an empty setting means root did
rm "$T/ss/.synced"; echo user > "$T/ss/home/$K/state"; run 2>/dev/null
check "first start, setting empty: root's keys" '[ "$(cat "$T/ss/home/$K/state")" = key4 ]'
rm "$T/ss/.synced"; echo user > "$T/ss/home/$K/state"; echo 'SENDSPIN_UID="10952"' >> "$T/d/config"; run 2>/dev/null
check "first start, number set by hand: the user's keys" '[ "$(cat "$T/ss/home/$K/state")" = user ] && [ "$(cat "$T/d/sendspin-cli/$K/state")" = user ]'
setup; printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_UID="root"\n' > "$T/d/config"; run
check "SENDSPIN_UID=root: as root" '[ ! -e "$T/out/runas" ] && [ "$(cat "$T/out/home")" = "$T/d/sendspin-cli" ]'
setup; mkdir -p "$T/d/sendspin/.config/sendspin"; echo 'client_id: old' > "$T/d/sendspin/.config/sendspin/player.yaml"; run 2>/dev/null
check "sendspin-go: without root as well, its folder goes along" 'grep -q "^-run-as 10952 $T/r/afterparty-players/sendspin/bin/sendspin-player" "$T/out/runas" && [ "$(cat "$T/out/home")" = "$T/ss/go" ] && grep -q old "$T/ss/go/.config/sendspin/player.yaml" && ! arg --client-id'
check "sendspin-go: control folder belongs to root" '[ "$(stat -c "%u %a" "$T/r/sendspin-player")" = "$(id -u) 1730" ]'
unset AFTERPARTY_SENDSPIN_UID
setup
printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_UID="0; rm -rf /"\n' > "$T/d/config"
run
check "ungültige Nummer: als root wie bisher" '[ ! -e "$T/out/runas" ] && [ "$(ran)" = sendspin-cli ]'

# Vorgabe: die Lautstärke des Geräts (afterpartyd gleicht ab), der Player mit voller Verstärkung;
# SENDSPIN_VOLUME="own": eine eigene Verstärkung im Player
check "Vorgabe: Lautstärke des Geräts" 'arg --external-volume'
setup
printf 'SENDSPIN_SERVER="ma.local:8927"\nSENDSPIN_VOLUME="own"\n' > "$T/d/config"
run
check "SENDSPIN_VOLUME=own: eigene Verstärkung" '! arg --external-volume'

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
# Kennung: immer die Adresse des WLANs. Selbst nähme sendspin-go die der ersten aktiven Schnittstelle, beim Einrichten die
# des Einrichtungsnetzes (p2p0), nach dem Neustart eine andere: Music Assistant behielte einen toten zweiten Player
WIFI_IFACE=lo; export WIFI_IFACE; run
check "sendspin-go: Kennung ist die Adresse des WLANs" 'arg --client-id && arg "$(cat /sys/class/net/lo/address)"'
mkdir -p "$T/d/sendspin/.config/sendspin"; echo 'client_id: 0b1f-alt' > "$T/d/sendspin/.config/sendspin/player.yaml"; run
check "sendspin-go: gespeicherte Kennung bleibt" '[ "$(ran)" = sendspin-player ] && ! arg --client-id'
rm -r "$T/d/sendspin/.config"
WIFI_IFACE=nicht-da; run; unset WIFI_IFACE
check "ohne lesbare Adresse: Start ohne Kennung" '[ "$(ran)" = sendspin-player ] && ! arg --client-id && ! arg ""'
# Lautstärke über einen Neustart merken; als Umgebungsvariable, ältere Player übergehen sie
check "sendspin-go: Lautstärke im eigenen Verzeichnis gemerkt" '[ "$(cat "$T/out/volfile")" = "$T/d/sendspin/volume" ]'
check "sendspin-go: Lautstärke des Geräts, Steuer-Socket nur für root" '[ "$(cat "$T/out/ext")" = "true $T/r/sendspin-player/control.sock" ] && [ "$(stat -c %a "$T/r/sendspin-player")" = 700 ]'
: > "$T/r/sendspin-player/control.sock"; echo 'SENDSPIN_VOLUME="own"' >> "$T/d/config"; run
check "sendspin-go mit SENDSPIN_VOLUME=own: eigene Verstärkung, alter Socket weg" '[ "$(cat "$T/out/ext")" = " $T/r/sendspin-player/control.sock" ] && [ ! -e "$T/r/sendspin-player/control.sock" ]'
# Standardgerät ohne eigene Wandlerstufe (plug): jede weitere macht das Öffnen etwa achtmal so langsam, Sendspin
# verlor so die ersten Sekunden Musik
check "Tonkette: Standardgerät reicht nur durch" 'sed -n "/^pcm.!default {/,/^}/p" "$ROOT/device/afterparty/asound-music.conf" | grep -qx "    type empty"'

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
