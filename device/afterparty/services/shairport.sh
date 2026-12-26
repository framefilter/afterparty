#!/bin/sh
# title: AirPlay
# title-en: AirPlay
# group: airplay
# process: shairport-sync
# ports: tcp 5000, udp 6001:6011
# requires: shairport-sync
# default: on
# uses: DEVICE_NAME, AIRPLAY_PASSWORD
# AirPlay-Empfänger (shairport-sync 5.6.3, AirPlay 1): iPhone, iPad und Mac spielen auf Afterparty. Ausgabe über ALSA
# "afterparty_airplay" (Quellen-Regler, dann wie alle Musikdienste), mDNS über das eingebaute tinysvcmdns.
# Abschalten: Weboberfläche (Einstellungen > Dienste) oder SERVICE_AIRPLAY="off" (alt: AIRPLAY="off"); dann startet der
# Hook den Dienst nicht und schließt seine Ports.
# Lautstärke: shairport dämpft nicht selbst (ignore_volume_control); den Regler des iPhones meldet es an afterpartyd, das
# ihn über audio-ui setzt (wie Drehrad und Bluetooth). Wiedergabe-Beginn/-Ende und Titel (Metadaten-Pipe) gehen
# ebenfalls an afterpartyd ("Läuft gerade", Quellen-Regel).
# AIRPLAY_PASSWORD (optional): Sender müssen dieses Passwort eingeben; sonst kann jeder im LAN abspielen.
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
NAME=$(printf '%s' "${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}" | tr -d '"\\')
PW=$(printf '%s' "${AIRPLAY_PASSWORD:-}" | tr -d '"\\')
PWLINE=""; [ -n "$PW" ] && PWLINE="  password = \"$PW\";"
EV=$D/bin/afterpartyd
export ALSA_CONFIG=$D/asound-music.conf
# die Konfiguration enthält das Passwort: neue Datei mit 600 (mktemp), dann über die alte geschoben; so wird auch eine
# lesbare Datei eines früheren Starts ersetzt
CONF=${AFTERPARTY_RUN:-/run}/shairport-sync.conf
TMP=$(mktemp "$CONF.XXXXXX") || exit 1
cat > "$TMP" <<CFG
general = {
  name = "$NAME";
$PWLINE
  mdns_backend = "tinysvcmdns";
  ignore_volume_control = "yes";
  run_this_when_volume_is_set = "$EV -source-event airplay volume";
};
sessioncontrol = {
  run_this_before_play_begins = "$EV -source-event airplay playing";
  run_this_after_play_ends = "$EV -source-event airplay idle";
  wait_for_completion = "no";
};
metadata = {
  enabled = "yes";
  include_cover_art = "no";
  pipe_name = "${AFTERPARTY_RUN:-/run}/shairport-sync-metadata";
};
alsa = { output_device = "afterparty_airplay"; };
CFG
mv -f "$TMP" "$CONF" || exit 1
# eigener Rechnername statt "podium", das jeder Lautsprecher trägt (ownhost.go)
exec alsa-quiet "$D/bin/afterpartyd" -own-host shairport-sync -c "$CONF"
