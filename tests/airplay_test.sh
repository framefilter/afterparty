#!/bin/sh
# device/afterparty/services/shairport.sh: AIRPLAY_PASSWORD landet als Passwort in der Konfiguration von shairport-sync
# (ohne Anführungszeichen und Backslash, die Datei nur für root lesbar); ohne Eintrag kein Passwort.
#   sh tests/airplay_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/d/bin" "$T/r"
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
printf '#!/bin/sh\ncp "$2" "%s/out"\n' "$T" > "$T/d/bin/shairport-sync"
chmod 755 "$T/d/bin/shairport-sync"
printf '#!/bin/sh\nif [ "$1" = -run-as-rt ]; then echo "$*" > "%s/runas"; shift 2; exec "$@"; fi\n[ "$1" = -own-host ] || exit 9\nshift; echo own-host > "%s/own"\nexec "$@"\n' "$T" "$T" > "$T/d/bin/afterpartyd"; chmod 755 "$T/d/bin/afterpartyd"
cp "$ROOT/device/afterparty/bin/alsa-quiet" "$ROOT/device/afterparty/bin/player-user" "$ROOT/device/afterparty/bin/chain-copy" "$T/d/bin/"   # wie in der Installation
run(){ AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r sh "$ROOT/device/afterparty/services/shairport.sh"; }

printf 'AIRPLAY_PASSWORD="ge\\"h\\\\eim"\n' > "$T/d/config"
: > "$T/r/shairport-sync.conf"; chmod 644 "$T/r/shairport-sync.conf" # von einem früheren Start, lesbar für alle
run
check "Passwort gesetzt, ohne Anführungszeichen und Backslash" 'grep -q "^  password = \"geheim\";$" "$T/out"'
check "shairport-sync startet unter eigenem Rechnernamen (nicht \"podium\")" '[ -s "$T/own" ]'
check "Konfiguration nur für root lesbar" '[ "$(stat -c %a "$T/r/shairport-sync.conf")" = 600 ]'

: > "$T/d/config"
run
check "ohne AIRPLAY_PASSWORD kein Passwort" '! grep -q password "$T/out"'

# AIRPLAY_UID: its own user, with leave for real-time priority; the password readable only for that user; events through
# the readable copy of afterpartyd
printf 'AIRPLAY_PASSWORD="geheim"\n' > "$T/d/config"; : > "$T/d/asound-music.conf"
AFTERPARTY_AIRPLAY_UID=10956 run; P=$T/r/afterparty-players
check "own user, allowed real-time priority" 'grep -q "^-run-as-rt 10956 $P/airplay/bin/shairport-sync -c $P/airplay/shairport-sync.conf$" "$T/runas"'
check "configuration not readable for others" '[ "$(stat -c %a "$P/airplay/shairport-sync.conf")" = 600 ] && grep -q geheim "$T/out"'
check "events through the copy in the common folder" 'grep -q "\"$P/bin/afterpartyd -source-event airplay playing\"" "$T/out" && ! grep -q "$T/d/" "$T/out" && [ -x "$P/bin/afterpartyd" ]'
exit $fail
