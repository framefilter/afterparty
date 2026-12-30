#!/bin/sh
# title: Cast
# title-en: Cast
# group: cast
# process: castrecv
# ports: tcp 8009, tcp 8008, tcp 8443
# requires: castrecv
# default: off
# uses: DEVICE_NAME CAST_PLAYER_UID
# Cast-Empfänger (Chromecast Audio, nachgebildet; src/castrecv). Sichtbar unter dem Gerätenamen für
# Sender ohne Geräteprüfung durch Google (Music Assistant, Home Assistant, VLC). Ports 8009 (TLS),
# 8008/8443 (eureka_info) in $AFTERPARTY_DIR/ports.local freigegeben. Ausgabe wie die anderen
# Musikdienste über ALSA ("afterparty_cast", Quellen-Regler); die Lautstärke führt afterpartyd (lokaler Bus).
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
export ALSA_CONFIG=$D/asound-music.conf
U=$(player-user CAST_PLAYER_UID)
[ -n "$U" ] || exec castrecv -name "$NAME" -device afterparty_cast -iface "${WIFI_IFACE:-wlan0}"

# CAST_PLAYER_UID: gst-launch ohne root. $D ist nur für root lesbar (Schlüssel, Zugangsdaten): der Player bekommt eine
# lesbare Kopie der Tonkette (asound-music.conf, output.conf, LADSPA- und bluealsa-Plugin) in $P, Pfade umgeschrieben.
P=${AFTERPARTY_RUN:-/run}/afterparty-players/cast
chain-copy "$P" "$U" || exit 1
export ALSA_CONFIG=$P/asound-music.conf
exec castrecv -name "$NAME" -device afterparty_cast -iface "${WIFI_IFACE:-wlan0}" -player-uid "$U" -player-home "$P-home"
