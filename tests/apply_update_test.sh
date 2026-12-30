#!/bin/sh
# Prüft device/afterparty/apply-update.sh: Sichern, Ersetzen (Bind-Mount-Dateien an Ort und Stelle), Entfernen, Rückfall.
#   sh tests/apply_update_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r
mkdir -p $T/d/bin $T/d/services $T/r $T/s/bin
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
echo alt > $T/d/bin/a; echo bleibt > $T/d/bin/k; echo weg > $T/d/services/volume-sync.sh
echo v1 > $T/d/VERSION; echo pod1 > $T/d/podium.conf; : > $T/d/hook.log
echo neu > $T/s/bin/a; echo frisch > $T/s/bin/n; echo pod2 > $T/s/podium.conf; echo v2 > $T/s/VERSION
echo services/volume-sync.sh > $T/s/.remove
ino=$(ls -i $T/d/podium.conf | awk '{print $1}')
ino_a=$(ls -i $T/d/bin/a | awk '{print $1}')
# Protokolle älterer Fassungen mit einem Sendspin-Pairing-Token: das Update entfernt diese Zeilen
mkdir -p $T/d/log; tk=SP:0ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGH
printf 'vorher\nI cli: Pairing token: %s\nnachher\n' $tk > $T/d/log/sendspin.log
printf 'alt\n%s\n' $tk > $T/d/log/sendspin.log.1; echo "x $tk" >> $T/d/hook.log; echo ruhig > $T/d/log/btagent.log
echo "I cli: SP:09ZX8100ABCDEFGHIJ8899KLMNOPQRSTUVWXYZ01" > $T/d/log/alt.log   # ältere Fassung, anderes Alphabet
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null
check "Pairing-Token aus alten Protokollen entfernt, der Rest bleibt" '! grep -rq "SP:0ABC\|SP:09ZX" $T/d/log $T/d/hook.log && [ "$(cat $T/d/log/sendspin.log)" = "$(printf "vorher\nnachher")" ] && grep -q alt $T/d/log/sendspin.log.1 && [ "$(cat $T/d/log/btagent.log)" = ruhig ]'
check "Entfernen vermerkt" 'grep -q "pairing token removed from log/sendspin.log" $T/d/hook.log'
check "neue Datei ersetzt" '[ "$(cat $T/d/bin/a)" = neu ] && [ "$(cat $T/d/bin/n)" = frisch ]'
check "Version" '[ "$(cat $T/d/VERSION)" = v2 ]'
check "podium.conf an Ort und Stelle (gleiche Inode)" '[ "$(cat $T/d/podium.conf)" = pod2 ] && [ "$(ls -i $T/d/podium.conf | awk "{print \$1}")" = "$ino" ]'
check "entfallene Datei entfernt" '[ ! -e $T/d/services/volume-sync.sh ]'
check "Sicherung als Hardlink (keine zweite Kopie), podium.conf kopiert" '[ "$(ls -i $T/d/.prev/bin/a | awk "{print \$1}")" = "$ino_a" ] && [ "$(cat $T/d/.prev/bin/a)" = alt ] && [ "$(cat $T/d/.prev/podium.conf)" = pod1 ]'
check "update-pending gesetzt" '[ -f $T/d/update-pending ]'
check "Stufe aufgeräumt" '[ ! -e $T/s ]'
# Rückfall ohne Neustart der Dienste prüfen
sed 's/rollback "${2:-}"; restart_all; confirm_back/rollback "${2:-}"/' "$ROOT/device/afterparty/apply-update.sh" > $T/au.sh
sh $T/au.sh rollback Test >/dev/null
check "alter Stand zurück" '[ "$(cat $T/d/bin/a)" = alt ] && [ "$(cat $T/d/VERSION)" = v1 ] && [ "$(cat $T/d/podium.conf)" = pod1 ]'
check "neue Datei wieder weg, entfernte wieder da" '[ ! -e $T/d/bin/n ] && [ "$(cat $T/d/services/volume-sync.sh)" = weg ]'
check "Rückfall vermerkt" 'grep -q Test $T/d/update-rolledback && [ ! -e $T/d/update-pending ]'
check "Version, von der zurückgefallen wurde, gemerkt" '[ "$(cat $T/d/update-heldback)" = v2 ]'

# Rückfall, während das ersetzte Programm läuft (Tidal, Spotify ...): darf nicht an "Text file busy" scheitern
# (die laufende Datei wird ersetzt, nicht überschrieben). Alt = Kopie von sleep, neu = Kopie von bash (läuft).
# Nicht tail: uutils coreutils (Ubuntu 26.04) ist ein Programm, das das Werkzeug am Dateinamen
# erkennt, und verweigert "prog".
rm -rf $T/d $T/s; mkdir -p $T/d/bin $T/d/lib $T/s/bin $T/s/lib
SLEEP=$(command -v sleep) BASH=$(command -v bash)
cp "$SLEEP" $T/d/bin/prog; echo alt-lib > $T/d/lib/libx.so; echo v1 > $T/d/VERSION; : > $T/d/hook.log
cp "$BASH" $T/s/bin/prog; echo neu-lib > $T/s/lib/libx.so; echo v2 > $T/s/VERSION
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
$T/d/bin/prog -c 'while :; do sleep 1; done' & sp=$!
sleep 0.2
check "neue Fassung läuft" 'cmp -s $T/d/bin/prog "$BASH" && kill -0 $sp'
sh $T/au.sh rollback Test2 >/dev/null 2>&1
check "Rückfall bei laufendem Programm vollständig" 'cmp -s $T/d/bin/prog "$SLEEP" && [ "$(cat $T/d/lib/libx.so)" = alt-lib ] && [ "$(cat $T/d/VERSION)" = v1 ]'
kill $sp 2>/dev/null

# Hersteller-Software: nur das Zielgerät kennt sie (target_update_note / target_update_restart in target.sh).
# Ohne target.sh (keine Funktionen des Zielgeräts): kein Vermerk, kein Neustart von podium, auch nicht bei einem alten Vermerk.
rm -rf $T/d $T/s $T/r; mkdir -p $T/d $T/s $T/r $T/bin
echo v1 > $T/d/VERSION; echo pod1 > $T/d/podium.conf; : > $T/d/hook.log
echo v2 > $T/s/VERSION; echo pod2 > $T/s/podium.conf
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check "ohne target.sh: kein podium-Vermerk" '[ ! -e $T/r/afterparty-podium-changed ]'
# restart_all ohne die Dienst- und Boot-Schritte, stop/start als Attrappen
printf '#!/bin/sh\necho "$0 $*" >> %s/calls\n' "$T" > $T/bin/stop; cp $T/bin/stop $T/bin/start; chmod +x $T/bin/stop $T/bin/start
sed -e 's|sh $D/boot.sh init|echo boot >> $T/calls|' -e '/^case /,$d' "$ROOT/device/afterparty/apply-update.sh" > $T/au2.sh
echo restart_all >> $T/au2.sh
: > $T/d/boot.sh; : > $T/r/afterparty-hook.pid; echo 1 > $T/r/afterparty-podium-changed
T=$T PATH=$T/bin:$PATH sh $T/au2.sh >/dev/null 2>&1
check "ohne target.sh: Dienste neu gestartet" 'grep -q boot $T/calls'
check "ohne target.sh: podium wird nicht neu gestartet" '! grep -q "stop\|start" $T/calls'

# Invoke (target.sh): geänderte podium.conf wird vermerkt, Rückfall ebenfalls; unverändert nicht.
cp "$ROOT/targets/invoke/target.sh" $T/d/target.sh
mkdir -p $T/s; echo v3 > $T/s/VERSION; echo pod3 > $T/s/podium.conf
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check "Invoke: geänderte podium.conf vermerkt" '[ "$(cat $T/r/afterparty-podium-changed)" = 1 ]'
mkdir -p $T/s; echo v4 > $T/s/VERSION; cp $T/d/podium.conf $T/s/podium.conf
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check "Invoke: unveränderte podium.conf nicht vermerkt" '[ "$(cat $T/r/afterparty-podium-changed)" = 0 ]'
sh $T/au.sh rollback Test3 >/dev/null 2>&1
check "Invoke: Rückfall ohne andere podium.conf: kein Neustart (nachts still)" '[ "$(cat $T/r/afterparty-podium-changed)" = 0 ]'
mkdir -p $T/s; echo v4 > $T/s/VERSION; echo pod4 > $T/s/podium.conf
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
sh $T/au.sh rollback Test4 >/dev/null 2>&1
check "Invoke: Rückfall mit anderer podium.conf vermerkt" '[ "$(cat $T/r/afterparty-podium-changed)" = 1 ] && [ "$(cat $T/d/podium.conf)" = pod3 ]'

# Update von einem Stand mit alter target.sh (ohne die Funktionen): die neue target.sh aus der Stufe gilt.
echo 'TARGET_ID=invoke' > $T/d/target.sh; rm -f $T/r/afterparty-podium-changed
rm -rf $T/s; mkdir -p $T/s; echo v5 > $T/s/VERSION; echo pod5 > $T/s/podium.conf
cp "$ROOT/targets/invoke/target.sh" $T/s/target.sh
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check "Invoke: alte target.sh installiert, Paket bringt neue: podium.conf vermerkt" '[ "$(cat $T/r/afterparty-podium-changed)" = 1 ]'

# .remove darf nichts löschen, was aus dem Installationsordner hinausführt oder Einstellungen betrifft
rm -rf $T/d $T/s; mkdir -p $T/d/bin $T/s/bin
echo v1 > $T/d/VERSION; : > $T/d/hook.log; echo cfg > $T/d/config; echo key > $T/d/authorized_keys
echo aussen > $T/out; echo alt > $T/d/bin/weg
echo v2 > $T/s/VERSION
printf '%s\n' ../out "$T/out" /../out config authorized_keys bin/weg > $T/s/.remove
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check ".remove: Pfad mit .. oder / am Anfang wird nicht gelöscht" '[ -f $T/out ]'
check ".remove: Einstellungen und Schlüssel bleiben" '[ -f $T/d/config ] && [ -f $T/d/authorized_keys ]'
check ".remove: gültige Zeile wird weiter entfernt" '[ ! -e $T/d/bin/weg ]'

# Umgehungsversuche der Sperre: nur Pfade unter bin/ lib/ services/ bluez/{bin,lib,libexec}/ dürfen entfernt werden
rm -rf $T/d $T/s; mkdir -p $T/d/bin $T/s
echo v1 > $T/d/VERSION; : > $T/d/hook.log; echo v2 > $T/s/VERSION
for n in config authorized_keys host_ed25519 host_ecdsa sessions.json tokens.json afterpartyd.json; do echo x > $T/d/$n; done
printf '%s\n' ./config .//authorized_keys host_ed25519 host_ecdsa sessions.json tokens.json ./afterpartyd.json > $T/s/.remove
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check ".remove: Einstellungen und Schlüssel in Umgehungsschreibweise bleiben" '[ $(ls $T/d | grep -c -x -e config -e authorized_keys -e host_ed25519 -e host_ecdsa -e sessions.json -e tokens.json -e afterpartyd.json) = 7 ]'
check ".remove: übersprungene Zeile nur einmal protokolliert" '[ "$(grep -c "host_ed25519" $T/d/hook.log)" = 1 ]'

# Von Hand ohne Rücknahme-Kopie (afterpartyd -update-file … -without-rollback: AFTERPARTY_NO_PREV=1): keine neue
# Sicherung, eine alte (andere Fassung) wird entfernt, damit kein Rückfall einen Mischstand herstellt
rm -rf $T/d $T/s; mkdir -p $T/d/bin $T/d/.prev/bin $T/s/bin
echo v1 > $T/d/VERSION; : > $T/d/hook.log; echo alt > $T/d/bin/a; echo uralt > $T/d/.prev/bin/a; echo v0 > $T/d/.prev/VERSION
echo v2 > $T/s/VERSION; echo neu > $T/s/bin/a
AFTERPARTY_NO_PREV=1 sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check "ohne Rücknahme-Kopie: ersetzt, keine Sicherung, alte entfernt" '[ "$(cat $T/d/bin/a)" = neu ] && [ ! -e $T/d/.prev ]'
check "ohne Rücknahme-Kopie: vermerkt" 'grep -q "without a rollback copy" $T/d/hook.log'

# the same, but replacing fails: says so, and neither the lock nor the note stays behind
rm -rf $T/d $T/s; mkdir -p $T/d $T/s/bin $T/nomv
echo v1 > $T/d/VERSION; : > $T/d/hook.log; echo v2 > $T/s/VERSION; echo neu > $T/s/bin/a
printf '#!/bin/sh\nexit 1\n' > $T/nomv/mv; chmod 755 $T/nomv/mv
PATH=$T/nomv:$PATH AFTERPARTY_NO_PREV=1 sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1; rc=$?
check "without a rollback copy, replacing fails: said, lock and note gone" '[ $rc != 0 ] && grep -q "install the update again" $T/d/hook.log && [ ! -e $T/d/update-applying ] && [ ! -e "${AFTERPARTY_RUN:-/run}/afterparty-update.lock" ]'

# Erstinstallation mitten im Ersetzen abgebrochen (VERSION schon da, Programme nicht), dann ohne Neustart noch einmal:
# keine Rückfall-Kopie, die alles löschte
rm -rf $T/d $T/s; mkdir -p $T/d $T/s/bin
echo v1 > $T/d/VERSION; echo x > $T/d/update-applying; : > $T/d/hook.log; echo v1 > $T/s/VERSION; echo neu > $T/s/bin/a
sh "$ROOT/device/afterparty/apply-update.sh" apply $T/s norestart >/dev/null 2>&1
check "nach abgebrochenem Ersetzen: keine Kopie, die nur löscht" '[ "$(cat $T/d/bin/a)" = neu ] && [ ! -e $T/d/.prev ]'
exit $fail
