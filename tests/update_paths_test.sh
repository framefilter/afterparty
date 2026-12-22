#!/bin/sh
# Jede Datei der Pakete (invoke, generic), wie scripts/assemble.sh sie zusammenstellt, muss ein Update aus der
# Weboberfläche annehmen (allowedUpdatePath in src/afterpartyd/update.go). Programme sind Attrappen.
#   sh tests/update_paths_test.sh
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/repo"
cp -r "$ROOT/scripts" "$ROOT/device" "$ROOT/targets" "$ROOT/THIRD_PARTY.md" "$T/repo/" && mkdir -p "$T/repo/tools" && cp "$ROOT/tools/version.sh" "$T/repo/tools/"
cd "$T/repo"
touch_x(){ for f in "$@"; do mkdir -p "$(dirname "$f")"; echo x > "$f"; done; }
touch_x build/dropbear/dropbearmulti build/librespot/librespot build/gmrender/gmediarender \
  build/sendspin/sendspin-player build/sendspin-cpp/sendspin-cli build/castrecv/castrecv build/btagent/btagent build/afterpartyd/afterpartyd \
  build/shairport/shairport-sync build/shairport/alac.commit build/snapclient/snapclient build/wake/SOURCE build/wake/hey_jarvis.json build/wake/hey_jarvis.tflite \
  build/bluez/bluetoothd build/bluez/bluealsa build/bluez/bluealsa-aplay build/bluez/hciconfig build/bluez/hcitool \
  build/bluez/lib/libsbc.so.1 build/bluez/libasound_module_pcm_bluealsa.so \
  build/viztap/afterparty-viz-tap.so build/viztap/afterparty-eq.so \
  build/generic-amd64/afterpartyd build/generic-amd64/castrecv build/generic-amd64/btagent \
  build/generic-amd64/afterparty-viz-tap.so build/generic-amd64/afterparty-eq.so
chmod +x build/generic-amd64/*
bash scripts/assemble.sh "$T/invoke" --target invoke >/dev/null
bash scripts/assemble.sh "$T/generic" --target generic --arch amd64 >/dev/null
: > "$T/list"
for p in invoke generic; do (cd "$T/$p" && find . -type f) >> "$T/list"; done
# Jede Zeile der .remove beider Pakete muss die Go-Prüfung und removelist (apply-update.sh) passieren
: > "$T/remove"
for p in invoke generic; do cat "$T/$p/.remove" >> "$T/remove"; done
sed -n '/^removelist(){/,/^}/p' "$ROOT/device/afterparty/apply-update.sh" > "$T/removelist.sh"
log(){ echo "$*"; }
. "$T/removelist.sh"
cp "$T/remove" "$T/.remove"
(cd "$T" && removelist > "$T/kept" 2>&1)
[ "$(grep -c . "$T/remove")" = "$(grep -c '^\./' "$T/kept")" ] || { echo "FEHLER removelist überspringt Zeilen der .remove:"; grep -v '^\./' "$T/kept"; exit 1; }
# Programme unter den Namen vor der Umbenennung (Dezember 2026) entfallen mit dem Update (Rückfall: aus .prev)
for f in bin/leuchtfeuerd services/leuchtfeuerd.sh lib/ladspa/leuchtfeuer-viz-tap.so lib/ladspa/leuchtfeuer-eq.so lib/leuchtfeuer-manifest.sha256; do
  grep -qx "$f" "$T/invoke/.remove" || { echo "FEHLER .remove ohne $f"; exit 1; }
done
cd "$ROOT/src/afterpartyd"
AFTERPARTY_REMOVE_LIST="$T/remove" AFTERPARTY_PACKAGE_LIST="$T/list" go test -count=1 -run "TestPackageFilesAllowed|TestPackageRemoveAllowed" .
