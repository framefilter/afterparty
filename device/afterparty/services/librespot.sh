#!/bin/sh
# title: Spotify Connect
# title-en: Spotify Connect
# group: spotify
# process: librespot
# ports: tcp 57500
# requires: librespot aplay
# default: off
# Off by default: Spotify refuses librespot the audio keys of a growing number of accounts (librespot issue 1649); the app
# then connects and every track is skipped.
# uses: DEVICE_NAME SPOTIFY_UID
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
AS=""; BIN=librespot; C=$D/librespot-cache; EV=$D/bin/afterpartyd
# SPOTIFY_UID: without root. The login stays root's file in $D; librespot gets a copy in its own folder, written as its user,
# and afterpartyd brings a new login back (spotify_login.go).
U=$(player-user SPOTIFY_UID)
if [ -n "$U" ]; then
  P=${AFTERPARTY_RUN:-/run}/afterparty-players/spotify; EV=$(dirname "$P")/bin/afterpartyd
  chain-copy "$P" "$U" librespot event || exit 1
  for f in credentials.json volume; do
    # shellcheck disable=SC2016
    if [ -s "$C/$f" ]; then "$D/bin/afterpartyd" -run-as "$U" sh -c 'rm -f "$1" && cat > "$1"' sh "$P-home/$f" < "$C/$f"
    else "$D/bin/afterpartyd" -run-as "$U" rm -f "$P-home/$f"; fi || exit 1
  done
  export ALSA_CONFIG=$P/asound-music.conf HOME=$P-home; C=$P-home; cd "$C" || exit 1
  AS="$D/bin/afterpartyd -run-as $U"; BIN=$P/bin/librespot
fi
# eigener Rechnername statt "podium", das jeder Lautsprecher trägt (ownhost.go)
# shellcheck disable=SC2086
exec alsa-quiet "$D/bin/afterpartyd" -own-host $AS "$BIN" \
  --name "$NAME" --device-type speaker --bitrate 320 \
  --backend subprocess --device "aplay -q -D afterparty_spotify -f S16_LE -r 44100 -c 2 -t raw" \
  --cache "$C" --disable-audio-cache --zeroconf-port 57500 \
  --volume-ctrl fixed --initial-volume 100 \
  --onevent "$EV -source-event spotify"
