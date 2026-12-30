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
AS=""; BIN=snapclient; V=$D/bin/snapcast-volume
# SNAPCAST_UID: without root, snapclient and its aplay
U=$(player-user SNAPCAST_UID)
if [ -n "$U" ]; then
  P=${AFTERPARTY_RUN:-/run}/afterparty-players/snapcast; F=$P-home/pcm
  chain-copy "$P" "$U" snapclient snapcast-volume event || exit 1
  export ALSA_CONFIG=$P/asound-music.conf HOME=$P-home AFTERPARTY_EVENT="${P%/*}/bin/afterpartyd"; cd "$HOME" || exit 1
  AS="afterpartyd -run-as $U"; BIN=$P/bin/snapclient; V=$P/bin/snapcast-volume
fi
# When snapclient ended before it wrote anything, its aplay still waits for a writer: opening the pipe for a moment ends it.
# Otherwise every failed start would leave one more behind.
# The pipe is made, opened and removed as the player's user: root does nothing in its folder.
# shellcheck disable=SC2016,SC2086
$AS sh -c '[ ! -p "$1" ] || : <> "$1"; rm -f "$1"; mkfifo "$1"' sh "$F" || exit 1
# shellcheck disable=SC2016,SC2086
$AS sh -c 'exec aplay -q -D afterparty_snapcast -f S16_LE -r 48000 -c 2 -t raw < "$1"' sh "$F" &
# shellcheck disable=SC2086
exec alsa-quiet $AS "$BIN" --host "${SNAPCAST_SERVER%:*}" --port "$(case $SNAPCAST_SERVER in *:*) echo "${SNAPCAST_SERVER##*:}" ;; *) echo 1704 ;; esac)" \
  --hostID "$MAC" --player "file:filename=$F" --mixer "script:$V" --logsink stderr
