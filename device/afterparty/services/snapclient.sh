#!/bin/sh
# title: Snapcast
# title-en: Snapcast
# group: snapcast
# process: snapclient
# ports:
# requires: snapclient aplay
# default: off
# Snapcast-Client (Multiroom, synchron mit anderen Lautsprechern): verbindet sich mit dem snapserver SNAPCAST_SERVER
# (Adresse oder Name; ohne avahi keine automatische Suche). Der Datei-Player schreibt den Ton (Format des Servers,
# erwartet wird 48000:16:2) in eine Pipe, aplay spielt ihn über "afterparty_snapcast" (Quellen-Regler) ab.
# Einschalten: Weboberfläche (Einstellungen > Dienste) oder SERVICE_SNAPCAST="on". Ausgleich der Verzögerung von aplay:
# in snapweb/snapserver beim Client "Latenz" einstellen (etwa 100 ms).
# Lautstärke: snapclient dämpft nicht selbst; bin/snapcast-volume meldet den Regler an afterpartyd, das ihn mit der des
# Geräts abgleicht (über den Steuer-Port 1705 des snapservers; ist der nicht erreichbar, folgt das Gerät nur schrittweise).
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
if [ -z "$SNAPCAST_SERVER" ]; then
  echo "SNAPCAST_SERVER is not set (Settings): Snapcast waits"
  exec sleep 2147483647
fi
export ALSA_CONFIG=$D/asound-music.conf
MAC=$(tr -d : < /sys/class/net/${WIFI_IFACE:-wlan0}/address)
F=${AFTERPARTY_RUN:-/run}/snapclient.pcm
# When snapclient ended before it wrote anything, its aplay still waits for a writer: opening the pipe for a moment ends it.
# Otherwise every failed start would leave one more behind.
[ ! -p $F ] || : <> $F
rm -f $F; mkfifo $F
aplay -q -D afterparty_snapcast -f S16_LE -r 48000 -c 2 -t raw < $F &
exec alsa-quiet snapclient --host "${SNAPCAST_SERVER%:*}" --port "$(case $SNAPCAST_SERVER in *:*) echo "${SNAPCAST_SERVER##*:}" ;; *) echo 1704 ;; esac)" \
  --hostID "$MAC" --player file:filename=$F --mixer "script:$D/bin/snapcast-volume" --logsink stderr
