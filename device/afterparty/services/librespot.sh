#!/bin/sh
# title: Spotify Connect
# title-en: Spotify Connect
# group: spotify
# process: librespot
# ports: tcp 57500
# requires: librespot aplay
# default: on
# uses: DEVICE_NAME
# Spotify Connect (librespot 0.8, statisch). Ausgabe: aplay des Geräts -> ALSA "afterparty_spotify" (Quellen-Regler) -> "afterparty_music"
# (softvol "Afterparty Music" -> dmix -> DSP, 48 kHz; siehe asound-music.conf). Zugangsdaten nach der ersten Kopplung im Cache.
# Der Cache hält nur Zugangsdaten und Lautstärke: Audiodaten legte librespot ohne Grenze auf /data ab, bis Updates und
# Einstellungen keinen Platz mehr fanden. Früher gespeicherte Audiodaten (files/) räumt der Start weg.
# Lautstärke: "--volume-ctrl fixed" dämpft nicht (Patch beim Build); den Regler der Spotify-App setzt afterpartyd über
# audio-ui, so gelten Drehrad und App gemeinsam. --onevent meldet Wiedergabe, Titel und Lautstärke an afterpartyd.
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
export ALSA_CONFIG=$D/asound-music.conf
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
rm -rf $D/librespot-cache/files
# Spotify-Anmeldung (credentials.json) nur für root: auch neue Dateien des Caches
umask 077
mkdir -p $D/librespot-cache && chmod 700 $D/librespot-cache
[ -f $D/librespot-cache/credentials.json ] && chmod 600 $D/librespot-cache/credentials.json
# eigener Rechnername statt "podium", das jeder Lautsprecher trägt (ownhost.go)
exec alsa-quiet "$D/bin/afterpartyd" -own-host librespot \
  --name "$NAME" --device-type speaker --bitrate 320 \
  --backend subprocess --device "aplay -q -D afterparty_spotify -f S16_LE -r 44100 -c 2 -t raw" \
  --cache $D/librespot-cache --disable-audio-cache --zeroconf-port 57500 \
  --volume-ctrl fixed --initial-volume 100 \
  --onevent "$D/bin/afterpartyd -source-event spotify"
