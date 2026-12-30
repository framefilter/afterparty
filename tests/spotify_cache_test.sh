#!/bin/sh
# device/afterparty/services/librespot.sh: der Cache behält nur Zugangsdaten und Lautstärke. Audiodaten legte librespot
# ohne Grenze auf /data ab (126 MB Flash beim Invoke): jeder gehörte Titel blieb liegen, bis Updates und Einstellungen
# keinen Platz mehr fanden. Schon gespeicherte Audiodaten räumt der Start weg, die Zugangsdaten bleiben.
#   sh tests/spotify_cache_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/d/bin" "$T/r" "$T/d/librespot-cache/files/87"
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
printf '#!/bin/sh\nfor a; do echo "$a"; done > "%s/args"; umask > "%s/umask"\n' "$T" "$T" > "$T/d/bin/librespot"
chmod 755 "$T/d/bin/librespot"
printf '#!/bin/sh\nif [ "$1" = -run-as ]; then echo "$*" >> "%s/runas"; shift 2; exec "$@"; fi\n[ "$1" = -own-host ] || exit 9\nshift; echo own-host > "%s/own"\nexec "$@"\n' "$T" "$T" > "$T/d/bin/afterpartyd"; chmod 755 "$T/d/bin/afterpartyd"
cp "$ROOT/device/afterparty/bin/alsa-quiet" "$ROOT/device/afterparty/bin/player-user" "$ROOT/device/afterparty/bin/chain-copy" "$T/d/bin/"   # wie in der Installation
echo '{}' > "$T/d/librespot-cache/credentials.json"; chmod 644 "$T/d/librespot-cache/credentials.json"; chmod 755 "$T/d/librespot-cache"
echo 50 > "$T/d/librespot-cache/volume"
head -c 4096 /dev/zero > "$T/d/librespot-cache/files/87/titel"
: > "$T/d/config"
AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r sh "$ROOT/device/afterparty/services/librespot.sh"
check "librespot startet unter eigenem Rechnernamen (nicht \"podium\")" '[ -s "$T/own" ]'
check "librespot gestartet, Cache-Verzeichnis wie bisher" 'grep -qx -- "--cache" "$T/args" && grep -qx "$T/d/librespot-cache" "$T/args"'
check "keine Audiodaten im Cache (--disable-audio-cache)" 'grep -qx -- "--disable-audio-cache" "$T/args"'
check "gespeicherte Audiodaten entfernt" '[ ! -e "$T/d/librespot-cache/files" ]'
check "Zugangsdaten und Lautstärke bleiben" '[ -s "$T/d/librespot-cache/credentials.json" ] && [ "$(cat "$T/d/librespot-cache/volume")" = 50 ]'
# Spotify-Anmeldung nur für root lesbar, auch wenn $D einmal nicht 0700 sein sollte; neue Dateien ebenso
check "Cache nur für root (700, Anmeldung 600)" '[ "$(stat -c %a "$T/d/librespot-cache")" = 700 ] && [ "$(stat -c %a "$T/d/librespot-cache/credentials.json")" = 600 ]'
check "librespot startet mit umask 077" '[ "$(cat "$T/umask")" = 0077 ]'

# SPOTIFY_UID: its own user, on a copy of the login that is written as that user; root's stays as it is
: > "$T/d/asound-music.conf"; P=$T/r/afterparty-players
sp(){ AFTERPARTY_SPOTIFY_UID=10955 AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r sh "$ROOT/device/afterparty/services/librespot.sh"; }
echo '{"login":1}' > "$T/d/librespot-cache/credentials.json"; sp
check "own user" 'grep -q "^-run-as 10955 $P/spotify/bin/librespot --name" "$T/runas" && grep -qx -- "$P/spotify-home" "$T/args"'
check "login and volume copied, written as that user" 'grep -q "^-run-as 10955 sh -c .*$P/spotify-home/credentials.json$" "$T/runas" && grep -q login "$P/spotify-home/credentials.json" && [ "$(stat -c %a "$P/spotify-home/credentials.json")" = 600 ] && [ "$(cat "$P/spotify-home/volume")" = 50 ]'
check "events through the copy in the common folder" 'grep -qx -- "$P/bin/afterpartyd -source-event spotify" "$T/args" && ! grep -q "$T/d/" "$T/args"'
rm "$T/d/librespot-cache/credentials.json"; sp
check "login gone (erased, other backup): the copy goes too" '[ ! -e "$P/spotify-home/credentials.json" ]'
exit $fail
