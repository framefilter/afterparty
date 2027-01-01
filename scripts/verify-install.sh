#!/usr/bin/env bash
# Checks over SSH that Afterparty is fully running / Prüft per SSH, ob Afterparty vollständig läuft.
#   scripts/verify-install.sh [--ip IP] [--key ~/.ssh/id_ed25519.pub]
set -uo pipefail
cd "$(dirname "$0")/.."
. scripts/lib.sh
IP=""; KEY=""
while [ $# -gt 0 ]; do case $1 in --ip) IP=$2; shift 2;; --key) KEY=$2; shift 2;; *) echo "?: $1" >&2; exit 2;; esac; done
[ -n "$IP" ] || ask IP "IP address of the speaker" "IP-Adresse des Lautsprechers"
[ -n "$IP" ] || die "--ip is missing" "--ip fehlt"
[ -n "$KEY" ] || { [ "$INTERACTIVE" = 1 ] && choose_key; }
ID=()
if [ -n "$KEY" ]; then
  if [ -f "${KEY%.pub}" ]; then ID=(-i "${KEY%.pub}" -o IdentitiesOnly=yes); else ID=(-i "$KEY" -o IdentitiesOnly=yes); fi
fi
# ServerAlive: a computer that has left the speaker's setup network would otherwise wait here for many minutes
S(){ ssh -o BatchMode=yes -o ConnectTimeout=8 -o ServerAliveInterval=5 -o ServerAliveCountMax=3 -o UserKnownHostsFile="\"${AFTERPARTY_KNOWN_HOSTS:-$HOME/.ssh/known_hosts}\"" -o StrictHostKeyChecking=accept-new "${ID[@]}" root@"$IP" "$@"; }
fail=0
# im eigenen Einrichtungsnetz des Lautsprechers: noch kein WLAN, vieles startet erst damit
nowifi=0; [ "$IP" != 192.168.43.1 ] || nowifi=1
bad(){ printf '  %sMISSING%s %s\n' "$C_R" "$C_N" "$(t "$1" "${2:-}")"; fail=1; }
S true 2>/dev/null || { bad "SSH access (key) does not work" "SSH-Zugang (Schlüssel) geht nicht"; exit 1; }
ok "SSH with key" "SSH mit Schlüssel"
# every process with its whole command: plain ps on the speaker shows root's only, and not what they were called with
PS='ps -e -o args='
ps=$(S "$PS" 2>/dev/null)
# nur eingeschaltete Dienste prüfen (Kopfzeilen "# group:"/"# process:" der Dienstskripte, Schalter SERVICE_<GRUPPE>)
svc=$(S 'cd /data/afterparty; for s in services/*.sh; do [ -x "$s" ] || continue
  g=$(sed -n "1,12s/^# group: *//p" "$s"); p=$(sed -n "1,12s/^# process: *//p" "$s"); d=$(sed -n "1,12s/^# default: *//p" "$s")
  # zwei mögliche Programme ("# requires: a|b"): jedes davon zählt
  for r in $(sed -n "1,12s/^# requires: *//p" "$s"); do case "|$r|" in *"|$p|"*) p=$r ;; esac; done
  G=$(echo "$g" | tr "a-z-" "A-Z_"); v=$(. ./config 2>/dev/null; eval "echo \${SERVICE_$G:-}")
  [ -z "$v" ] && [ "$g" = airplay ] && v=$(. ./config 2>/dev/null; echo "${AIRPLAY:-}")
  [ "$g" = core ] && v=on; echo "$p ${v:-$d}"; done' 2>/dev/null)
while read -r p state; do
  [ -n "$p" ] || continue
  if [ "$state" = off ]; then info "  --    $p switched off" "  --    $p ausgeschaltet"; continue; fi
  q=$p; [ ${#p} != 15 ] || q="$p[^ ]*"   # the kernel keeps 15 letters of a name (tidal_connect_a); "avahi-daemon: running"
  if echo "$ps" | grep -qE "^([^ ]*/)?($q)([ :]|$)"; then ok "process $p" "Prozess $p"
  elif [ $nowifi = 1 ] && [ "$p" != afterpartyd ]; then info "  --    $p starts once the speaker is on the Wi-Fi" "  --    $p startet, sobald der Lautsprecher im WLAN ist"
  elif [[ $p == *sendspin-cli* ]] && echo "$ps" | grep -q -e "-find-sendspin" -e "/sendspin.sh online"; then   # searching, or the one-time wait after an update
    info "  --    $p starts once Music Assistant is found, after an update up to 4 minutes later" "  --    $p startet, sobald Music Assistant gefunden ist, nach einem Update bis zu 4 Minuten später"
  else bad "process $p is not running" "Prozess $p läuft nicht"; fi
done <<< "$svc"
if [ $nowifi = 1 ]; then
  # it starts up to a minute after everything else, once the setup network is up
  echo "$ps" | grep -q -e '-ble-setup' || info "  ..    waiting for the setup over Bluetooth (up to 2 minutes)" "  ..    warte auf die Einrichtung über Bluetooth (bis zu 2 Minuten)"
  for _ in $(seq "${BLE_TRIES:-18}"); do
    echo "$ps" | grep -q -e '-ble-setup' && break
    sleep "${BLE_PAUSE:-5}"
    new=$(S "$PS" 2>/dev/null) && { ps=$new; continue; }
    S true 2>/dev/null || { bad "the speaker does not answer any more: is this computer still in the Wi-Fi 'HK Invoke_...'? Join it again, then run this check again" \
      "der Lautsprecher antwortet nicht mehr: Ist dieser Rechner noch im WLAN 'HK Invoke_...'? Wieder verbinden, dann noch einmal prüfen"; exit 1; }
  done
  if echo "$ps" | grep -q -e '-ble-setup'; then ok "setup over Bluetooth is waiting" "Einrichtung über Bluetooth wartet"
  # experimental, and there is another way: no reason to call the installation incomplete
  else info "  --    setup over Bluetooth is not running (experimental): use scripts/wifi-setup.sh or the flasher for the Wi-Fi" \
    "  --    Einrichtung über Bluetooth läuft nicht (experimentell): WLAN mit scripts/wifi-setup.sh oder dem Flasher einrichten"; fi
elif S 'cat /run/afterparty-svc-*.state 2>/dev/null | awk "\$1>=3{f=1} END{exit !f}"'; then
  bad "a service keeps failing (see web interface > Settings > Services)" "ein Dienst fällt wiederholt aus (Weboberfläche > Einstellungen > Dienste)"
fi
if echo "$ps" | grep -q "tidal_connect"; then ok "process tidal_connect_application" "Prozess tidal_connect_application"
else info "  --    Tidal Connect not installed/started (optional)" "  --    Tidal Connect nicht installiert/gestartet (optional)"; fi
# Bluetooth: sichtbar ist der Lautsprecher bei BLUETOOTH_PAIRING="button" (Vorgabe) nur nach dem Knopfdruck
read -r btpair btsvc <<< "$(S '. /data/afterparty/config 2>/dev/null; echo "${BLUETOOTH_PAIRING:-button} ${SERVICE_BLUETOOTH:-on}"' 2>/dev/null)"
if [ "${btsvc:-on}" = off ]; then info "  --    Bluetooth switched off" "  --    Bluetooth ausgeschaltet"
else
  hci=$(S 'LD_LIBRARY_PATH=/data/afterparty/bluez/lib /data/afterparty/bluez/bin/hciconfig hci0 2>&1')
  if echo "$hci" | grep -q "UP RUNNING"; then ok "Bluetooth adapter hci0 is up" "Bluetooth-Adapter hci0 oben"; else bad "Bluetooth adapter hci0 is not up" "Bluetooth-Adapter hci0 nicht oben"; fi
  if echo "$hci" | grep -q "ISCAN"; then ok "Bluetooth visible (ready to pair)" "Bluetooth sichtbar (koppelbereit)"
  elif [ "$btpair" = always ]; then bad "Bluetooth not visible" "Bluetooth nicht sichtbar"
  else info "  --    Bluetooth hidden until you press the Bluetooth button (normal)" "  --    Bluetooth unsichtbar bis zum Druck auf den Bluetooth-Knopf (normal)"; fi
fi
if S 'iptables -S AFTERPARTY 2>/dev/null | grep -q -- "--dport 22"'; then ok "firewall chain AFTERPARTY" "Firewall-Kette AFTERPARTY"; else bad "firewall chain AFTERPARTY is missing" "Firewall-Kette AFTERPARTY fehlt"; fi
for so in afterparty-viz-tap.so afterparty-eq.so; do
  if S "test -f /data/afterparty/lib/ladspa/$so"; then ok "LADSPA plugin $so" "LADSPA-Plugin $so"; else bad "LADSPA plugin $so is missing (asound-music.conf needs it: no sound without it)" "LADSPA-Plugin $so fehlt (asound-music.conf braucht es: sonst kein Ton)"; fi
done
if echo "$ps" | grep -q "[a]udio-ui"; then ok "vendor audio-ui" "Hersteller-Dienst audio-ui"; else bad "audio-ui is not running (no volume knob, no web interface volume)" "audio-ui läuft nicht (kein Drehrad, keine Lautstärke in der Weboberfläche)"; fi
if S 'amixer -c 0 sget "Afterparty Music" >/dev/null 2>&1'; then ok 'volume control "Afterparty Music"' 'Lautstärkeregler "Afterparty Music"'; else bad 'volume control "Afterparty Music" is missing' 'Regler "Afterparty Music" fehlt'; fi
if S 'amixer -c 0 sget "Quelle spotify" >/dev/null 2>&1'; then ok 'source controls ("Quelle ...")' 'Quellen-Regler ("Quelle ...")'; else bad 'source controls are missing (afterpartyd creates them at start)' 'Quellen-Regler fehlen (afterpartyd legt sie beim Start an)'; fi
if S 'test -f /dev/shm/afterparty-eq'; then ok "sound settings shared with the plugin" "Klang-Einstellungen für das Plugin"; else bad "/dev/shm/afterparty-eq is missing (afterpartyd writes it)" "/dev/shm/afterparty-eq fehlt (schreibt afterpartyd)"; fi
if S 'test -S /run/afterparty-events.sock'; then ok "event socket for Spotify/AirPlay" "Ereignis-Socket für Spotify/AirPlay"; else bad "/run/afterparty-events.sock is missing" "/run/afterparty-events.sock fehlt"; fi
if S 'ps | grep -q "[a]dbd"'; then bad "adbd is running (port 5555 = root shell without login)" "adbd läuft (Port 5555 = Root-Shell ohne Anmeldung)"; else ok "adbd is off" "adbd aus"; fi
# WEB_UI="off": die Weboberfläche ist mit Absicht aus (install.sh --ha)
read -r webui webport <<< "$(S '. /data/afterparty/config 2>/dev/null; echo "${WEB_UI:-on} ${WEB_PORT:-80}"' 2>/dev/null)"
case ${webport:-} in ''|*[!0-9]*) webport=80 ;; esac
if [ "${webui:-}" = off ]; then webport=""; info "  --    web page switched off" "  --    Weboberfläche ausgeschaltet"; fi
for port in $webport; do
  if (timeout 4 bash -c "echo > /dev/tcp/$IP/$port") 2>/dev/null; then ok "port $port/tcp reachable" "Port $port/tcp erreichbar"
  else bad "port $port/tcp not reachable" "Port $port/tcp nicht erreichbar"; fi
done
[ $nowifi = 0 ] || { [ $fail = 0 ] && info "All good so far; the rest starts on the Wi-Fi." "Soweit alles in Ordnung; der Rest startet im WLAN."; exit $fail; }
# Ports der eingeschalteten Dienste: was die Firewall-Kette erlaubt (RETURN), nicht was sie sperrt; ohne Regeln für
# eine Schnittstelle (Einrichtungs-Zugangspunkt) oder einzelne Absender (FIREWALL_FROM)
for port in $(S 'iptables -S AFTERPARTY 2>/dev/null' | grep -e '-j RETURN' | grep -v -e ' -i ' -e ' -s ' | sed -n 's/.*-p tcp .*--dport \([0-9]*\) .*/\1/p' | sort -u); do
  case $port in 22|53|443|12345) continue ;; esac
  if (timeout 4 bash -c "echo > /dev/tcp/$IP/$port") 2>/dev/null; then ok "port $port/tcp reachable" "Port $port/tcp erreichbar"
  else bad "port $port/tcp not reachable" "Port $port/tcp nicht erreichbar"; fi
done
if [ $fail = 0 ]; then info "All good." "Alles in Ordnung."
else info "There are problems (see above; logs: /data/afterparty/log/ on the speaker)." "Es gibt Probleme (siehe oben; Logs: /data/afterparty/log/ auf dem Lautsprecher)."; fi
exit $fail
