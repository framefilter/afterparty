#!/bin/sh
# Neustart nach einem Update (device/afterparty/apply-update.sh mit targets/invoke/target.sh): scheitert ein
# entbehrlicher Schritt (leiser Neustart, Einhängen des Klangs, podium stoppen, Protokoll), starten podium, Hook und
# Dienste trotzdem neu. Scheitert das Ersetzen der Dateien, gilt der vorige Stand wieder, und die Dienste starten;
# ein Rückfall legt zurück, was geht, und startet die Dienste auch, wenn eine Datei nicht zurückkommt.
#   sh tests/update_restart_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
MV=$(command -v mv)
mkdir -p $T/bin $T/sys
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r PROC_MOUNTS=$T/mounts UPTIME_FILE=$T/uptime
export QUIET_FILES="$T/sys/S_311.wav $T/sys/L_311.bin" CALLS=$T/calls REAL_MV=$MV
{ printf 'RIFF\044\000\000\000WAVEfmt \020\000\000\000\001\000\001\000\042\126\000\000\104\254\000\000\002\000\020\000data\020\000\000\000'
  printf '\001\002\003\004\005\006\007\010\011\012\013\014\015\016\017\020'; } > $T/sys/S_311.wav
printf '\011\010\007\006\005\004\003\002\001' > $T/sys/L_311.bin
echo "40.00 10.00" > $T/uptime
# Attrappen: stop/start/mount protokollieren in $CALLS; logcat ohne Startklang (so auf dem Lautsprecher nach Stunden
# Laufzeit: der Puffer ist voller anderer Zeilen); sleep sofort
for c in stop start; do printf '#!/bin/sh\necho "%s $*" >> "$CALLS"\n' $c > $T/bin/$c; done
printf '#!/bin/sh\necho "mount $*" >> "$CALLS"\n[ "$1" = --bind ] && echo "tmpfs $3 tmpfs rw 0 0" >> "$PROC_MOUNTS"\n' > $T/bin/mount
printf '#!/bin/sh\necho "umount $*" >> "$CALLS"\n' > $T/bin/umount
printf '#!/bin/sh\necho "12-20 18:16:19.685 I/bonefish( 1201): publish com.harman.heartbeat"\n' > $T/bin/logcat
printf '#!/bin/sh\n:\n' > $T/bin/sleep
chmod 755 $T/bin/*
# boot.sh init (startet Hook und Dienste) als Protokollzeile, mit dem Lebenszeichen des Hooks
sed "s|sh \$D/boot.sh init|{ echo boot >> $T/calls; echo 999999999 > $T/r/afterparty-hook.alive; }|g" "$ROOT/device/afterparty/apply-update.sh" > $T/au.sh

# Lautsprecher mit v1, Paket v2 mit geänderter podium.conf (eingehängt wie auf dem Invoke)
setup(){
  rm -rf $T/d $T/s $T/r; mkdir -p $T/d $T/s $T/r; : > $T/calls; : > $T/d/hook.log; : > $T/d/boot.sh
  cp "$ROOT/targets/invoke/target.sh" $T/d/target.sh
  echo v1 > $T/d/VERSION; echo pod1 > $T/d/podium.conf; echo alt > $T/d/a
  echo v2 > $T/s/VERSION; echo pod2 > $T/s/podium.conf; echo neu > $T/s/a
  echo "tmpfs /etc/podium/podium.conf tmpfs rw 0 0" > $T/mounts
}
run(){ PATH=$T/bin:$PATH sh $T/au.sh "$@" >/dev/null 2>&1; }
restarted(){ grep -q "^stop podium" $T/calls && grep -q "^start podium" $T/calls && [ "$(grep -c "^boot" $T/calls)" = 1 ]; }

setup; run apply $T/s
check "logcat ohne Startklang: podium und Dienste starten neu, leise" 'restarted && grep -q "^mount --bind .*S_311" $T/calls && [ "$(cat $T/d/VERSION)" = v2 ]'
check "logcat ohne Startklang: Klang vor podium eingehängt" 'awk "/^mount .*S_311/{m=NR} /^stop podium/{s=NR} END{exit !(m && m<s)}" $T/calls'

# Stand nach dem Fehler auf dem Lautsprecher: Ordner des leisen Neustarts mit nur einer leeren "before"
setup; mkdir -p $T/r/afterparty-quiet; : > $T/r/afterparty-quiet/before; run apply $T/s
check "übrig gebliebene leere before: podium und Dienste starten neu, leise" 'restarted && grep -q "^mount --bind .*S_311" $T/calls'

setup; echo 'target_quiet_on(){ return 1; }' >> $T/d/target.sh; run apply $T/s
check "leiser Neustart scheitert: trotzdem Neustart, protokolliert" 'restarted && grep -q "Quiet restart failed" $T/d/hook.log'

setup; printf '#!/bin/sh\necho "mount $*" >> "$CALLS"\nexit 1\n' > $T/bin/mount; run apply $T/s
check "Einhängen des Klangs scheitert: trotzdem Neustart" 'restarted'
printf '#!/bin/sh\necho "mount $*" >> "$CALLS"\n[ "$1" = --bind ] && echo "tmpfs $3 tmpfs rw 0 0" >> "$PROC_MOUNTS"\n' > $T/bin/mount

setup; printf '#!/bin/sh\necho "stop $*" >> "$CALLS"\nexit 1\n' > $T/bin/stop; run apply $T/s
check "podium stoppen scheitert: trotzdem starten, Dienste neu" 'restarted && grep -q "Stopping podium failed" $T/d/hook.log'
printf '#!/bin/sh\necho "stop $*" >> "$CALLS"\n' > $T/bin/stop

setup; rm -f $T/d/hook.log; mkdir $T/d/hook.log; run apply $T/s
check "Protokoll nicht schreibbar: Update in Kraft, Dienste neu" 'restarted && [ "$(cat $T/d/VERSION)" = v2 ]'

# Wesentlicher Schritt scheitert, nachdem alle Dateien ersetzt sind: eine entfallene Datei lässt sich nicht löschen
REAL_RM=$(command -v rm); export REAL_RM
setup; mkdir -p $T/d/bin; echo alt > $T/d/bin/old; echo bin/old > $T/s/.remove
printf '#!/bin/sh\ncase "$*" in */bin/old) exit 1 ;; esac\nexec "$REAL_RM" "$@"\n' > $T/bin/rm; chmod 755 $T/bin/rm
run apply $T/s; "$REAL_RM" -f $T/bin/rm
check "Ersetzen scheitert: voriger Stand zurück" '[ "$(cat $T/d/VERSION)" = v1 ] && [ "$(cat $T/d/a)" = alt ] && [ "$(cat $T/d/podium.conf)" = pod1 ] && [ "$(cat $T/d/bin/old)" = alt ]'
check "Ersetzen scheitert: Dienste neu, kein Beobachten, protokolliert" '[ "$(grep -c "^boot" $T/calls)" = 1 ] && [ ! -e $T/d/update-pending ] && grep -q "applying failed" $T/d/hook.log'
check "Ersetzen scheitert: als Rückfall vermerkt, nachts nicht noch einmal" 'grep -q "apply failed" $T/d/update-rolledback && [ "$(cat $T/d/update-heldback)" = v2 ]'


# Rückfall, bei dem eine Datei nicht zurückkommt: der Rest wird zurückgelegt, die Dienste starten
setup; run apply $T/s; : > $T/calls
printf '#!/bin/sh\ncase $PWD in */.prev) exit 1 ;; esac\nexec "$REAL_MV" "$@"\n' > $T/bin/mv; chmod 755 $T/bin/mv
run rollback Test
check "Rückfall mit gescheiterter Datei: Rest zurück, Dienste neu" '[ "$(cat $T/d/podium.conf)" = pod1 ] && [ "$(cat $T/d/VERSION)" = v1 ] && [ "$(grep -c "^boot" $T/calls)" = 1 ]'
check "Rückfall mit gescheiterter Datei: protokolliert" 'grep -q "not restored: ./a" $T/d/hook.log'
rm -f $T/bin/mv
# What was off, not installed or failing before says nothing about the new version (second line of update-pending, for hook.sh)
svcs(){ setup; mkdir -p $T/d/services; for s in "$@"; do : > $T/d/services/$s.sh; done; }
svcs afterpartyd good off missing failing paused
echo off > $T/r/afterparty-svc-off.mode; echo missing > $T/r/afterparty-svc-missing.mode; echo on > $T/r/afterparty-svc-good.mode
echo "4 0 0 0" > $T/r/afterparty-svc-failing.state; echo "1 900 0 0" > $T/r/afterparty-svc-paused.state; echo "9 0 0 0" > $T/r/afterparty-svc-afterpartyd.state
run apply $T/s norestart
check "off, missing or failing before the update: noted; down for a moment: judged" '[ "$(sed -n 2p $T/d/update-pending)" = " failing missing off " ] && [ "$(head -n 1 $T/d/update-pending)" -gt 0 ]'
svcs afterpartyd link linkmode; echo "9 0 0 0" > $T/planted; echo off > $T/planted2
ln -s $T/planted $T/r/afterparty-svc-link.state; ln -s $T/planted2 $T/r/afterparty-svc-linkmode.mode
run apply $T/s norestart
check "a failure somebody else claims in /run exempts nothing" '[ -z "$(sed -n 2p $T/d/update-pending | tr -d " ")" ]'
exit $fail
