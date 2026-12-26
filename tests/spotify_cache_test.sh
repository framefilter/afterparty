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
printf '#!/bin/sh\n[ "$1" = -own-host ] || exit 9\nshift; echo own-host > "%s/own"\nexec "$@"\n' "$T" > "$T/d/bin/afterpartyd"; chmod 755 "$T/d/bin/afterpartyd"
cp "$ROOT/device/afterparty/bin/alsa-quiet" "$T/d/bin/"   # wie in der Installation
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
exit $fail
