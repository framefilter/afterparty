#!/bin/sh
# Prüft die Umbenennung in device/afterparty/migrate.sh (/data/leuchtfeuer -> /data/afterparty, Dezember 2026):
# der Umzug mit einem Stromausfall nach jedem Schritt (so wechselt auch eine Installation des Originals). Nach jedem
# Abbruch muss der Autostart aus dnsmasq.conf auf ein vorhandenes Skript zeigen und der nächste Start den Umzug zu
# Ende führen. Dazu /run (Watchdog-Wächter läuft durch), laufende alte Prozesse, fremde Einträge in der Lücke, der
# Aufruf über stdin und die Verweise unter dem alten Namen, die erst beim Start von dnsmasq entfallen.
#   sh tests/rename_migrate_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'kill $WD $HK 2>/dev/null; rm -rf "$T"' EXIT
WD=; HK=
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
DA=$T/data
export AFTERPARTY_DIR=$DA/afterparty AFTERPARTY_RUN=$T/run AFTERPARTY_DNSMASQ=$DA/dnsmasq.conf
M=$DA/.afterparty-migrate

# boot.sh-Attrappe: ruft migrate.sh wie boot.sh
new_boot(){ printf '#!/bin/sh\n[ "$1" = init ] || exit 0\nsh "$(dirname "$0")/migrate.sh"\necho "$(cd -P "$(dirname "$0")" && pwd)" >> %s/booted\n' "$T" > "$1"; }

setup(){
  rm -rf "$DA" "$T/run" "$T/booted"; mkdir -p "$DA/leuchtfeuer/log" "$DA/leuchtfeuer-dns" "$DA/leuchtfeuer-sendspin/home" "$T/run"
  L=$DA/leuchtfeuer
  echo 'DEVICE_NAME="Küche"' > $L/config
  echo '{"voice":{"mic":"leuchtfeuer_mic"}}' > $L/leuchtfeuerd.json; echo '{"voice":{"mic":"leuchtfeuer_mic"}}' > $L/leuchtfeuerd.json.prev
  echo "tcp 10700" > $L/ports.leuchtfeuerd; echo alt > $L/log/leuchtfeuerd.log
  cp "$ROOT/device/afterparty/migrate.sh" $L/migrate.sh; new_boot $L/boot.sh
  echo "nameserver 192.0.2.1" > $DA/leuchtfeuer-dns/dnsmasq-resolv.conf; echo key > $DA/leuchtfeuer-sendspin/home/key
  cat > $DA/dnsmasq.conf <<EOF
port=53
resolv-file=$DA/leuchtfeuer-dns/dnsmasq-resolv.conf
addn-hosts=$DA/leuchtfeuer-dns/dnsmasq-hosts
leasefile-ro
# --- Leuchtfeuer: Autostart-Haken ($DA/leuchtfeuer/boot.sh) ---
dhcp-script=$DA/leuchtfeuer/boot.sh
# Leuchtfeuer: Nameserver der Reihe nach (Router zuerst)
strict-order
EOF
  cp -p $DA/dnsmasq.conf $T/conf.orig
  sed -e "s#$DA/leuchtfeuer-dns/#$DA/afterparty-dns/#g" -e "s#$DA/leuchtfeuer/#$DA/afterparty/#g" \
      -e 's/^# --- Leuchtfeuer: /# --- Afterparty: /' -e 's/^# Leuchtfeuer: /# Afterparty: /' $T/conf.orig > $T/conf.new
}

# boot: wie dnsmasq beim Start; ok nur, wenn dhcp-script auf ein vorhandenes Skript zeigt
boot(){
  s=$(sed -n 's/^dhcp-script=//p' $DA/dnsmasq.conf)
  [ -f "$s" ] || { echo "kein Autostart: $s"; return 1; }
  sh "$s" init </dev/null >/dev/null 2>&1
}

new_layout(){
  [ -d $DA/afterparty ] && [ ! -L $DA/afterparty ] && [ "$(readlink $DA/leuchtfeuer)" = afterparty ] &&
  [ "$(readlink $DA/leuchtfeuer-dns)" = afterparty-dns ] && [ "$(readlink $DA/leuchtfeuer-sendspin)" = afterparty-sendspin ] &&
  [ "$(cat $DA/afterparty-sendspin/home/key)" = key ] && [ -f $DA/afterparty-dns/dnsmasq-resolv.conf ] &&
  cmp -s $DA/dnsmasq.conf $T/conf.new && [ "$(cat $M/state)" = done ] && [ ! -e $M/boot.sh ] &&
  grep -q '"afterparty_mic"' $DA/afterparty/afterpartyd.json && grep -q '"afterparty_mic"' $DA/afterparty/afterpartyd.json.prev &&
  [ ! -e $DA/afterparty/leuchtfeuerd.json ] && [ -f $DA/afterparty/ports.afterpartyd ] && [ -f $DA/afterparty/log/afterpartyd.log ] &&
  [ "$(tail -n 1 $T/booted 2>/dev/null)" = "$(cd -P $DA/afterparty && pwd)" ]
}
# ---- Umzug ohne Unterbrechung ----
setup
AFTERPARTY_TEST_TRACE=$T/trace sh $DA/leuchtfeuer/migrate.sh; boot
check "Umzug: neue Anordnung, alte Namen als Verweise, dnsmasq.conf angepasst" new_layout
check "Umzug: Original von dnsmasq.conf aufbewahrt" 'cmp -s $M/dnsmasq.conf.orig $T/conf.orig && [ "$(stat -c %a $M)" = 700 ]'
check "Umzug: Schritte mit Prüfpunkten" '[ "$(wc -l < $T/trace)" -ge 9 ]'
before=$(ls -laR $DA | md5sum); sh $DA/afterparty/migrate.sh
check "zweiter Lauf ändert nichts" '[ "$(ls -laR $DA | md5sum)" = "$before" ]'

# ---- Stromausfall nach jedem Schritt des Umzugs ----
for c in $(cat $T/trace); do
  setup
  AFTERPARTY_TEST_CUT=$c sh $DA/leuchtfeuer/migrate.sh; rc=$?
  ok=1; [ $rc = 99 ] || ok=0
  boot || ok=0
  new_layout || ok=0
  check "Umzug, Stromausfall nach $c: Start führt ihn zu Ende" '[ $ok = 1 ]'
done

# ---- Verweise unter dem alten Namen: erst beim Start von dnsmasq, und nur nach einem schon fertigen Umzug ----
setup; sh $DA/leuchtfeuer/migrate.sh dnsmasq-start
links3(){ [ -L $DA/leuchtfeuer ] && [ -L $DA/leuchtfeuer-dns ] && [ -L $DA/leuchtfeuer-sendspin ] && [ -d $DA/afterparty ]; }
check "Umzug in diesem Start: Verweise bleiben (dnsmasq las noch die alten Pfade)" links3
sh $DA/afterparty/migrate.sh
check "ohne dnsmasq-Start: Verweise bleiben" links3
# Wettlauf: dnsmasq liest beim Start noch die alte dnsmasq.conf, ein gleichzeitiger Umzug (install.sh, Update) wird
# fertig, erst dann ruft dieses dnsmasq boot.sh. Es nutzt die alten Pfade weiter: die Verweise müssen bleiben.
sh $DA/afterparty/migrate.sh dnsmasq-start
check "Wettlauf: dnsmasq las die alte Konfiguration, Umzug danach fertig: Verweise bleiben bei diesem Start" links3
sh $DA/afterparty/migrate.sh
check "Wettlauf: ein Aufruf ohne dnsmasq-Start entfernt sie auch dann nicht" links3
sh $DA/afterparty/migrate.sh dnsmasq-start
check "beim nächsten Start von dnsmasq: Verweise entfernt, Verzeichnisse bleiben" '[ ! -e $DA/leuchtfeuer ] && [ ! -e $DA/leuchtfeuer-dns ] && [ ! -e $DA/leuchtfeuer-sendspin ] && [ -d $DA/afterparty-dns ] && cmp -s $DA/dnsmasq.conf $T/conf.new && grep -q "link from the rename" $DA/afterparty/hook.log'
setup; sh $DA/leuchtfeuer/migrate.sh; rm $DA/leuchtfeuer-dns; ln -s /tmp $DA/leuchtfeuer-dns
sh $DA/afterparty/migrate.sh dnsmasq-start; sh $DA/afterparty/migrate.sh dnsmasq-start
check "fremder Verweis bleibt" '[ "$(readlink $DA/leuchtfeuer-dns)" = /tmp ] && [ ! -e $DA/leuchtfeuer ]'
# eine dnsmasq.conf mit einem alten Pfad (von Hand zurückgesetzt): Verweise bleiben, auch nach mehreren Starts
setup; sh $DA/leuchtfeuer/migrate.sh; cp $T/conf.orig $DA/dnsmasq.conf
sh $DA/afterparty/migrate.sh dnsmasq-start; sh $DA/afterparty/migrate.sh dnsmasq-start
check "dnsmasq.conf nennt alte Pfade: Verweise bleiben" links3

# ---- /run: Wächter läuft durch, Lebenszeichen unter beiden Namen, Sperre und Sockets bleiben ----
setup
sleep 60 & WD=$!; echo $WD > $T/run/leuchtfeuer-watchdog.pid; echo "100" > $T/run/leuchtfeuer-hook.alive
echo 1 > $T/run/leuchtfeuer-dropbear.pid; echo 999999 > $T/run/leuchtfeuer-hook.pid; touch $T/run/leuchtfeuer-svc-sendspin.expected
mkdir -m 700 $T/run/leuchtfeuer $T/run/leuchtfeuer-update.lock; echo k > $T/run/leuchtfeuer/device.key; : > $T/run/leuchtfeuer-bus.sock
sh $DA/leuchtfeuer/migrate.sh
check "/run: Wächter übernommen (PID-Datei neu benannt), läuft weiter" 'kill -0 $WD && [ "$(cat $T/run/afterparty-watchdog.pid)" = $WD ]'
echo 200 > $T/run/afterparty-hook.alive
check "/run: alter Name des Lebenszeichens zeigt auf das neue" '[ -L $T/run/leuchtfeuer-hook.alive ] && [ "$(cat $T/run/leuchtfeuer-hook.alive)" = 200 ]'
check "/run: privates Verzeichnis und Marker umgezogen" '[ "$(cat $T/run/afterparty/device.key)" = k ] && [ -e $T/run/afterparty-svc-sendspin.expected ] && [ -e $T/run/afterparty-dropbear.pid ]'
check "/run: übergebene Sperre und Sockets bleiben" '[ -d $T/run/leuchtfeuer-update.lock ] && [ -e $T/run/leuchtfeuer-bus.sock ]'

# ---- alte Prozesse laufen noch (install.sh): Verzeichnisse ja, Einstellungen und /run erst nach ihrem Ende ----
setup
sleep 60 & HK=$!; echo $HK > $T/run/leuchtfeuer-hook.pid; echo $HK > $T/run/leuchtfeuer-svc-leuchtfeuerd.pid; echo 5 > $T/run/leuchtfeuer-svc-x.state
sh $DA/leuchtfeuer/migrate.sh
check "laufende alte Prozesse: Verzeichnisse umgezogen, Einstellungen und /run unberührt" '[ -d $DA/afterparty ] && [ -L $DA/leuchtfeuer ] && [ -f $DA/afterparty/leuchtfeuerd.json ] && [ -f $T/run/leuchtfeuer-svc-x.state ] && [ ! -e $T/run/afterparty-svc-x.state ]'
kill $HK; wait $HK 2>/dev/null; sh $DA/afterparty/migrate.sh
check "nach ihrem Ende: Einstellungen und /run umbenannt" '[ -f $DA/afterparty/afterpartyd.json ] && [ ! -e $DA/afterparty/leuchtfeuerd.json ] && [ -f $T/run/afterparty-svc-x.state ]'
check "PID-Datei des alten Programms entfällt (keine fremde PID unter dem neuen Namen)" '[ ! -e $T/run/leuchtfeuer-svc-leuchtfeuerd.pid ] && [ ! -e $T/run/afterparty-svc-leuchtfeuerd.pid ]'

# ---- fremder Verweis in der Lücke nach dem Verschieben: beiseite, eigener Verweis ----
setup
AFTERPARTY_TEST_CUT=moved-afterparty sh $DA/leuchtfeuer/migrate.sh; ln -s $T/evil $DA/leuchtfeuer; boot
check "fremder Eintrag unter dem alten Namen: beiseite gelegt, eigener Verweis" new_layout
check "fremder Eintrag liegt in \$M" '[ -L "$(ls -d $M/foreign.leuchtfeuer.* | head -n 1)" ]'

# ---- über stdin (ohne Datei für den Starter): kein Umzug ----
setup
sh -s < "$ROOT/device/afterparty/migrate.sh"
check "über stdin: nichts verschoben, Fehler im Protokoll" '[ -d $DA/leuchtfeuer ] && [ ! -L $DA/leuchtfeuer ] && [ ! -e $DA/afterparty ] && cmp -s $DA/dnsmasq.conf $T/conf.orig && grep -q "needs migrate.sh as a file" $DA/leuchtfeuer/hook.log'

# ---- frische Installation: nichts zu tun ----
rm -rf $DA $T/run; mkdir -p $DA/afterparty $T/run; new_boot $DA/afterparty/boot.sh
sh "$ROOT/device/afterparty/migrate.sh"
check "ohne alte Installation nichts" '[ ! -e $DA/leuchtfeuer ] && [ ! -e $M ] && [ -z "$(ls $T/run)" ]'
exit $fail
