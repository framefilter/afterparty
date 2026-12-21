#!/bin/sh
# title: Cast
# group: cast
# process: castrecv
# ports: tcp 8009, tcp 8008, tcp 8443
# requires: castrecv
# default: off
# uses: DEVICE_NAME
# Cast-Empfänger (Chromecast Audio, nachgebildet; src/castrecv). Sichtbar unter dem Gerätenamen für
# Sender ohne Geräteprüfung durch Google (Music Assistant, Home Assistant, VLC). Ports 8009 (TLS),
# 8008/8443 (eureka_info) in $AFTERPARTY_DIR/ports.local freigegeben. Ausgabe wie die anderen
# Musikdienste über ALSA ("afterparty_cast", Quellen-Regler); die Lautstärke führt afterpartyd (lokaler Bus).
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
export ALSA_CONFIG=$D/asound-music.conf
exec castrecv -name "$NAME" -device afterparty_cast -iface "${WIFI_IFACE:-wlan0}"
