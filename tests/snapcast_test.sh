#!/bin/sh
# device/afterparty/services/snapclient.sh: as root and as a user of its own (SNAPCAST_UID), snapclient and its aplay
#   sh tests/snapcast_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/d/bin" "$T/r"; fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
printf '#!/bin/sh\necho "$*" > "%s/args"; echo "$ALSA_CONFIG|${AFTERPARTY_EVENT:-}" >> "%s/args"\nf=""; for a; do case $a in file:filename=*) f=${a#*=} ;; esac; done\n[ -p "$f" ] && echo ton > "$f"\n' "$T" "$T" > "$T/d/bin/snapclient"
printf '#!/bin/sh\ncat > "%s/sound"\n' "$T" > "$T/d/bin/aplay"
printf '#!/bin/sh\n[ "$1" = -run-as ] || { echo "$*" > "%s/event"; exit; }\necho "$*" >> "%s/runas"; shift 2; exec "$@"\n' "$T" "$T" > "$T/d/bin/afterpartyd"
cp "$ROOT"/device/afterparty/bin/alsa-quiet "$ROOT"/device/afterparty/bin/player-user "$ROOT"/device/afterparty/bin/chain-copy "$ROOT"/device/afterparty/bin/snapcast-volume "$T/d/bin/"
chmod 755 "$T"/d/bin/*; : > "$T/d/asound-music.conf"
echo 'SNAPCAST_SERVER="music.example:1804"' > "$T/d/config"
run(){ rm -f "$T/sound" "$T/args" "$T/runas"; AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r WIFI_IFACE=lo timeout 20 sh "$ROOT/device/afterparty/services/snapclient.sh"; sleep 0.5; }
run
check "as root: server and port, sound arrives" 'grep -q "^--host music.example --port 1804 " "$T/args" && [ "$(cat "$T/sound")" = ton ] && [ ! -e "$T/runas" ]'
export AFTERPARTY_SNAPCAST_UID=10957; P=$T/r/afterparty-players
for n in first second; do
  run
  check "own user, $n start: snapclient and aplay, sound arrives" 'grep -q "^-run-as 10957 $P/snapcast/bin/snapclient " "$T/runas" && grep -q "^-run-as 10957 sh -c exec aplay" "$T/runas" && [ "$(cat "$T/sound")" = ton ]'
done
check "nothing points into the closed folder" '! grep -q "$T/d/" "$T/args"'
AFTERPARTY_EVENT=$P/bin/afterpartyd "$P/snapcast/bin/snapcast-volume" --volume 0.5 --mute false
check "volume is reported through the readable copy" 'grep -qx -- "-source-event snapcast --volume 0.5 --mute false" "$T/event"'
exit $fail
