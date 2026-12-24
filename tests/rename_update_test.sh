#!/bin/sh
# Prüft apply-update.sh nach der Umbenennung (Dezember 2026): auf einem Lautsprecher mit der Anordnung von vorher
# bricht das Update ab, bevor sich etwas ändert (die Version davor zieht um); nach dem Umzug entfernt das Update den
# unbenutzten Starter. Dazu: PID-Dateien liest das Skript selbst (ein hängendes cat hält das Update nicht auf).
#   sh tests/rename_update_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'kill $S1 2>/dev/null; rm -rf "$T"' EXIT
S1=
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
DA=$T/data; R=$T/run; M=$DA/.afterparty-migrate; O="leucht""feuer"
export AFTERPARTY_DIR=$DA/afterparty AFTERPARTY_RUN=$R AFTERPARTY_DNSMASQ=$DA/dnsmasq.conf
boot_fake(){ printf '#!/bin/sh\n[ "$1" = init ] || exit 0\necho booted >> %s/booted\n' "$T" > "$1"; }

# ---- Anordnung von vor der Umbenennung: Abbruch, nichts verändert ----
mkdir -p $DA/$O/bin $R $T/s/bin
echo v1 > $DA/$O/VERSION; echo alt > $DA/$O/bin/prog; : > $DA/$O/hook.log
echo v2 > $T/s/VERSION; echo neu > $T/s/bin/prog; cp "$ROOT/device/afterparty/apply-update.sh" $T/s/
(cd $DA && find . | sort) > $T/before
sh $T/s/apply-update.sh apply $T/s > $T/out 2>&1; rc=$?
check "alte Anordnung: Update abgelehnt" '[ $rc != 0 ] && grep -q "update refused" $T/out'
check "alte Anordnung: nichts verändert, kein neues Verzeichnis" '[ "$(cd $DA && find . | sort)" = "$(cat $T/before)" ] && [ "$(cat $DA/$O/bin/prog)" = alt ] && [ -f $T/s/bin/prog ]'

# ---- nach dem Umzug: Update entfernt den Starter; PID-Dateien ohne cat ----
rm -rf $DA $R $T/s; mkdir -p $DA/afterparty/bin $M $R $T/s/bin
echo done > $M/state; echo v2 > $DA/afterparty/VERSION; : > $DA/afterparty/hook.log; boot_fake $DA/afterparty/boot.sh
ln -s afterparty $DA/$O
echo v3 > $T/s/VERSION; echo neu > $T/s/bin/prog; cp "$ROOT/device/afterparty/apply-update.sh" $T/s/
# boot.sh-Attrappe: hält fest, was der Watchdog-Wächter beim Neustart der Dienste liest
printf '#!/bin/sh\n[ "$1" = init ] || exit 0\necho booted >> %s/booted\ncat %s/afterparty-busy > %s/busyseen 2>/dev/null\n' "$T" "$R" "$T" > $T/s/boot.sh
sleep 60 & S1=$!; echo $S1 > $R/afterparty-svc-x.pid
# ein cat, das bei PID-Dateien hängt (auf einem Lautsprecher beobachtet)
mkdir -p $T/hang; printf '#!/bin/sh\ncase "$*" in *.pid) sleep 30 ;; esac\nexec /bin/cat "$@"\n' > $T/hang/cat; chmod 755 $T/hang/cat
t0=$(date +%s)
# nowatch: der Hook ist eine Attrappe ohne Lebenszeichen (das Warten darauf prüft update_start_test.sh)
PATH=$T/hang:$PATH sh $T/s/apply-update.sh apply $T/s nowatch >/dev/null 2>&1
check "PID-Dateien ohne cat gelesen (kein Warten auf ein hängendes Programm)" '[ $(( $(date +%s) - t0 )) -lt 25 ]'
check "nach dem Umzug: installiert, Dienst beendet, neu gestartet" '[ "$(cat $DA/afterparty/VERSION)" = v3 ] && ! kill -0 $S1 2>/dev/null && [ -s $T/booted ]'
check "nach dem Umzug: Starter entfernt, Verweis bleibt (bis dnsmasq neu startet)" '[ ! -e $M ] && [ -L $DA/$O ]'
check "Watchdog: während der Neustart der Dienste läuft, meldet das Update sich als beschäftigt" 'grep -q "^[0-9]* update$" $T/busyseen'
# der neue Hook schreibt ein frisches Lebenszeichen: die Meldung endet
read -r up _ < /proc/uptime; echo $(( ${up%%.*} + 100 )) > $R/afterparty-hook.alive
sleep 7; b1=$(cat $R/afterparty-busy); sleep 6
check "Watchdog: Meldung endet, sobald der neue Hook lebt" '[ "$(cat $R/afterparty-busy)" = "$b1" ]'
exit $fail
