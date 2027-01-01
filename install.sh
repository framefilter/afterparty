#!/usr/bin/env bash
# Installs Afterparty on a Harman Kardon Invoke running the StockRoot firmware
# (Barracuda_rooted_libre-11.1842.0) and turns it into a network speaker:
#   AirPlay, UPnP/DLNA, Sendspin (Music Assistant), Cast (emulated), Tidal Connect (optional),
#   Bluetooth (BlueZ, A2DP), SSH with key only, Harman cloud services (Cortana, OTA, ...) off.
#
#   ./install.sh                         interactive: asks and explains every step (default)
#   ./install.sh --non-interactive --ip 192.168.1.50 --key ~/.ssh/id_ed25519.pub [options]
#
# Prerequisite: the speaker is flashed and in your Wi-Fi.
# First install talks to the speaker over adb (port 5555, open on StockRoot) and from then on over SSH;
# running it again updates the speaker (idempotent, only changed files are transferred, the speaker's
# configuration is kept).
#
# Options (all optional in interactive mode: the script asks for what is missing):
#   --ip IP              IP address of the speaker in your Wi-Fi
#   --key FILE           public SSH key (.pub) that may log in as root; the private key must be in your
#                        ssh-agent or next to it
#   --ha / --solo        how the speaker is used: with Home Assistant (its own web page is off, a switch in Home
#                        Assistant turns it on) or on its own (web page on, not offered to Home Assistant). A first
#                        install needs one of them (or asks); an update keeps the speaker's choice without one
#   --config FILE        settings file (template: device/afterparty/config.example); replaces the one on the speaker
#   --web-password PW    password of the web interface (user admin); better: AFTERPARTY_WEB_PASSWORD=PW in the environment
#                        (not visible in the process list). Stored on the speaker only as a salted hash. Without it a
#                        random one is generated on first install and the existing one is kept on updates.
#                        Change it later with scripts/set-web-password.sh.
#   --web-password-file FILE  same, read from the first line of FILE
#   --tidal / --no-tidal install / skip Tidal Connect (proprietary iFi program, see README)
#   --prebuilt [TAG]     use the release package from GitHub instead of building (no Docker needed; without Tidal).
#                        TAG = release tag, default the latest. The package must carry a valid signature for the
#                        update key; without one the install stops. Also used on its own when nothing has
#                        been built here and a release exists.
#   --package FILE       use this release package (FILE.sig next to it) instead of building or downloading; checked
#                        like --prebuilt
#   --update-key FILE    public update key (Base64, one line; '#' comments allowed) that signs the packages this
#                        speaker accepts (UPDATE_PUBKEY, also checked for --prebuilt/--package). Default:
#                        docs/release-key.pub. A fork uses its own key here, so the web interface never installs
#                        packages of another project over it.
#   --esphome-key FILE   encryption key of the ESPHome API (Base64 of 32 bytes, as Home Assistant expects it) to put
#                        on the speaker; without it the speaker creates its own on first use
#   --require-name       refuse a settings file without its own speaker name (DEVICE_NAME empty or "HK Invoke"),
#                        e.g. when several speakers are installed from per-speaker files
#   --settings FILE      settings of the web interface (JSON, see scripts/configure.sh) applied at the end through the
#                        speaker's API; needs the web password (--web-password[-file] or AFTERPARTY_WEB_PASSWORD)
#   --no-reboot          do not reboot at the end (a first installation still restarts once, to start SSH)
#   --dry-run            only show what would be done
#   --non-interactive    never ask: use the options and defaults (aliases: --yes, -y)
#
# Exit: 0 installed and checked; 4 installed, but the check at the end found problems or the speaker did not come back;
# anything else: not installed.
#
# Messages are English or German depending on $LANG (override with AFTERPARTY_LANG=en|de).
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=scripts/lib.sh
. scripts/lib.sh
# shellcheck source=scripts/wait-speaker.sh
. scripts/wait-speaker.sh
# shellcheck source=scripts/release-package.sh
. scripts/release-package.sh

IP=""; KEY=""; CONFIG=""; TIDAL=""; REBOOT=""; DRY=0; RESULT=ok; WEBPASS=${AFTERPARTY_WEB_PASSWORD:-}; PREBUILT=""
PACKAGE=""; UPDKEY=docs/release-key.pub; UPDKEY_SET=0; ESPKEY=""; SETTINGS=""; REQUIRE_NAME=0; USE=""
RELEASES=${AFTERPARTY_RELEASES:-https://api.github.com/repos/framefilter/afterparty/releases}
while [ $# -gt 0 ]; do
  case $1 in
    --ip) IP=$2; shift 2 ;;
    --key) KEY=$2; shift 2 ;;
    --config) CONFIG=$2; shift 2 ;;
    --web-password) WEBPASS=$2; shift 2 ;;
    --web-password-file) WEBPASS=$(head -n 1 "$2"); shift 2 ;;
    --package) PACKAGE=$2; PREBUILT=file; shift 2 ;;
    --update-key) UPDKEY=$2; UPDKEY_SET=1; shift 2 ;;
    --esphome-key) ESPKEY=$2; shift 2 ;;
    --settings) SETTINGS=$2; shift 2 ;;
    --require-name) REQUIRE_NAME=1; shift ;;
    --ha|--solo)
      [ -z "$USE" ] || [ "$USE" = "${1#--}" ] || { echo "--ha and --solo exclude each other" >&2; exit 2; }
      USE=${1#--}; shift ;;
    --tidal) TIDAL=1; shift ;;
    --no-tidal) TIDAL=0; shift ;;
    --prebuilt) PREBUILT=latest; shift; case ${1:-} in v*|[0-9]*) PREBUILT=$1; shift ;; esac ;;
    --no-reboot) REBOOT=0; shift ;;
    --dry-run) DRY=1; shift ;;
    --non-interactive|--yes|-y) INTERACTIVE=0; shift ;;
    -h|--help) sed -n '2,52p' "$0"; exit 0 ;;
    *) echo "unknown option: $1 (see --help)" >&2; exit 2 ;;
  esac
done
run(){ if [ $DRY = 1 ]; then echo "[dry-run] $*"; else "$@"; fi; }
# setcfg FILE KEY VALUE: set one value in a settings file, once
setcfg(){ [ -z "$(tail -c 1 "$1")" ] || echo >> "$1"; sed -i "/^$2=/d" "$1"; printf '%s="%s"\n' "$2" "$3" >> "$1"; }
# value of KEY="value" from a settings text (never executes anything)
cfgval(){ printf '%s\n' "$2" | sed -n "s/^$1=\"\(.*\)\"\$/\1/p" | head -1; }

STAGE=$(mktemp -d)
# AFTERPARTY_KEEP_STAGE=DIR: Stufe zum Ansehen dorthin kopieren (Tests)
trap '[ -z "${AFTERPARTY_KEEP_STAGE:-}" ] || cp -a "$STAGE"/. "$AFTERPARTY_KEEP_STAGE"; rm -rf "$STAGE"' EXIT
# öffentlicher Update-Schlüssel (eine Zeile Base64, Kommentare erlaubt); leer = keiner
pubkey(){ grep -v '^#' "$UPDKEY" 2>/dev/null | grep -v '^[[:space:]]*$' | head -n 1 || true; }
[ "$UPDKEY" = docs/release-key.pub ] || [ -f "$UPDKEY" ] || die "update key $UPDKEY not found" "Update-Schlüssel $UPDKEY nicht gefunden"
if [ -n "$ESPKEY" ]; then
  [ "$(base64 -d < "$ESPKEY" 2>/dev/null | wc -c)" = 32 ] || die "ESPHome key $ESPKEY: Base64 of 32 bytes expected" "ESPHome-Schlüssel $ESPKEY: Base64 von 32 Byte erwartet"
fi
[ -z "$SETTINGS" ] || python3 -I -c 'import json,sys; d=json.load(open(sys.argv[1])); sys.exit(0 if isinstance(d, dict) else 1)' "$SETTINGS" \
  || die "settings file $SETTINGS: JSON object expected" "Einstellungsdatei $SETTINGS: JSON-Objekt erwartet"

# ====================================================================== welcome
if [ "$INTERACTIVE" = 1 ]; then
  say "Afterparty installer" "Afterparty-Installer"
  info "This turns your Harman Kardon Invoke into a network speaker (AirPlay, UPnP/DLNA, Sendspin, Cast, Bluetooth,
optionally Tidal). I will ask a few questions and explain what happens before each step.
Nothing is flashed here: only the writable /data partition of the speaker is changed, and everything can be
removed again with ./uninstall.sh. Press Ctrl+C at any time to stop." \
"Das macht aus deinem Harman Kardon Invoke einen Netzwerk-Lautsprecher (AirPlay, UPnP/DLNA, Sendspin, Cast,
Bluetooth, optional Tidal). Ich stelle ein paar Fragen und erkläre vor jedem Schritt, was passiert.
Hier wird nichts geflasht: nur die beschreibbare Partition /data des Lautsprechers wird geändert, und mit
./uninstall.sh lässt sich alles wieder entfernen. Mit Strg+C kannst du jederzeit abbrechen."
else
  say "Afterparty installer (non-interactive)" "Afterparty-Installer (nicht interaktiv)"
fi

# ====================================================================== tools
say "Step 1: checking this computer" "Schritt 1: Rechner prüfen"
note "I always need ssh and tar, and adb for the first installation (a speaker that has no SSH access yet)." \
     "Ich brauche immer ssh und tar, und adb für die Erstinstallation (Lautsprecher ohne SSH-Zugang)."
for c in ssh tar awk; do command -v $c >/dev/null || die "$c is missing" "$c fehlt"; done
ok "ssh, tar"
if command -v adb >/dev/null; then ok "adb"; else
  warn "adb not found (only needed for the first installation: Android platform-tools)" \
       "adb nicht gefunden (nur für die Erstinstallation nötig: Android platform-tools)"
fi

# ====================================================================== speaker address
say "Step 2: which speaker?" "Schritt 2: Welcher Lautsprecher?"
if [ -z "$IP" ]; then
  note "The speaker must be in your Wi-Fi. Find its IP address in your router (device list, name 'HK Invoke_...'
or 'LibreSync-...')." \
       "Der Lautsprecher muss in deinem WLAN sein. Die IP-Adresse steht im Router (Geräteliste, Name 'HK Invoke_...'
oder 'LibreSync-...')."
  ask IP "IP address of the speaker" "IP-Adresse des Lautsprechers"
fi
[ -n "$IP" ] || die "--ip is required in non-interactive mode" "--ip ist im nicht interaktiven Modus nötig"
case $IP in *[!0-9.]*) die "'$IP' is not an IPv4 address" "'$IP' ist keine IPv4-Adresse" ;; esac
if ping -c 2 -W 2 "$IP" >/dev/null 2>&1; then ok "$IP answers" "$IP antwortet"
else
  warn "$IP does not answer to ping (wrong address, speaker off, or Wi-Fi problem)" \
       "$IP antwortet nicht auf Ping (falsche Adresse, Lautsprecher aus oder WLAN-Problem)"
  ask_yn "Continue anyway?" "Trotzdem fortfahren?" n || die "aborted" "abgebrochen"
fi

# ====================================================================== SSH key
say "Step 3: SSH key" "Schritt 3: SSH-Schlüssel"
if [ -z "$KEY" ] && [ "$INTERACTIVE" = 1 ]; then choose_key; fi
[ -n "$KEY" ] && [ -f "$KEY" ] || die "no public SSH key (--key FILE)" "kein öffentlicher SSH-Schlüssel (--key DATEI)"
ok "$KEY"
if [ -f "${KEY%.pub}" ]; then SSH_ID=(-i "${KEY%.pub}" -o IdentitiesOnly=yes); else SSH_ID=(-i "$KEY" -o IdentitiesOnly=yes); fi
KNOWN=${AFTERPARTY_KNOWN_HOSTS:-$HOME/.ssh/known_hosts}
KNOWN_USER=$KNOWN SETUPNET=0
[ "$IP" != 192.168.43.1 ] || SETUPNET=1   # eigenes Einrichtungsnetz ("HK Invoke_..."), noch ohne WLAN
STRICT=accept-new
# quotes inside the value: ssh itself splits it at spaces
ssh_opts(){ OPTS=(-o BatchMode=yes -o ConnectTimeout=6 -o UserKnownHostsFile="\"$KNOWN\"" -o StrictHostKeyChecking="$STRICT"); }
sshd(){ ssh_opts; ssh "${OPTS[@]}" "${SSH_ID[@]}" root@"$IP" "$@"; }

# ====================================================================== first install or update?
say "Step 4: what is on the speaker?" "Schritt 4: Was ist auf dem Lautsprecher?"
[ $SETUPNET = 0 ] || setup_known
export AFTERPARTY_KNOWN_HOSTS=$KNOWN
if sshd true 2>/dev/null || { [ $SETUPNET = 1 ] && setup_unknown; }; then
  MODE=update
  ok "SSH with your key works: Afterparty is already installed, this will be an update." \
     "SSH mit deinem Schlüssel geht: Afterparty ist schon installiert, das wird ein Update."
else
  MODE=first
  info "No SSH access with this key yet: this is a first installation. I will connect over adb (port 5555), set up
SSH and the autostart hook, and then continue over SSH. (Already installed? Then turn on SSH first: in Home
Assistant or on the web page under System > Access & logs. After \"Erase all settings\" add your key there too.)" \
"Noch kein SSH-Zugang mit diesem Schlüssel: Das ist eine Erstinstallation. Ich verbinde mich über adb (Port 5555),
richte SSH und den Autostart-Haken ein und mache dann über SSH weiter. (Schon installiert? Dann zuerst SSH einschalten:
in Home Assistant oder auf der Weboberfläche unter System > Zugang & Protokolle. Nach \"Alle Einstellungen löschen\" dort auch
den Schlüssel eintragen.)"
  command -v adb >/dev/null || die "adb is required for the first installation" "adb ist für die Erstinstallation nötig"
fi

# ====================================================================== with Home Assistant or on its own?
choose_use(){
  local a
  info "How will you use the speaker?
  1  With Home Assistant: you add and manage it there
  2  On its own: AirPlay, Bluetooth and the speaker's own web page" \
"Wie wird der Lautsprecher benutzt?
  1  Mit Home Assistant: dort wird er hinzugefügt und verwaltet
  2  Für sich: AirPlay, Bluetooth und die eigene Weboberfläche des Lautsprechers"
  while [ -z "$USE" ]; do
    read -r -p "$(t "1 or 2" "1 oder 2"): " a || die "no answer" "keine Antwort"
    case $a in 1) USE=ha ;; 2) USE=solo ;; esac
  done
}
if [ "$MODE" = first ] && [ -z "$USE" ]; then
  [ "$INTERACTIVE" = 1 ] || die "a first installation needs --ha (with Home Assistant) or --solo (on its own)" \
                                "eine Erstinstallation braucht --ha (mit Home Assistant) oder --solo (für sich)"
  choose_use
fi
if [ "$USE" = ha ] && [ -n "$SETTINGS" ]; then
  die "--settings needs the speaker's web page, and --ha switches it off: leave one of them out" \
      "--settings braucht die Weboberfläche des Lautsprechers, und --ha schaltet sie aus: eines davon weglassen"
fi
CFGSRC=""; OLDCFG=""; [ "$MODE" = first ] || OLDCFG=$(sshd 'cat /data/afterparty/config' 2>/dev/null || true)

# ====================================================================== settings
if [ "$MODE" = first ] && [ "$INTERACTIVE" = 1 ]; then
  say "Before you start: your NAND backup" "Vorher: deine NAND-Sicherung"
  info "The full backup made before flashing is the only copy of your speaker's
factory_setting partition (certificates, MAC, calibration). If this computer's disk fails, it is gone. Copy the
backup folder to a second place now (USB stick, NAS, cloud drive)." \
"Die vollständige Sicherung von vor dem Flashen ist die einzige Kopie der Partition
factory_setting deines Lautsprechers (Zertifikate, MAC, Kalibrierung). Geht die Platte dieses Rechners kaputt, ist sie
weg. Kopiere den Ordner backup jetzt an einen zweiten Ort (USB-Stick, NAS, Cloud-Speicher)."
  ls -d backup/*/ 2>/dev/null | sed 's/^/    /' || true
  ask_yn "Is there a second copy of the NAND backup outside this computer?" "Gibt es eine zweite Kopie der NAND-Sicherung außerhalb dieses Rechners?" n \
    || wait_enter "Copy it now, then press Enter to continue." "Kopiere sie jetzt und drücke dann Enter."
fi

say "Step 5: settings" "Schritt 5: Einstellungen"
d_srv=""
host_tz(){ local t; t=$(timedatectl show -p Timezone --value 2>/dev/null || true); [ -n "$t" ] || t=$(cat /etc/timezone 2>/dev/null || true)
  [ -n "$t" ] || t=$(readlink /etc/localtime 2>/dev/null | sed 's|.*/zoneinfo/||'); echo "${t:-UTC}"; }
if [ -n "$CONFIG" ]; then
  [ -f "$CONFIG" ] || die "settings file $CONFIG not found" "Einstellungsdatei $CONFIG nicht gefunden"
  ok "using $CONFIG" "verwende $CONFIG"
else
  d_name="HK Invoke"; d_srv=""; d_host="invoke"; d_bt="button"; d_tz=$(host_tz); d_air="on"; keep=0
  if [ "$MODE" = update ]; then
    cur=$OLDCFG
    if [ -n "$cur" ]; then
      info "Current settings on the speaker:" "Aktuelle Einstellungen auf dem Lautsprecher:"
      printf '%s\n' "$cur" | sed -E 's/^([A-Z_]*(PASS|HASH|SECRET|TOKEN|_KEY)[A-Z_]*=).+/\1(hidden)/; s/^/    /'
      d_name=$(cfgval DEVICE_NAME "$cur"); d_name=${d_name:-HK Invoke}
      d_srv=$(cfgval SENDSPIN_SERVER "$cur")
      d_host=$(cfgval DHCP_HOSTNAME "$cur"); d_host=${d_host:-invoke}
      d_bt=$(cfgval BLUETOOTH_PAIRING "$cur"); d_bt=${d_bt:-button}
      t=$(cfgval TIMEZONE "$cur"); d_tz=${t:-$d_tz}
      t=$(cfgval AIRPLAY "$cur"); d_air=${t:-on}
      if [ "$INTERACTIVE" = 0 ] || ask_yn "Keep these settings?" "Diese Einstellungen behalten?" y; then keep=1; fi
    else
      [ "$INTERACTIVE" = 0 ] && keep=1
    fi
  fi
  if [ $keep = 1 ]; then
    ok "settings stay as they are" "Einstellungen bleiben unverändert"
  elif [ "$INTERACTIVE" = 0 ]; then
    CONFIG="$STAGE/config.chosen"; sed "s|^TIMEZONE=.*|TIMEZONE=\"$d_tz\"|" device/afterparty/config.example > "$CONFIG"
    ok "defaults (device/afterparty/config.example, time zone $d_tz)" "Standardwerte (device/afterparty/config.example, Zeitzone $d_tz)"
  else
    note "Name shown in AirPlay, UPnP/DLNA apps, Cast, Music Assistant and in the Bluetooth list." \
         "Name, unter dem der Lautsprecher in AirPlay, UPnP/DLNA-Apps, Cast, Music Assistant und der Bluetooth-Liste erscheint."
    ask s_name "Speaker name" "Name des Lautsprechers" "$d_name"
    s_srv=$d_srv
    [ "$USE" = solo ] || {
    note "Sendspin lets Music Assistant stream to the speaker. Finding the server by mDNS often fails between Wi-Fi and
LAN (many routers do not forward multicast). If you use Music Assistant, enter its address as host:8927
(e.g. 192.168.1.10:8927). Leave empty for automatic discovery, or if you do not use Music Assistant." \
         "Mit Sendspin streamt Music Assistant auf den Lautsprecher. Die Suche per mDNS scheitert oft zwischen WLAN und LAN
(viele Router leiten Multicast nicht weiter). Wenn du Music Assistant nutzt, trage seine Adresse als host:8927 ein
(z. B. 192.168.1.10:8927). Leer lassen für automatische Suche oder wenn du Music Assistant nicht nutzt."
    ask s_srv "Music Assistant (Sendspin) address host:8927, empty = auto" "Music-Assistant-Adresse (Sendspin) host:8927, leer = automatisch" "$d_srv"
    }
    note "The host name your router lists for the speaker (e.g. 'invoke' makes it reachable as invoke.lan)." \
         "Der Hostname, unter dem der Router den Lautsprecher einträgt (z. B. 'invoke' ergibt invoke.lan)."
    ask s_host "DHCP host name" "DHCP-Hostname" "$d_host"
    note "Bluetooth pairing: 'button' = the speaker is only visible and ready to pair for 5 minutes after a short press
on its Bluetooth button (already paired phones always reconnect by themselves). 'always' = permanently visible,
anyone in range can pair." \
         "Bluetooth-Kopplung: 'button' = der Lautsprecher ist nur 5 Minuten nach einem kurzen Druck auf den Bluetooth-Knopf
sichtbar und koppelbereit (schon gekoppelte Handys verbinden sich immer von selbst). 'always' = dauerhaft sichtbar,
jeder in Reichweite kann koppeln."
    ask s_bt "Bluetooth pairing (button/always)" "Bluetooth-Kopplung (button/always)" "$d_bt"
    case $s_bt in button|always) ;; *) warn "unknown value, using 'button'" "unbekannter Wert, nehme 'button'"; s_bt=button ;; esac
    note "Alarms and timers use this time zone (IANA name, e.g. America/New_York or Europe/Berlin). The speaker itself runs on Pacific time." \
         "Wecker und Timer nutzen diese Zeitzone (IANA-Name, z. B. America/New_York oder Europe/Berlin). Der Lautsprecher selbst läuft auf Pacific Time."
    ask s_tz "Time zone" "Zeitzone" "$d_tz"
    if ask_yn "Enable the AirPlay receiver (iPhone, iPad, Mac)?" "AirPlay-Empfänger aktivieren (iPhone, iPad, Mac)?" "$([ "$d_air" = off ] && echo n || echo y)"; then s_air=on; else s_air=off; fi
    CONFIG="$STAGE/config.chosen"
    printf 'DEVICE_NAME="%s"\nSENDSPIN_SERVER="%s"\nDHCP_HOSTNAME="%s"\nBLUETOOTH_PAIRING="%s"\nTIMEZONE="%s"\nAIRPLAY="%s"\n' "$s_name" "$s_srv" "$s_host" "$s_bt" "$s_tz" "$s_air" > "$CONFIG"
  fi
fi

# ---- with Home Assistant or on its own: into the settings file; without --ha/--solo the speaker's choice stays
# use_values: KEY VALUE lines for the choice
use_values(){
  case $USE in
    ha) echo "HOME_ASSISTANT on"; echo "WEB_UI off" ;;
    solo) echo "HOME_ASSISTANT off"; echo "WEB_UI on"
          # Music Assistant (Sendspin) erst auf Wunsch, außer die Einstellungen nennen seinen Server
          [ "$MODE" = update ] || [ -n "$(cfgval SENDSPIN_SERVER "$(cat "$CONFIG")")" ] || echo "SERVICE_SENDSPIN off" ;;
    *) for k in HOME_ASSISTANT WEB_UI; do
         v=$(cfgval $k "$OLDCFG"); [ -z "$v" ] || [ -n "$(cfgval $k "$(cat "${CONFIG:-/dev/null}")")" ] || echo "$k $v"
       done ;;
  esac
}
SSH_OFF=0   # 1: nach der Installation SSH ausschalten, keep: die eigene Datei will es an
if [ "$MODE" = first ] && [ -z "$CONFIG" ]; then CONFIG=device/afterparty/config.example; fi
if [ -n "$CONFIG" ]; then
  [ "$CONFIG" = "$STAGE/config.chosen" ] || { CFGSRC=$CONFIG; cp "$CONFIG" "$STAGE/config.chosen"; CONFIG="$STAGE/config.chosen"; }
  use_values > "$STAGE/use"
  while read -r k v; do setcfg "$CONFIG" "$k" "$v"; done < "$STAGE/use"
  # diese Installation läuft über SSH: "off" trennte sie mittendrin, bei der ersten ohne Weg zurück. Danach gilt die Datei.
  case $MODE:$(cfgval SSH "$(cat "$CONFIG")") in *:off|first:) SSH_OFF=1 ;; *:on) SSH_OFF=keep ;; esac
  setcfg "$CONFIG" SSH on
elif [ -n "$USE" ]; then use_values > "$STAGE/use"; fi
if [ "$MODE$SSH_OFF" = update0 ] && sshd '[ -e /data/afterparty/first-install ]' 2>/dev/null; then SSH_OFF=1; fi
# what holds after the installation, for the questions and the last screen
effective(){ local v=""; [ ! -f "$STAGE/use" ] || v=$(sed -n "s/^$1 //p" "$STAGE/use"); [ -n "$v" ] || v=$(cfgval "$1" "$( [ -n "$CONFIG" ] && cat "$CONFIG" || printf '%s\n' "$OLDCFG")"); echo "$v"; }
PAGE_OFF=0; [ "$(effective WEB_UI)" != off ] || PAGE_OFF=1
LINK_OFF=0; [ "$(effective HOME_ASSISTANT)" != off ] || LINK_OFF=1
playing_apps(){
  local out="" s
  for s in SPOTIFY:"Spotify Connect" AIRPLAY:AirPlay CAST:Cast UPNP:UPnP/DLNA SENDSPIN:"Music Assistant"; do
    case ${s%%:*}:$(effective "SERVICE_${s%%:*}") in *:on|AIRPLAY:|SENDSPIN:) out="$out, ${s#*:}" ;; esac
  done
  [ "$TIDAL" != 1 ] || out="$out, Tidal"
  out=${out#, }; echo "${out:-Bluetooth}"
}

# ---- settings file: valid network name; with --require-name a speaker name of its own
if [ -n "$CONFIG" ]; then
  c_host=$(cfgval DHCP_HOSTNAME "$(cat "$CONFIG")")
  if [ -n "$c_host" ] && ! valid_hostname "$c_host"; then
    die "DHCP host name '$c_host': letters, digits and hyphens only (no spaces), at most 63 characters, not starting or ending with a hyphen" \
        "DHCP-Hostname '$c_host': nur Buchstaben, Ziffern und Bindestriche (keine Leerzeichen), höchstens 63 Zeichen, nicht mit Bindestrich am Anfang oder Ende"
  fi
  c_name=$(cfgval DEVICE_NAME "$(cat "$CONFIG")")
  if [ "$REQUIRE_NAME" = 1 ] && { [ -z "$c_name" ] || [ "$c_name" = "HK Invoke" ]; }; then
    die "the settings file $CONFIG has no speaker name of its own (DEVICE_NAME, e.g. the room)" \
        "die Einstellungsdatei $CONFIG hat keinen eigenen Namen für den Lautsprecher (DEVICE_NAME, z. B. der Raum)"
  fi
elif [ "$REQUIRE_NAME" = 1 ]; then
  die "--require-name needs --config FILE" "--require-name braucht --config DATEI"
fi

# ---- web interface password (stored on the speaker only as a salted hash; set after the files are deployed)
if [ -n "$WEBPASS" ] && ! valid_web_password "$WEBPASS"; then
  die "the web password needs at least 6 characters" "das Web-Passwort braucht mindestens 6 Zeichen"
fi
if [ -z "$WEBPASS" ] && [ "$INTERACTIVE" = 1 ] && [ $PAGE_OFF = 0 ]; then
  note "The web interface (http://$IP/) is protected by a login page. The speaker stores only a salted hash of the
password. If you set none, a random one is generated on the first install and shown at the end; on an update the
existing one is kept. You can change it later in the web interface (System > Access & logs) or with scripts/set-web-password.sh." \
       "Die Weboberfläche (http://$IP/) ist durch eine Anmeldeseite geschützt. Der Lautsprecher speichert nur einen gesalzenen
Hash des Passworts. Ohne Eingabe wird bei der Erstinstallation ein zufälliges erzeugt und am Ende angezeigt; bei einem
Update bleibt das vorhandene. Du kannst es später in der Weboberfläche (System > Zugang & Protokolle) oder mit
scripts/set-web-password.sh ändern."
  ask_web_password WEBPASS
fi
WEBPASS_SHOW=0
oldhash=$(cfgval WEB_PASSWORD_HASH "$OLDCFG")
if [ -z "$WEBPASS" ] && [ $PAGE_OFF = 0 ] && { [ "$MODE" = first ] || { [ "$USE" = solo ] && [ -z "$oldhash" ]; }; }; then WEBPASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n'); WEBPASS_SHOW=1; fi
# a replaced settings file would lose the existing hash: carry it over
if [ "$MODE" = update ] && [ -n "$CONFIG" ]; then
  if [ -n "$oldhash" ] && ! grep -q '^WEB_PASSWORD_HASH=' "$CONFIG"; then
    printf 'WEB_PASSWORD_HASH="%s"\n' "$oldhash" >> "$CONFIG"
  fi
fi

# ====================================================================== Tidal
has_tidal=0
if [ "$MODE" = update ] && sshd 'test -f /data/afterparty/services/tidal-3-connect.sh' 2>/dev/null; then has_tidal=1; fi
if [ -z "$TIDAL" ]; then
  if [ "$INTERACTIVE" = 1 ]; then
    say "Step 6: Tidal Connect (optional)" "Schritt 6: Tidal Connect (optional)"
    info "Tidal Connect lets the Tidal app play on the speaker. The only available program is a proprietary one from
iFi audio and it logs in to Tidal with iFi's device certificate. That is NOT licensed for this speaker and
Tidal can block it at any time. It also needs a Tidal subscription. AirPlay, UPnP, Cast and Bluetooth work
without it." \
"Mit Tidal Connect spielt die Tidal-App auf dem Lautsprecher. Das einzige verfügbare Programm ist ein proprietäres
von iFi audio und meldet sich mit dem Gerätezertifikat von iFi bei Tidal an. Das ist für diesen Lautsprecher NICHT
lizenziert, und Tidal kann es jederzeit sperren. Außerdem ist ein Tidal-Abo nötig. AirPlay, UPnP, Cast und
Bluetooth funktionieren auch ohne."
    if [ $has_tidal = 1 ]; then
      info "Tidal Connect is currently installed on the speaker. Answering no removes it." \
           "Tidal Connect ist derzeit auf dem Lautsprecher installiert. Mit Nein wird es entfernt."
      if ask_yn "Keep Tidal Connect (and update it)?" "Tidal Connect behalten (und aktualisieren)?" y; then TIDAL=1; else TIDAL=0; fi
    else
      if ask_yn "Install Tidal Connect?" "Tidal Connect installieren?" n; then TIDAL=1; else TIDAL=0; fi
    fi
  elif [ $has_tidal = 1 ] || { [ "$MODE" = first ] && [ -e build/tidal/bin/tidal_connect_application ]; }; then TIDAL=1
  else TIDAL=0; fi
fi

# ====================================================================== build
if [ -n "$PREBUILT" ]; then
  [ "$TIDAL" = 1 ] && warn "Tidal Connect is not part of the release package; skipped" "Tidal Connect ist nicht im Release-Paket; übersprungen"
  TIDAL=0
fi
need=(build/dropbear/dropbearmulti build/librespot/librespot build/gmrender/gmediarender
      build/sendspin-cpp/sendspin-cli build/castrecv/castrecv build/btagent/btagent build/keeper/keeper
      build/bluez/bluetoothd build/bluez/bluealsa build/bluez/bluealsa-aplay build/bluez/hciconfig
      build/bluez/hcitool build/bluez/lib/libsbc.so.1 build/shim/avahi-user-shim.so build/afterpartyd/afterpartyd build/shairport/shairport-sync build/viztap/afterparty-viz-tap.so
      build/viztap/afterparty-eq.so build/snapclient/snapclient)
if [ "$TIDAL" = 1 ]; then need+=(build/tidal/bin/tidal_connect_application build/tidal/cert/IfiAudio_ZenStream.dat); fi
missing=(); [ -n "$PREBUILT" ] || for f in "${need[@]}"; do [ -e "$f" ] || missing+=("$f"); done
# nichts Eigenes gebaut: das veröffentlichte Paket nehmen (ohne Docker und Go). Nur mit dem Schlüssel des Projekts; ein
# Fork mit eigenem nennt auch seine Releases (AFTERPARTY_RELEASES). Mit Tidal geht nur bauen.
AUTOPKG=0
if [ ${#missing[@]} = ${#need[@]} ] && [ "$TIDAL" != 1 ] && { [ $UPDKEY_SET = 0 ] || [ -n "${AFTERPARTY_RELEASES:-}" ]; } \
  && curl -fsSL --max-time 20 "$RELEASES/latest" 2>/dev/null | grep -q 'invoke\.tar\.gz'; then
  PREBUILT=latest; AUTOPKG=1; missing=()
elif [ ${#missing[@]} -gt 0 ] && [ $SETUPNET = 1 ]; then
  die "nothing to install here, and the speaker's own Wi-Fi has no internet: go back to your Wi-Fi, run ./build.sh (or download a package and use --package FILE), then join the speaker's Wi-Fi again" \
      "hier ist nichts zum Installieren, und im WLAN des Lautsprechers gibt es kein Internet: ins eigene WLAN wechseln, ./build.sh ausführen (oder ein Paket laden und --package DATEI nehmen), dann wieder ins WLAN des Lautsprechers"
fi
if [ ${#missing[@]} -gt 0 ]; then
  say "Step 7: building the programs" "Schritt 7: Programme bauen"
  info "These programs have not been built yet: ${missing[*]}" "Diese Programme sind noch nicht gebaut: ${missing[*]}"
  note "They are cross-compiled for the speaker (ARMv7) with Docker and Go (./build.sh). This takes 20-60 minutes the
first time and needs a few GB of disk space; finished parts are skipped next time." \
       "Sie werden mit Docker und Go für den Lautsprecher (ARMv7) gebaut (./build.sh). Das dauert beim ersten Mal 20-60 Minuten
und braucht einige GB Platz; fertige Teile werden beim nächsten Mal übersprungen."
  if ask_yn "Build now?" "Jetzt bauen?" y; then
    if [ $DRY = 1 ]; then echo "[dry-run] ./build.sh"
    elif [ "$TIDAL" = 1 ]; then ./build.sh; else ./build.sh --no-tidal; fi
  else
    die "build first with ./build.sh (add --no-tidal if you skip Tidal)" "zuerst mit ./build.sh bauen (ohne Tidal: --no-tidal)"
  fi
  for f in "${need[@]}"; do [ "$DRY" = 1 ] || [ -e "$f" ] || die "$f is still missing" "$f fehlt weiterhin"; done
fi

# ====================================================================== staging (file tree as on the speaker)
assemble(){
  local S=$STAGE/data d=device/afterparty name=""
  if [ "$DRY" = 1 ] && [ -z "$PREBUILT" ] && [ ! -e build/dropbear/dropbearmulti ]; then
    mkdir -p "$S"; cp targets/invoke/boot.sh targets/invoke/target.sh "$d/hook.sh" "$d/apply-update.sh" "$S/"; return 0
  fi
  if [ -n "$PREBUILT" ]; then fetch_prebuilt "$S"
  elif [ "$TIDAL" = 1 ]; then scripts/assemble.sh "$S" --target invoke --tidal
  else scripts/assemble.sh "$S" --target invoke; fi
  # gerätebezogen: BlueZ-Konfiguration mit dem Namen aus den Einstellungen
  mkdir -p "$S/bluez/etc/bluetooth" "$S/bluez/var"
  cp targets/invoke/bluez/main.conf "$S/bluez/etc/bluetooth/main.conf"
  if [ -n "$CONFIG" ]; then
    name=$(cfgval DEVICE_NAME "$(cat "$CONFIG")")   # speaker name in BlueZ main.conf matches the settings
    [ -n "$name" ] && sed -i "s/^Name = .*/Name = $(printf '%s' "$name" | sed 's/[\\/&]/\\&/g')/" "$S/bluez/etc/bluetooth/main.conf"
    cp "$CONFIG" "$S/config"
  fi
  # nicht im Paket (Name je Gerät), also nicht in dessen Prüfsummenliste: nur root schreibt, sonst legte die
  # Hook-Reparatur sie beiseite (der tar-Strom gehört root, die Rechte kommen von hier, nicht vom umask)
  chmod 644 "$S/bluez/etc/bluetooth/main.conf"
  # eigene Firewall-Ports: nur bei der Erstinstallation die (leere) Vorlage, sonst bleibt die Datei des Nutzers
  [ "$MODE" = first ] && cp "$d/ports.local" "$S/ports.local"
  [ "$MODE" = first ] && cp "$KEY" "$S/authorized_keys"
  # Updates aus der Weboberfläche: der Lautsprecher vertraut dem Update-Schlüssel (--update-key, sonst
  # docs/release-key.pub); ist keiner da, ist UPDATE_PUBKEY leer und Updates gehen nur mit install.sh. Ersetzt einen
  # anderen Schlüssel.
  if [ -n "$ESPKEY" ]; then cp "$ESPKEY" "$S/esphome.key"; chmod 600 "$S/esphome.key"; fi
  return 0
}
assemble
if [ -f "$STAGE/data/config" ]; then
  sed -i '/^UPDATE_PUBKEY=/d' "$STAGE/data/config"
  printf 'UPDATE_PUBKEY="%s"\n' "$(pubkey)" >> "$STAGE/data/config"
fi

# ====================================================================== summary and confirmation
[ -z "$REBOOT" ] && REBOOT=1
say "Summary" "Zusammenfassung"
modetxt=$( [ "$MODE" = first ] && t 'first installation over adb' 'Erstinstallation über adb' || t 'update over SSH' 'Update über SSH' )
tidaltxt=$( [ "$TIDAL" = 1 ] && t yes ja || t no nein )
usetxt=$( [ $LINK_OFF = 1 ] && t "on its own" "für sich" || t "with Home Assistant" "mit Home Assistant" )
cfgtxt=$( [ -n "$CONFIG" ] && echo "${CFGSRC:-$(t "your answers above" "deine Antworten oben")}" || t 'unchanged (on the speaker)' 'unverändert (auf dem Lautsprecher)' )
keytxt=$( [ -n "$(pubkey)" ] && echo "$UPDKEY" || t 'none (updates only with install.sh)' 'keiner (Updates nur mit install.sh)' )
info "Speaker:   $IP ($modetxt)
Used:      $usetxt
SSH key:   $KEY
Tidal:     $tidaltxt
Settings:  $cfgtxt${SETTINGS:+ + $SETTINGS}
Update key: $keytxt${ESPKEY:+
ESPHome key: $ESPKEY}" \
"Lautsprecher: $IP ($modetxt)
Benutzung:     $usetxt
SSH-Schlüssel: $KEY
Tidal:         $tidaltxt
Einstellungen: $cfgtxt${SETTINGS:+ + $SETTINGS}
Update-Schlüssel: $keytxt${ESPKEY:+
ESPHome-Schlüssel: $ESPKEY}"
if [ "$MODE" = first ]; then
  note "On a first installation I will: set up SSH with a new host key and your key (the vendor sshd and the open adb
root shell on port 5555 are switched off), add a few lines to /data/dnsmasq.conf (the original is saved as
dnsmasq.conf.orig) as autostart hook, switch off Harman's cloud services (Cortana, OTA, crash upload) and the vendor
Bluetooth stack, and copy about 55 MB of programs to /data/afterparty." \
       "Bei einer Erstinstallation: SSH mit neuem Host-Schlüssel und deinem Schlüssel einrichten (der Hersteller-sshd und die
offene adb-Root-Shell auf Port 5555 werden abgeschaltet), ein paar Zeilen als Autostart-Haken an /data/dnsmasq.conf
anhängen (das Original wird als dnsmasq.conf.orig gesichert), die Harman-Clouddienste (Cortana, OTA, Absturzberichte)
und den Hersteller-Bluetooth-Stack abschalten und etwa 55 MB Programme nach /data/afterparty kopieren."
fi
ask_yn "Proceed?" "Fortfahren?" y || die "aborted" "abgebrochen"

# ====================================================================== first installation: bootstrap over adb
if [ "$MODE" = first ]; then
  A="$IP:5555"
  say "Step 8: connecting over adb" "Schritt 8: Verbindung über adb"
  run adb connect "$A" >/dev/null
  adbsh(){ adb -s "$A" shell "$@" | tr -d '\r'; }
  if [ $DRY = 0 ]; then
    adbsh id | grep -q 'uid=0' || die "adb on $A does not give a root shell (is the StockRoot image flashed? is port 5555 reachable?)" \
                                       "adb auf $A liefert keine Root-Shell (StockRoot geflasht? Port 5555 erreichbar?)"
    fw=$(adbsh 'cat /etc/distro_version 2>/dev/null')
    case $fw in
      *rooted_libre-11.1842*) ok "firmware: $fw" "Firmware: $fw" ;;
      *) warn "unexpected firmware '$fw' (expected StockRoot Barracuda_rooted_libre-11.1842.0)" \
              "unerwartete Firmware '$fw' (erwartet StockRoot Barracuda_rooted_libre-11.1842.0)"
         ask_yn "Continue anyway? (not recommended)" "Trotzdem fortfahren? (nicht empfohlen)" n || die "aborted" "abgebrochen" ;;
    esac
    free=$(adbsh "df /data | tail -1" | awk '{print $(NF-2)}')
    [ "${free:-0}" -gt 60000 ] || die "not enough space on /data (${free:-?} KiB free, need about 60 MB)" \
                                       "zu wenig Platz auf /data (${free:-?} KiB frei, nötig ca. 60 MB)"
    ok "free space on /data: $((free / 1024)) MiB" "Platz auf /data: $((free / 1024)) MiB frei"
  fi

  say "Step 9: setting up SSH and the autostart hook" "Schritt 9: SSH und Autostart-Haken einrichten"
  note "Now the speaker gets its own SSH server (key login only), a firewall and the supervisor script that starts and
watches all services. A host key is generated on the speaker so I can check I am talking to the right device.
Then the speaker restarts once, which starts all this; it takes a minute or two." \
       "Jetzt bekommt der Lautsprecher seinen eigenen SSH-Server (nur Schlüssel), eine Firewall und das Überwachungsskript, das
alle Dienste startet und beobachtet. Auf dem Lautsprecher wird ein Host-Schlüssel erzeugt, damit ich prüfen kann, dass
ich mit dem richtigen Gerät spreche. Danach startet der Lautsprecher einmal neu und damit all das; das dauert ein bis
zwei Minuten."
  if [ $DRY = 0 ]; then
    adbsh 'mkdir -p /data/afterparty/log && chmod 700 /data/afterparty /data/afterparty/log'   # adb's umask is 0
    # target.sh gehört dazu: der Hook startet SSH erst damit (ssh_up)
    for f in dropbearmulti boot.sh hook.sh target.sh apply-update.sh authorized_keys config ports.local; do
      adb -s "$A" push "$STAGE/data/$f" "/data/afterparty/$f" >/dev/null
    done
    adbsh 'chmod 755 /data/afterparty/dropbearmulti /data/afterparty/boot.sh /data/afterparty/hook.sh /data/afterparty/target.sh /data/afterparty/apply-update.sh; cd /data/afterparty && chmod 600 authorized_keys config ports.local'
    for k in ed25519 ecdsa; do
      adbsh "[ -s /data/afterparty/host_$k ] || /data/afterparty/dropbearmulti dropbearkey -t $k -f /data/afterparty/host_$k >/dev/null 2>&1"
    done
    HOSTPUB=$(adbsh '/data/afterparty/dropbearmulti dropbearkey -y -f /data/afterparty/host_ed25519' | awk '/^ssh-ed25519/{print $1" "$2}')
    [ -n "$HOSTPUB" ] || die "could not read the host key" "Host-Schlüssel konnte nicht gelesen werden"
    adbsh '[ -f /data/afterparty/dnsmasq.conf.orig ] || cp /data/dnsmasq.conf /data/afterparty/dnsmasq.conf.orig; chmod 600 /data/afterparty/dnsmasq.conf.orig'
    if ! adbsh 'grep -q "Autostart-Haken (/data/afterparty/boot.sh)" /data/dnsmasq.conf && echo yes' | grep -q yes; then
      adbsh "printf '\n# --- Afterparty: Autostart-Haken (/data/afterparty/boot.sh) ---\n# dhcp-script wird wegen leasefile-ro beim Start mit \"init\" aufgerufen. Die dhcp-range liegt\n# in keinem vorhandenen Netz, dnsmasq verteilt dadurch nirgends Adressen.\ndhcp-script=/data/afterparty/boot.sh\nleasefile-ro\ndhcp-range=10.254.254.10,10.254.254.20,1h\n' >> /data/dnsmasq.conf"
    fi
    mkdir -p "$(dirname "$KNOWN")"; touch "$KNOWN"
    ssh-keygen -R "$IP" -f "$KNOWN" >/dev/null 2>&1 || true
    echo "$IP $HOSTPUB" >> "$KNOWN"
    [ $SETUPNET = 0 ] || remember_key "$HOSTPUB"
    # Neustart statt "boot.sh init" über adb: dieses adbd beendet am Ende der Sitzung alle ihre Prozesse, auch mit
    # setsid. Nach dem Neustart ruft dnsmasq boot.sh. Die adb-Verbindung kann dabei hängen bleiben, daher timeout.
    # adb-install: die Firewall lässt adb offen, bis SSH geprüft ist (target.sh: target_fw_rules)
    adbsh 'touch /data/afterparty/adb-install'
    [ $SSH_OFF != 1 ] || adbsh 'touch /data/afterparty/first-install'   # auch ein zweiter Versuch (als Update) schaltet SSH aus
    timeout 15 adb -s "$A" shell 'sync; /bin/reboot' </dev/null >/dev/null 2>&1 || true
    info "The speaker restarts, waiting for SSH ..." "Der Lautsprecher startet neu, warte auf SSH ..."
    STRICT=yes
    # bis dahin antwortet auf Port 22 der Original-sshd: sein Host-Schlüssel passt nicht, STRICT=yes lehnt ihn ab
    wait_speaker 480 || die "SSH does not come up (log: adb shell cat /data/afterparty/hook.log). Port 5555 is still an open root shell without a password: run the installer again, or switch the speaker off" \
                                 "SSH kommt nicht hoch (Log: adb shell cat /data/afterparty/hook.log). Port 5555 ist noch eine offene Root-Shell ohne Passwort: den Installer noch einmal starten oder den Lautsprecher ausschalten"
    # ab hier geht alles über SSH: adb sofort schließen, nicht erst am Ende
    sshd 'touch /data/afterparty/disable-adb; rm -f /data/afterparty/adb-install' || die "could not close adb (port 5555)" "adb (Port 5555) ließ sich nicht schließen"
    ok "SSH is up, host key verified" "SSH läuft, Host-Schlüssel geprüft"
  fi
fi

# ====================================================================== transfer files
say "Step 10: copying files" "Schritt 10: Dateien kopieren"
note "Only files that differ from the speaker are sent (checksum comparison), so a slow or flaky Wi-Fi is no problem
and you can simply run the installer again after an interruption." \
     "Es werden nur Dateien gesendet, die sich vom Lautsprecher unterscheiden (Prüfsummenvergleich); ein langsames oder
wackeliges WLAN ist daher kein Problem, und nach einer Unterbrechung kann man den Installer einfach nochmal starten."
if [ $DRY = 1 ]; then
  (cd "$STAGE/data" && find . -type f | sort | head -70); echo "[dry-run] ... transfer via tar over SSH"
else
  # ältere Installationen (/data/invoke, /data/leuchtfeuer): erst umziehen, dann vergleichen. Als Datei in einem neuen
  # Verzeichnis nur für root: der Umzug legt eine Kopie davon als Starter ab (migrate.sh)
  sshd 'umask 077; d=$(mktemp -d /tmp/afterparty-migrate.XXXXXX) && cat > "$d/migrate.sh" && sh "$d/migrate.sh"; rm -rf "$d"' \
    < device/afterparty/migrate.sh || true
  (cd "$STAGE/data" && find . -type f | sort | while read -r f; do sha256sum "$f"; done) > "$STAGE/local.sha"
  sshd 'cd /data/afterparty 2>/dev/null && find . -type f ! -path "./log/*" ! -path "./librespot-cache/*" ! -path "./sendspin/*" ! -path "./bluez/var/*" ! -path "./.stage/*" ! -path "./.prev/*" ! -name sessions.json ! -name afterpartyd.json ! -name "web-tls.*" ! -name update-pending ! -name update-rolledback | sort | while read -r f; do sha256sum "$f"; done' > "$STAGE/remote.sha" 2>/dev/null || : > "$STAGE/remote.sha"
  awk 'NR==FNR{r[$2]=$1; next} !($2 in r) || r[$2]!=$1 {print $2}' "$STAGE/remote.sha" "$STAGE/local.sha" > "$STAGE/changed.txt"
  n=$(wc -l < "$STAGE/changed.txt"); total=$(wc -l < "$STAGE/local.sha")
  info "$n of $total files are new or changed" "$n von $total Dateien sind neu oder geändert"
  sshd 'rm -rf /data/afterparty/.stage; mkdir -p /data/afterparty/.stage'
  # Platz: die geänderten Dateien liegen erst in .stage (apply-update.sh sichert die alten per Hardlink nach .prev,
  # ohne zweite Kopie), dazu Reserve. Ein volles /data hinterlässt sonst leere Dateien (authorized_keys, dropbear).
  need=$(( $( (cd "$STAGE/data" && xargs -r du -k -c < "$STAGE/changed.txt") | awk 'END{print $1+0}') + 4096 ))
  free=$(sshd 'df /data/afterparty | tail -1' | awk '{print $(NF-2)}')
  [ "${free:-0}" -gt "$need" ] || die "not enough space on /data (${free:-?} KiB free, need about $need KiB)" \
    "zu wenig Platz auf /data (${free:-?} KiB frei, nötig ca. $need KiB)"
  if [ "$n" -gt 0 ]; then
    # root als Besitzer, nie die Nummer dieses Rechners: so im Archiv, und auf dem Gerät entpackt -o (busybox tar,
    # wie --no-same-owner) ohnehin als root
    tar -C "$STAGE/data" --owner=0 --group=0 -cf - -T "$STAGE/changed.txt" | sshd 'tar -xof - -C /data/afterparty/.stage'
  fi
  say "Step 11: activating the files" "Schritt 11: Dateien in Kraft setzen"
  note "New files are moved into place (running programs are not disturbed), the autostart hook is restarted, and the
adb root shell is closed for good." \
       "Neue Dateien werden an ihren Platz verschoben (laufende Programme werden nicht gestört), der Autostart-Haken wird neu
gestartet, und die adb-Root-Shell wird dauerhaft geschlossen."
  # apply-update.sh (aus der Stufe, sonst das installierte) sichert den alten Stand nach .prev, setzt die neuen Dateien
  # in Kraft und meldet das Update dem Hook: fällt danach ein Dienst wiederholt aus, kommt der alte Stand zurück.
  WATCHARG=""; [ "$MODE" = first ] && WATCHARG=nowatch
  sshd "sh -s -- $WATCHARG" <<'REMOTE'
set -e
A=/data/afterparty/.stage/apply-update.sh; [ -f "$A" ] || A=/data/afterparty/apply-update.sh
if [ -f "$A" ]; then sh "$A" apply /data/afterparty/.stage norestart ${1:-}
else
  # sehr alte Installation ohne apply-update.sh: Dateien direkt verschieben
  cd /data/afterparty/.stage
  [ -f podium.conf ] && { cmp -s podium.conf /data/afterparty/podium.conf 2>/dev/null || echo 1 > /run/afterparty-podium-changed; cat podium.conf > /data/afterparty/podium.conf; rm podium.conf; }
  [ -f ca-certificates.crt ] && { cat ca-certificates.crt > /data/afterparty/ca-certificates.crt; rm ca-certificates.crt; }
  find . -type f | while read -r f; do d=/data/afterparty/$(dirname "$f"); mkdir -p "$d"; mv -f "$f" "/data/afterparty/$f"; done
  cd /data/afterparty && rm -rf .stage
fi
chmod 600 /data/afterparty/authorized_keys 2>/dev/null || true
REMOTE
  # update: make sure the key is among the authorized keys (append, never remove other keys)
  if [ "$MODE" = update ]; then
    sshd 'k=$(cat); grep -qxF "$k" /data/afterparty/authorized_keys 2>/dev/null || echo "$k" >> /data/afterparty/authorized_keys' < "$KEY"
  fi
  if [ "$TIDAL" = 0 ]; then sshd 'rm -f /data/afterparty/services/tidal-*.sh'; fi
  # ports.local älterer Versionen enthielt die Ports aller Dienste: durch die leere Vorlage ersetzen (der Hook öffnet
  # die Ports jetzt je nach eingeschalteten Diensten). Eigene Änderungen bleiben.
  sshd 'f=/data/afterparty/ports.local; [ -f $f ] && [ "$(md5sum < $f | cut -d" " -f1)" = 10189e266e2db551527e95196cce327b ] && cat > $f' < device/afterparty/ports.local || true
  sshd 'rm -f /data/afterparty/bin/sendspin-player /data/afterparty/bin/sendspin-player.old /data/afterparty/podium.conf.vor-bluez'
  sshd 'sh -s' <<'REMOTE'
pid=$(cat /run/afterparty-hook.pid 2>/dev/null); [ -n "$pid" ] && kill "$pid" 2>/dev/null
sleep 1
if grep -q " /etc/podium/podium.conf " /proc/mounts && [ "$(cat /run/afterparty-podium-changed 2>/dev/null)" = 1 ]; then
  stop podium; sleep 3; start podium
fi
sh /data/afterparty/boot.sh init
REMOTE
  # new password: afterpartyd hashes it on the speaker (stdin, never the command line) and is restarted by the hook
  if [ -n "$WEBPASS" ]; then
    printf '%s\n' "$WEBPASS" | sshd '/data/afterparty/bin/afterpartyd -set-password && { p=$(cat /run/afterparty-svc-afterpartyd.pid 2>/dev/null); [ -n "$p" ] && kill "$p"; true; }' \
      && ok "web password set (stored as a salted hash)" "Web-Passwort gesetzt (nur als gesalzener Hash gespeichert)" \
      || warn "could not set the web password: use scripts/set-web-password.sh" "Web-Passwort konnte nicht gesetzt werden: scripts/set-web-password.sh nutzen"
  fi
  # schon hier zeigen, nicht erst am Ende: bricht danach etwas ab, wäre das erzeugte Passwort sonst verloren
  if [ $WEBPASS_SHOW = 1 ]; then
    info "Web interface password (user admin): $WEBPASS   <- write it down now" \
         "Passwort der Weboberfläche (Benutzer admin): $WEBPASS   <- jetzt notieren"
  fi
  sshd 'touch /data/afterparty/disable-adb; rm -f /data/afterparty/adb-install'
  # Update ohne neue Einstellungsdatei, aber mit --update-key: nur den Schlüssel auf dem Lautsprecher tauschen
  if [ ! -f "$STAGE/data/config" ] && [ "$UPDKEY_SET" = 1 ]; then
    printf 'UPDATE_PUBKEY="%s"\n' "$(pubkey)" | sshd 'f=/data/afterparty/config; k=$(cat); grep -v "^UPDATE_PUBKEY=" $f > $f.new; echo "$k" >> $f.new; chmod 600 $f.new; mv $f.new $f'
    ok "update key set" "Update-Schlüssel gesetzt"
  fi
  # dasselbe für --ha/--solo; afterpartyd liest die Wahl beim Start
  if [ ! -f "$STAGE/data/config" ] && [ -n "$USE" ]; then
    sed 's/ \(.*\)/="\1"/' "$STAGE/use" | sshd 'f=/data/afterparty/config; n=$(cat); k=$(echo "$n" | cut -d= -f1); cp $f $f.new
      for x in $k; do grep -v "^$x=" $f.new > $f.new2; mv $f.new2 $f.new; done
      echo "$n" >> $f.new; chmod 600 $f.new; mv $f.new $f; p=$(cat /run/afterparty-svc-afterpartyd.pid 2>/dev/null); [ -z "$p" ] || kill "$p"'
  fi
fi

# ====================================================================== reboot and verification
if [ $DRY = 0 ]; then
  say "Step 12: restart" "Schritt 12: Neustart"
  note "A restart makes sure everything starts cleanly from scratch (this also tests that the speaker comes up on its
own). It takes about 3 minutes; the services start about 90 seconds after the speaker is back." \
       "Ein Neustart stellt sicher, dass alles sauber von vorn startet (und testet, dass der Lautsprecher von selbst hochkommt).
Das dauert etwa 3 Minuten; die Dienste starten etwa 90 Sekunden nach dem Hochfahren."
  if [ "$REBOOT" = 1 ] && ask_yn "Restart the speaker now?" "Lautsprecher jetzt neu starten?" y; then
    # der Lautsprecher schließt die Verbindung beim Neustart nicht: ohne Grenze wartet ssh minutenlang
    ssh_opts
    timeout 15 ssh "${OPTS[@]}" -o ServerAliveInterval=3 -o ServerAliveCountMax=2 "${SSH_ID[@]}" root@"$IP" \
      '/bin/reboot' </dev/null >/dev/null 2>&1 || true
    info "The speaker restarts. This usually takes 2 to 3 minutes; if it is not back in time I say what to do." \
         "Der Lautsprecher startet neu. Das dauert meist 2 bis 3 Minuten; ist er dann nicht da, sage ich, was zu tun ist."
    sleep 40
    if wait_speaker 480; then
      ok "the speaker is back at $IP; its services start now (about one more minute)" \
         "der Lautsprecher ist wieder da ($IP); seine Dienste starten jetzt (etwa eine Minute)"
      sleep 70
    else RESULT=lost; fi
  else
    info "No restart. The services are running, but a restart is recommended soon (the audio chain with the visualizer tap is only used by services started afterwards)." "Kein Neustart. Die Dienste laufen, ein Neustart wird aber bald empfohlen (die Tonkette mit dem Visualizer-Abgriff nutzen erst später gestartete Dienste)."
  fi
  if [ $RESULT = ok ]; then
    say "Step 13: checking" "Schritt 13: Prüfung"
    ./scripts/verify-install.sh --ip "$IP" --key "$KEY" || RESULT=problems
  fi
fi
if [ "$RESULT" = lost ]; then
  say "The speaker did not come back" "Der Lautsprecher ist nicht zurückgekommen"
  info "Everything is installed, but after the restart I could not find the speaker at $IP or elsewhere in that network.
  1. Look at the light ring and wait a few minutes; if nothing happens, unplug the speaker and plug it in again.
  2. Look up its address in your router.
  3. Check it: scripts/verify-install.sh --ip <address> --key $KEY" \
"Alles ist installiert, aber nach dem Neustart war der Lautsprecher weder an $IP noch sonst in diesem Netz zu finden.
  1. Auf den Leuchtring sehen und ein paar Minuten warten; tut sich nichts, Strom abziehen und wieder anstecken.
  2. Seine Adresse im Router nachsehen.
  3. Prüfen: scripts/verify-install.sh --ip <Adresse> --key $KEY"
  exit 4
fi

# ====================================================================== settings of the web interface
# tls_wanted: HTTPS in der gesendeten config oder in den Einstellungen gewünscht? Dann nie HTTP (TLS_WANTED=1).
tls_wanted(){
  TLS_WANTED=0
  # bewusst weit gefasst (jede Zeile mit WEB_TLS und on/acme): im Zweifel gilt HTTPS als gewünscht
  [ -f "$STAGE/data/config" ] && grep -Eq '^[[:space:]]*(export[[:space:]]+)?WEB_TLS=.*(on|acme)' "$STAGE/data/config" && TLS_WANTED=1
  python3 -I -c 'import json,sys; m=(json.load(open(sys.argv[1])).get("https") or {}).get("mode"); sys.exit(m not in ("on","acme"))' \
    "$SETTINGS" 2>/dev/null && TLS_WANTED=1
  return 0
}
# web_tls_opts: Verbindung für configure.sh in TLSOPT. Die HTTPS-Art fragt der Lautsprecher selbst ab
# ("afterpartyd -web-tls": derselbe Leser wie beim Start des Dienstes, keine zweite Auswertung hier).
# HTTP nur, wenn SSH geantwortet hat, die Art genau "off" ist und HTTPS nirgends gewünscht ist; alles andere (auch
# ein Fehler) heißt HTTPS mit dem per SSH geholten Zertifikat, öffentlicher Schlüssel festgenagelt.
# 0: festgelegt; 1: kein Zertifikat oder keine Antwort, später noch einmal; 2: nicht senden.
web_tls_opts(){
  local out mode port
  TLSOPT=()
  out=$(sshd '/data/afterparty/bin/afterpartyd -web-tls' 2>/dev/null) || out=""
  read -r mode port <<<"$out" || :
  if [ "$mode" = off ] && [ "$port" != "" ]; then
    [ "$TLS_WANTED" = 1 ] && return 2
    return 0
  fi
  [ "$mode" = acme ] && return 2   # Let's Encrypt: kein eigenes Zertifikat zum Festnageln
  case $port in ''|*[!0-9]*) port=443 ;; esac
  sshd 'cat /data/afterparty/web-tls.crt' > "$STAGE/web-tls.crt" 2>/dev/null && [ -s "$STAGE/web-tls.crt" ] || return 1
  TLSOPT=(--cert "$STAGE/web-tls.crt" --fallback-port "$port")   # zuerst HTTPS am HTTP-Port 80
  return 0
}
if [ -n "$SETTINGS" ] && [ $PAGE_OFF = 1 ]; then
  warn "the speaker's web page is off: --settings not applied" "die Weboberfläche des Lautsprechers ist aus: --settings nicht übernommen"
elif [ -n "$SETTINGS" ]; then
  say "Step 14: settings of the web interface" "Schritt 14: Einstellungen der Weboberfläche"
  if [ -z "$WEBPASS" ]; then
    warn "no web password known: settings not applied (later: scripts/configure.sh --ip $IP --settings $SETTINGS)" \
         "kein Web-Passwort bekannt: Einstellungen nicht übernommen (später: scripts/configure.sh --ip $IP --settings $SETTINGS)"
  elif [ $DRY = 1 ]; then echo "[dry-run] scripts/configure.sh --ip $IP --settings $SETTINGS"
  else
    applied=0
    tls_wanted
    for _ in $(seq 1 "${AFTERPARTY_SETTINGS_TRIES:-20}"); do
      r=0; web_tls_opts || r=$?
      [ $r = 1 ] && { sleep 6; continue; }
      if [ $r = 2 ]; then
        warn "HTTPS is requested (config or settings) but off on the speaker: the password is not sent over plain HTTP" \
             "HTTPS ist gewünscht (Einstellungen), auf dem Lautsprecher aber aus: das Passwort geht nicht unverschlüsselt"
        break
      fi
      if AFTERPARTY_WEB_PASSWORD=$WEBPASS ./scripts/configure.sh --ip "$IP" --settings "$SETTINGS" "${TLSOPT[@]}"; then applied=1; break; fi
      sleep 6
    done
    [ $applied = 1 ] || warn "settings not applied: scripts/configure.sh --ip $IP --settings $SETTINGS" \
                             "Einstellungen nicht übernommen: scripts/configure.sh --ip $IP --settings $SETTINGS"
  fi
fi

# ====================================================================== SSH off again
# shellcheck source=scripts/ssh-off.sh
. scripts/ssh-off.sh

# ====================================================================== done
if [ $RESULT = ok ]; then say "Done" "Fertig"; else say "Installed, with problems" "Installiert, mit Problemen"; fi
if [ "$LINK_OFF" = 0 ] && [ $SETUPNET = 1 ]; then
  info "Home Assistant: open Settings > Devices & services. The speaker is found over Bluetooth: click Add, choose your
Wi-Fi and enter the Wi-Fi password. Home Assistant needs Bluetooth near it." \
"Home Assistant: Einstellungen > Geräte & Dienste öffnen. Der Lautsprecher wird über Bluetooth gefunden: auf Hinzufügen
klicken, WLAN und WLAN-Passwort eingeben. Home
Assistant braucht dafür Bluetooth in seiner Nähe."
elif [ "$LINK_OFF" = 0 ]; then
  info "Home Assistant: open Settings > Devices & services. The speaker is listed there as discovered: click Add and
follow the steps. Not listed? Add the ESPHome integration by hand with the address $IP." \
"Home Assistant: Einstellungen > Geräte & Dienste öffnen. Der Lautsprecher steht dort unter den entdeckten Geräten:
auf Hinzufügen klicken und den Schritten folgen. Steht er nicht da? Die ESPHome-Integration von Hand mit der Adresse
$IP hinzufügen."
fi
if [ "$PAGE_OFF" = 1 ]; then
  info "The speaker's own web page is off. The switch 'Web page' in Home Assistant turns it on and shows its password." \
       "Die eigene Weboberfläche des Lautsprechers ist aus. Der Schalter „Web page“ in Home Assistant schaltet sie ein und zeigt ihr Passwort."
else
  if [ $WEBPASS_SHOW = 1 ]; then WEBPW=$(t "user admin, password $WEBPASS" "Benutzer admin, Passwort $WEBPASS")
  else WEBPW=$(t "user admin; forgot the password? scripts/set-web-password.sh" "Benutzer admin; Passwort vergessen? scripts/set-web-password.sh"); fi
  info "Web page: http://$IP/  $WEBPW" "Weboberfläche: http://$IP/  $WEBPW"
fi
printf 'Speaker address: %s\n' "$IP"   # feste Zeile, auch auf Deutsch: andere Programme lesen sie
apps=$(playing_apps)
info "Play music: pick the speaker by its name in the app: $apps.
Bluetooth: press the speaker's Bluetooth button briefly, then pair it on your phone within 5 minutes.
$LOGIN
Remove again: ./uninstall.sh. Never use /data/afterparty/disable-hook for that: after a restart there would be no way
in over the network." \
"Musik: den Lautsprecher in der App über seinen Namen wählen: $apps.
Bluetooth: den Bluetooth-Knopf am Lautsprecher kurz drücken und ihn innerhalb von 5 Minuten am Handy koppeln.
$LOGIN
Wieder entfernen: ./uninstall.sh. Dafür nie /data/afterparty/disable-hook nehmen: Nach einem Neustart gäbe es übers
Netz keinen Weg mehr hinein."
if [ $RESULT != ok ]; then
  warn "installed, but the check above found problems (lines with MISSING). Check again in a few minutes: scripts/verify-install.sh --ip $IP --key $KEY" \
       "installiert, aber die Prüfung oben hat Probleme gefunden (Zeilen mit MISSING). In ein paar Minuten noch einmal prüfen: scripts/verify-install.sh --ip $IP --key $KEY"
  exit 4
fi
