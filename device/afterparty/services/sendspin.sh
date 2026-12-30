#!/bin/sh
# title: Sendspin
# title-en: Sendspin
# group: sendspin
# process: sendspin-cli
# ports:
# requires: sendspin-cli|sendspin-player
# default: on
# uses: DEVICE_NAME SENDSPIN_SERVER SENDSPIN_CLIENT SENDSPIN_UNPAIRED SENDSPIN_VOLUME SENDSPIN_UID
# Sendspin-Player für Music Assistant: sendspin-cli (sendspin-cpp, aktuelle Spezifikation). sendspin-go nur mit
# SENDSPIN_CLIENT="go" in $AFTERPARTY_DIR/config (Rückweg), wenn sendspin-cli fehlt oder
# ohne SENDSPIN_SERVER: sendspin-cli ist ohne mDNS gebaut und findet den Server nur über die feste Angabe "host:8927"
# (mDNS-Suche klappt über manche Router zwischen WLAN und LAN ohnehin nicht). Der Player verbindet sich selbst.
# Ausgabe über das ALSA-Standardgerät, das asound-music.conf mit AFTERPARTY_SRC=sendspin auf "afterparty_sendspin"
# (Quellen-Regler) legt; höchstens 48 kHz/24 bit (DSP läuft mit 48 kHz, spart Resampling).
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
# erst mit einer Adresse im WLAN: ohne Netz sucht sendspin-go ohne Pause nach einem Server und lastet den Lautsprecher aus
[ "${1:-}" = online ] || exec afterpartyd -on-wifi sh "$0" online
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
export ALSA_CONFIG=$D/asound-music.conf AFTERPARTY_SRC=sendspin
client=cpp
if [ "${SENDSPIN_CLIENT:-}" = go ] || [ -z "$SENDSPIN_SERVER" ] || ! command -v sendspin-cli >/dev/null 2>&1; then
  client=go
fi
# Wechsel des Players: sendspin-cli meldet sich mit einer anderen Kennung (aus dem eigenen Schlüssel). Music Assistant
# 2.11 macht daraus einen zweiten Player, auch nach Warten; zusammenführen einmal von Hand (FORK_NOTES.md).
# Eine Lautstärke (Vorgabe): die von Music Assistant ist die des Geräts, der Player spielt voll und afterpartyd gleicht
# über den Steuer-Socket ab (sendspin_volume.go). SENDSPIN_VOLUME="own": eine eigene Verstärkung im Player wie bei Upstream
R=${AFTERPARTY_RUN:-/run}
GOCTL=$R/sendspin-player
U=$(player-user SENDSPIN_UID)
AS=""; ME=$(id -u)
SSP=${AFTERPARTY_SENDSPIN_HOME:-$(dirname "$D")/afterparty-sendspin}
# ctl_dir MODUS [GRUPPE]: Das Steuer-Verzeichnis gehört immer root. Ist es nicht genau so, wie root es anlegt (Verweis,
# anderer Besitzer, andere Rechte oder Gruppe), wird es beiseite gelegt, nie wiederverwendet und nie hinein gelöscht.
ctl_dir(){
  want="$ME $1"; [ "$ME" = 0 ] && want="$want ${2:-0}"
  fmt='%u %a'; [ "$ME" = 0 ] && fmt='%u %a %g'
  if [ -L "$CTL" ] || { [ -e "$CTL" ] && [ "$(stat -c "$fmt" "$CTL")" != "$want" ]; }; then
    mv "$CTL" "$CTL.stale-$$" && echo "sendspin: $CTL was not as expected, moved to $CTL.stale-$$" >&2
  fi
  [ -d "$CTL" ] || { mkdir -p "$R" && mkdir -m "$1" "$CTL"; } || exit 1
  [ -z "${2:-}" ] || chgrp "$2" "$CTL" 2>/dev/null
}
# sendspin-cli's keys and pairings are one file. Players without root have their own ($UST); $DST is the one of the starts as
# root: sound to a Bluetooth speaker, SENDSPIN_UID="root", an older version after going back. Both are kept the same, so
# the player in Music Assistant stays the same. $SSP/.synced: the file as it was when both were last the same.
ssp_ours(){ [ ! -L "$SSP" ] && [ -d "$SSP" ] && [ "$(stat -c '%u %a' "$SSP")" = "$ME 711" ]; }
K=.local/state/sendspin-cli; UST=$SSP/home/$K/state; DST=$D/sendspin-cli/$K/state
# root_newer: did root play last? Its file has changed since then, or there was never a user (SENDSPIN_UID not set by hand)
root_newer(){
  [ -s "$DST" ] || return 1
  if [ -e "$SSP/.synced" ]; then ! cmp -s "$DST" "$SSP/.synced"; else case ${SENDSPIN_UID:-} in [1-9]*) return 1 ;; esac; fi
}
synced(){ [ ! -s "$DST" ] || { cp "$DST" "$SSP/.synced.new" && chmod 600 "$SSP/.synced.new" && mv -f "$SSP/.synced.new" "$SSP/.synced"; }; }
# to_user: root's file to the user, written as that user; on the disk before anything relies on it (power loss)
to_user(){
  # shellcheck disable=SC2016
  afterpartyd -run-as "$o" sh -c 'umask 077; mkdir -p "${1%/*}" && rm -f "$1.new" && cat > "$1.new" && sync && mv -f "$1.new" "$1"' sh "$UST" < "$DST" && synced
}
# keys_sync: root reads and writes the user's file only as that user, and takes it over only if it looks as the player writes it
keys_sync(){
  o=$(stat -c %u "$SSP/home" 2>/dev/null)
  ssp_ours && [ -d "$SSP/home" ] && [ ! -L "$SSP/home" ] && [ "${o:-0}" != 0 ] || return 0
  if root_newer; then
    [ -z "$U" ] || to_user
    return 0
  fi
  mkdir -p "${DST%/*}" && t=$(mktemp "$DST.XXXXXX") || return 0
  if ! afterpartyd -read-state "$o" "$UST" > "$t" 2>/dev/null || [ ! -s "$t" ]; then
    rm -f "$t"   # missing, empty or damaged: the copy, or the player would make itself a new key
    [ -z "$U" ] || [ ! -s "$DST" ] || to_user
    return 0
  fi
  if cmp -s "$t" "$DST"; then rm -f "$t"; else sync; mv -f "$t" "$DST"; fi
  synced
}
# as_user ORDNER QUELLE (SENDSPIN_UID): der Player ohne root (er wertet Ton und Steuerdaten aus dem Netz aus). $D bleibt zu: Schlüssel und
# Kopplungen liegen in $SSP/ORDNER (gehört dem Benutzer, einmal aus $D/QUELLE übernommen, gleiche Kennung bei
# Music Assistant) in $SSP, das nur root ändern kann; die Tonkette als lesbare Kopie in $R/afterparty-players/sendspin, das
# Programm selbst als Kopie daneben. Der Steuer-Socket liegt in einem Verzeichnis von root, in dem der Benutzer nur
# anlegen darf (1730, Gruppe des Benutzers); root arbeitet nie in Verzeichnissen des Benutzers. "afterpartyd -run-as"
# gibt die Rechte unter derselben PID ab.
as_user(){
  SS=$SSP/$1
  if [ -L "$SSP" ] || { [ -e "$SSP" ] && [ "$(stat -c '%u %a' "$SSP")" != "$ME 711" ]; }; then
    mv "$SSP" "$SSP.refused-$$" && echo "sendspin: $SSP was not ours, moved to $SSP.refused-$$" >&2
  fi
  [ -d "$SSP" ] || mkdir -m 711 "$SSP"
  # erst prüfen, dann benutzen: in /data (1777) kann es nach dem Prüfen niemand außer root mehr tauschen
  (cd -P "$SSP" && [ "$(pwd -P)" = "$(cd -P "$(dirname "$SSP")" && pwd -P)/$(basename "$SSP")" ] &&
    [ "$(stat -c '%u %a' .)" = "$ME 711" ]) || { echo "sendspin: $SSP unusable" >&2; exit 1; }
  # Schlüssel eines früheren Benutzers: beiseite (root ändert nichts darin), neu aus $D übernommen
  if [ "$ME" = 0 ] && [ -d "$SS" ] && [ "$(stat -c %u "$SS")" != "$U" ]; then mv "$SS" "$SSP/.old-$1-$$"; fi
  if [ -L "$SS" ] || [ ! -d "$SS" ]; then
    rm -f "$SS"
    t=$(mktemp -d "$SSP/.new.XXXXXX") && { [ ! -d "$D/$2" ] || cp -a "$D/$2/." "$t/"; } && chmod 700 "$t" &&
      { chown -R "$U:$U" "$t" 2>/dev/null; mv "$t" "$SS"; } || exit 1
  fi
  export HOME=$SS
  chain-copy "$R/afterparty-players/sendspin" || exit 1
  mkdir -p "$R/afterparty-players/sendspin/bin" && cp "$(command -v "$BIN")" "$R/afterparty-players/sendspin/bin/" || exit 1
  chmod 755 "$R/afterparty-players/sendspin/bin" "$R/afterparty-players/sendspin/bin/$BIN"
  export ALSA_CONFIG=$R/afterparty-players/sendspin/asound-music.conf
  ctl_dir 1730 "$U"
  # ein alter Socket-Name, der kein Socket ist: beiseite (rm -f folgt keinem Verweis, löscht kein Verzeichnis)
  if [ -e "$CTL/control.sock" ] && [ ! -S "$CTL/control.sock" ]; then
    rm -f "$CTL/control.sock" 2>/dev/null || mv "$CTL/control.sock" "$CTL/.stale-$$"
  fi
  AS="afterpartyd -run-as $U"; BIN=$R/afterparty-players/sendspin/bin/$BIN
  export ALSA_QUIET_UID=$U   # -f /proc/self/fd/2 öffnet die FIFO von alsa-quiet als dieser Benutzer neu
}
rm -f "$GOCTL/control.sock"
if [ $client = go ]; then
  export HOME=$D/sendspin
  BIN=sendspin-player; CTL=$GOCTL
  if [ -n "$U" ]; then as_user go sendspin; else ctl_dir 700; fi
  # keine Albumbilder anfordern (kein Bildschirm); ältere Player ohne diese Option übergehen die Variable
  export SENDSPIN_PLAYER_NO_ARTWORK=true
  mkdir -p "$HOME"; cd "$HOME" || exit 1
  # Lautstärke (eigene Verstärkung, von Music Assistant) über Neustarts merken; ältere Player übergehen auch das
  export SENDSPIN_PLAYER_VOLUME_FILE=$HOME/volume
  # Umgebungsvariablen: ältere Player ohne diese Optionen übergehen sie
  export SENDSPIN_PLAYER_CONTROL_SOCKET=$GOCTL/control.sock # auch für Pause und Titel
  [ "${SENDSPIN_VOLUME:-}" = own ] || export SENDSPIN_PLAYER_EXTERNAL_VOLUME=true
  # Kennung: immer die Adresse des WLANs. Selbst nimmt der Player die der ersten aktiven Schnittstelle, beim Einrichten
  # die des Einrichtungsnetzes (p2p0), nach dem Neustart wlan0: Music Assistant behielte einen toten zweiten Player
  # Eine schon gespeicherte Kennung bleibt: eine andere machte wieder einen zweiten Player
  MAC=""
  # Gelesen wird die Datei von root in $D: im Verzeichnis des Benutzers könnte dort eine FIFO liegen
  grep -q '^client_id: *[^ ]' "$D/sendspin/.config/sendspin/player.yaml" 2>/dev/null ||
    MAC=$(cat "/sys/class/net/${WIFI_IFACE:-wlan0}/address" 2>/dev/null)
  # shellcheck disable=SC2086
  exec alsa-quiet -a $AS "$BIN" --daemon --name "$NAME" ${MAC:+--client-id "$MAC"} ${SENDSPIN_SERVER:+--server "$SENDSPIN_SERVER"} --max-sample-rate 48000 --max-bit-depth 24
fi
# Schlüssel und Kopplungen in $D/sendspin-cli. Gerät nach jedem Strom freigeben (Afterparty erkennt "spielt" am
# offenen Gerät). --allow-unpaired: Music Assistant lässt den Player ohne Kopplung als Gast spielen (verschlüsselt,
# nicht authentifiziert, wie sendspin-go); SENDSPIN_UNPAIRED="off": nur gekoppelte Server (Kopplung über Home
# Assistant), Vorgabe an, damit Server ohne Home Assistant weiter spielen. -f /proc/self/fd/2: ohne Protokolldatei schriebe sendspin-cli das
# Kopplungs-Token (ein Geheimnis) ins Protokoll; so nicht, mit Zeitstempeln und weiter durch den Filter von alsa-quiet.
# Nicht /dev/stderr: das fehlt auf dem Invoke, sendspin-cli legte dort eine Datei an (tmpfs) statt zu protokollieren.
# Der eigene Server-Port 8928 bleibt zu (mit -s nicht nötig). Steuer-Socket in einem Verzeichnis nur für root: über
# ihn holt afterpartyd Kennung und Pairing-Token für Home Assistant (ESPHome-API, Music Assistant koppelt damit).
CTL=$R/sendspin-cli
export HOME=$D/sendspin-cli
BIN=sendspin-cli
keys_sync
if [ -n "$U" ]; then
  as_user home sendspin-cli
  [ -e "$SSP/.synced" ] || synced
else
  ctl_dir 700
fi
mkdir -p "$HOME"; cd "$HOME" || exit 1
UNPAIRED=--allow-unpaired; [ "${SENDSPIN_UNPAIRED:-on}" = off ] && UNPAIRED=""
VOLUME=--external-volume; [ "${SENDSPIN_VOLUME:-}" = own ] && VOLUME=""
# shellcheck disable=SC2086
exec alsa-quiet -a $AS "$BIN" --name "$NAME" ${SENDSPIN_SERVER:+-s "$SENDSPIN_SERVER"} --release-device $UNPAIRED $VOLUME --control-socket "$CTL/control.sock" \
  -f /proc/self/fd/2 --audio-format flac:48000:24:2,pcm:48000:24:2
