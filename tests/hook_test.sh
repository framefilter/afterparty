#!/bin/sh
# Prüft die Logik von device/afterparty/hook.sh auf dem Rechner: Dienstschalter, fehlende Programme, Firewall-Regeln,
# wachsende Pause bei abstürzenden Diensten, Kürzen der Protokolle, Zielgeräte (targets/invoke, eines nur für den Test).
# iptables, date und setsid sind nachgebildet. Ausgaben mehrzeiliger Funktionen erst ganz einsammeln, dann prüfen
# ("echo "$(fw_rules)" | grep -q"): grep -q hört beim ersten Treffer auf, und mit ignoriertem SIGPIPE (CI-Runner)
# meldet jedes weitere echo der Funktion einen Schreibfehler.
#   sh tests/hook_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r HOOK_LIB=1
mkdir -p $T/d/services $T/d/log $T/r $T/bin
echo 1000 > $T/now; echo 5 > $T/wall   # now: Laufzeit seit dem Einschalten; wall: Uhr (steht beim Start auf 1970)
cat > $T/bin/date <<'S'
#!/bin/sh
case "${1:-}" in +%s) cat "$NOWFILE" ;; *) echo "2026-10-01 12:00:00" ;; esac
S
cat > $T/bin/iptables <<'S'
#!/bin/sh
echo "$*" >> "$IPTLOG"
case "$1" in -C|-D) exit 1 ;; esac
exit 0
S
# setsid: Dienst gleich ausführen (er endet sofort) – der Hook sieht ihn danach als gestorben
cat > $T/bin/setsid <<'S'
#!/bin/sh
"$@"
S
chmod 755 $T/bin/*
export PATH=$T/bin:$PATH NOWFILE=$T/wall IPTLOG=$T/ipt.log UPTIME_FILE=$T/now
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }

printf '#!/bin/sh\n# title: A\n# group: airplay\n# process: a\n# ports: tcp 5000, udp 6001:6011\n# default: on\nexit 1\n' > $T/d/services/shairport.sh
printf '#!/bin/sh\n# title: S\n# group: snapcast\n# process: s\n# ports: tcp 1780\n# default: off\nexit 0\n' > $T/d/services/snapclient.sh
printf '#!/bin/sh\n# title: L\n# group: spotify\n# process: l\n# ports: tcp 57500\n# requires: gibtsnicht-lf aplay\n# default: on\nexit 0\n' > $T/d/services/librespot.sh
chmod 755 $T/d/services/*.sh
cp "$ROOT/targets/invoke/target.sh" $T/d/target.sh
printf 'tcp 9999\n# Kommentar\nunsinn 1\n' > $T/d/ports.local
printf '# von afterpartyd\ntcp 6053 esphome\n' > $T/d/ports.afterpartyd
: > $T/d/config

. "$ROOT/device/afterparty/hook.sh"

r=$(fw_rules)
check "Port eines eingeschalteten Dienstes offen" 'echo "$r" | grep -q -- "-p tcp --dport 5000 -j RETURN"'
check "Portbereich" 'echo "$r" | grep -q -- "-p udp --dport 6001:6011 -j RETURN"'
check "ausgeschalteter Dienst (Vorgabe off) bleibt zu" '! echo "$r" | grep -q 1780'
check "ports.local wirkt, Unsinn nicht" 'echo "$r" | grep -q 9999 && ! echo "$r" | grep -q unsinn'
check "ports.afterpartyd (ESPHome) wirkt" 'echo "$r" | grep -q -- "-p tcp --dport 6053 -j RETURN"'
check "Weboberfläche Port 80" 'echo "$r" | grep -q -- "--dport 80 -j RETURN"'
check "DROP am Ende" '[ "$(echo "$r" | tail -n 1)" = "-j DROP" ]'
check "Invoke: Einrichtungs-Ports am Setup-AP" 'echo "$r" | grep -q -- "-i p2p0 -p udp --dport 48301 -j RETURN"'
check "Dienst ohne Programm: Port bleibt zu" '! echo "$r" | grep -q 57500'
check "Umgebung der Dienste" '[ -z "${ALSA_CONFIG_PATH:-}" ] && [ "$AFTERPARTY_TARGET" = invoke ] && [ "$AFTERPARTY_NAME" = "HK Invoke" ] && [ "$WIFI_IFACE" = wlan0 ] && [ "$ALSA_CONFIG" = $T/d/asound-music.conf ]'
echo 'AIRPLAY="off"' > $T/d/config
check "alter Schalter AIRPLAY=off schließt den Port" '! echo "$(fw_rules)" | grep -q 5000'
echo 'AIRPLAY="off"
SERVICE_AIRPLAY="on"
SERVICE_SNAPCAST="on"
WEB_TLS="on"' > $T/d/config
r=$(fw_rules)
check "SERVICE_* hat Vorrang, Snapcast an" 'echo "$r" | grep -q 5000 && echo "$r" | grep -q 1780'
check "HTTPS-Port 443" 'echo "$r" | grep -q -- "-p tcp --dport 443 -j RETURN$"'
echo 'WEB_TLS="acme"
WEB_TLS_PORT="9443"' > $T/d/config
check "HTTPS mit Let's Encrypt öffnet den eigenen Port" 'echo "$(fw_rules)" | grep -q -- "-p tcp --dport 9443 -j RETURN$"'
echo 'WEB_TLS=""' > $T/d/config
check "HTTPS aus: kein HTTPS-Port" '! echo "$(fw_rules)" | grep -q -- "^-p tcp --dport 443 -j RETURN$"'
: > $T/d/config
check "Cast ohne Schalter aus (nur auf Wunsch an)" '! svc_on "$ROOT/device/afterparty/services/castrecv.sh"'
check "config.example: Cast aus" 'grep -q "^SERVICE_CAST=\"off\"" "$ROOT/device/afterparty/config.example"'
check "config.example: UPnP/DLNA aus (sonst zwei Karten in Home Assistant)" 'grep -q "^SERVICE_UPNP=\"off\"" "$ROOT/device/afterparty/config.example"'

: > $T/ipt.log
firewall
check "Firewall: neue Kette umgehängt" 'grep -q "^-E AFTERPARTY_NEW AFTERPARTY" $T/ipt.log'
OLDCH="LEUCHT""FEUER"   # Kette vor der Umbenennung (Dezember 2026)
check "Firewall: Kette vor der Umbenennung entfernt" 'grep -q "^-D INPUT -j $OLDCH$" $T/ipt.log && grep -q "^-X $OLDCH$" $T/ipt.log'
n=$(wc -l < $T/ipt.log)
cat > $T/bin/iptables <<'S'
#!/bin/sh
echo "$*" >> "$IPTLOG"
case "$1" in -D) exit 1 ;; esac
exit 0
S
firewall
check "Firewall: unverändert -> kein Neuaufbau" '[ "$(grep -c -- "-A AFTERPARTY_NEW" $T/ipt.log)" -lt "$n" ] && ! tail -n 1 $T/ipt.log | grep -q AFTERPARTY_NEW'

# B12: WEB_UI="off" - keine Weboberfläche, ihre Ports bleiben zu (auch HTTPS)
printf 'WEB_UI="off"\nWEB_TLS="on"\n' > $T/d/config
check "WEB_UI=off: Ports 80 und 443 nicht offen, SSH bleibt" '! echo "$(fw_open)" | grep -q -x -e "-p tcp --dport 80 -j RETURN" -e "-p tcp --dport 443 -j RETURN" && echo "$(fw_open)" | grep -q -- "--dport 22 "'
# SSH="off" (Schalter in Home Assistant): Port 22 zu, sonst offen
printf 'SSH="off"\n' > $T/d/config
check "SSH=off: Port 22 nicht offen" '! echo "$(fw_open)" | grep -q -- "--dport 22 "'
printf 'SSH="off"\n' > $T/d/config; touch $T/d/adb-install
check "SSH=off gilt nicht während der Erstinstallation" 'echo "$(fw_open)" | grep -q -- "--dport 22 "'
rm $T/d/adb-install
# aus heißt aus, auch wenn afterpartyd ausfällt oder fehlt
mv $T/r/afterparty-svc-afterpartyd.state $T/keep.state 2>/dev/null; mv $T/r/afterparty-svc-afterpartyd.mode $T/keep.mode 2>/dev/null
echo "9 0 0 0" > $T/r/afterparty-svc-afterpartyd.state; echo missing > $T/r/afterparty-svc-afterpartyd.mode
check "SSH=off, afterpartyd scheitert oder fehlt: SSH bleibt zu" '! ssh_on && ! echo "$(fw_open)" | grep -q -- "--dport 22 "'
rm $T/r/afterparty-svc-afterpartyd.state $T/r/afterparty-svc-afterpartyd.mode
mv $T/keep.state $T/r/afterparty-svc-afterpartyd.state 2>/dev/null; mv $T/keep.mode $T/r/afterparty-svc-afterpartyd.mode 2>/dev/null
printf 'SSH="on"\n' > $T/d/config
check "SSH=on: Port 22 offen" 'echo "$(fw_open)" | grep -q -- "--dport 22 "'
printf 'WEB_TLS="on"\n' > $T/d/config
check "ohne WEB_UI: Ports 80 und 443 offen" 'echo "$(fw_open)" | grep -q -x -e "-p tcp --dport 80 -j RETURN" && echo "$(fw_open)" | grep -q -x -e "-p tcp --dport 443 -j RETURN"'

# Backoff: shairport endet sofort mit Fehler
: > $T/d/config
for i in 1 2 3 4 5; do services; echo $(( $(cat $T/now) + 31 )) > $T/now; done
read -r fails next started restarts < $T/r/afterparty-svc-shairport.state
check "Fehlschläge gezählt ($fails)" '[ "$fails" -ge 3 ]'
check "Pause wächst (nächster Start $next, jetzt $(cat $T/now))" '[ "$next" -gt "$(cat $T/now)" ]'
check "ausgeschalteter Dienst nicht gestartet" '[ "$(cat $T/r/afterparty-svc-snapclient.mode 2>/dev/null)" = off ]'
check "Dienst ohne Programm nicht gestartet (missing)" '[ "$(cat $T/r/afterparty-svc-librespot.mode 2>/dev/null)" = missing ] && [ ! -e $T/r/afterparty-svc-librespot.pid ] && grep -q "librespot: program missing" $T/d/hook.log'
# Wahl zwischen Programmen ("a|b"): eines davon genügt (Sendspin: sendspin-cli oder sendspin-player)
printf '# requires: gibtsnicht-lf|sh cat\n' > $T/alt1.sh   # nur Programme, die jedes System hat (kein aplay: CI)
printf '# requires: gibtsnicht-lf|gibtsauchnicht-lf\n' > $T/alt2.sh
check "requires: eines von a|b genügt" 'svc_ready $T/alt1.sh'
check "requires: keines von a|b da: fehlt" '! svc_ready $T/alt2.sh'
touch $T/r/afterparty-svc-shairport.expected
echo "0 0 $(cat $T/now) 0" > $T/r/afterparty-svc-shairport.state
echo $(( $(cat $T/now) + 5 )) > $T/now
services
read -r fails next _ < $T/r/afterparty-svc-shairport.state
check "absichtliches Beenden zählt nicht" '[ "$fails" = 0 ] && [ ! -e $T/r/afterparty-svc-shairport.expected ]'
# Die Uhr springt nach dem Start von 1970 auf heute: keine 5 Minuten Laufzeit, Fehlschläge bleiben gezählt
sleep 60 & jp=$!; cp -p $T/r/afterparty-svc-shairport.state $T/jump.state; cp -p $T/r/afterparty-svc-shairport.pid $T/jump.pid 2>/dev/null
echo $jp > $T/r/afterparty-svc-shairport.pid; echo "2 0 $(cat $T/now) 2" > $T/r/afterparty-svc-shairport.state
echo 1800000000 > $T/wall; services; read -r fails _ < $T/r/afterparty-svc-shairport.state
check "Uhr springt: Fehlschläge nicht vergessen" '[ "$fails" = 2 ]'
echo $(( $(cat $T/now) + 301 )) > $T/now; services; read -r fails _ < $T/r/afterparty-svc-shairport.state
check "5 Minuten Laufzeit: Fehlschläge vergessen" '[ "$fails" = 0 ]'
# Nach einem Update zählt jeder Absturz von afterpartyd, auch einer alle paar Minuten; ohne Update und bei anderen nicht
slow(){ echo "$2 0 $(cat $T/now) 2" > $T/r/afterparty-svc-$1.state; echo 999999 > $T/r/afterparty-svc-$1.pid
  echo $(( $(cat $T/now) + 200 )) > $T/now; services; read -r fails _ < $T/r/afterparty-svc-$1.state; }
printf '#!/bin/sh\n# title: P\n# process: p\n# default: on\nexit 1\n' > $T/d/services/afterpartyd.sh; chmod 755 $T/d/services/afterpartyd.sh
slow afterpartyd 1; check "langsamer Absturz ohne Update: zählt nicht" '[ "$fails" = 0 ]'
touch $T/d/update-pending
slow afterpartyd 1; check "langsamer Absturz nach einem Update: zählt" '[ "$fails" = 2 ]'
rm -f $T/d/update-pending $T/d/services/afterpartyd.sh $T/r/afterparty-svc-afterpartyd.state $T/r/afterparty-svc-afterpartyd.pid $T/r/afterparty-svc-afterpartyd.mode
slow shairport 1; check "anderer Dienst, langsamer Absturz: zählt nicht" '[ "$fails" = 0 ]'
kill $jp; mv $T/jump.state $T/r/afterparty-svc-shairport.state; [ ! -e $T/jump.pid ] || mv $T/jump.pid $T/r/afterparty-svc-shairport.pid; echo 5 > $T/wall

# run_guard: what is not ours under our names in $R goes aside, our own files stay
echo mine > $T/r/afterparty-own; echo target > $T/linked; ln -s $T/linked $T/r/afterparty-svc-zz.mode; ln -s $T/nowhere $T/r/afterparty-dangling; ln -s $T/nowhere $T/r/afterparty-media-home
run_guard
check "run_guard: the media user's home stays (not ours on purpose)" '[ -L $T/r/afterparty-media-home ]'; rm $T/r/afterparty-media-home
check "run_guard: links aside, own files stay, nothing followed" '[ -f $T/r/afterparty-own ] && [ ! -L $T/r/afterparty-svc-zz.mode ] && [ ! -L $T/r/afterparty-dangling ] && [ "$(cat $T/linked)" = target ] && [ "$(ls -d $T/r/.afterparty-refused.* | wc -l)" = 2 ]'
rm -rf $T/r/afterparty-own $T/r/.afterparty-refused.*

# C8: hängt afterpartyd (Takt in $R/afterparty/alarm.tick bleibt stehen), beendet der Hook es nach 60 s Laufzeit
# ohne neuen Takt und zählt das wie einen Absturz; die Messung folgt /proc/uptime, nicht der Uhr
printf '#!/bin/sh\n# title: W\n# group: core\n# process: afterpartyd\n# requires: sh, sleep\nexec sleep 300\n' > $T/d/services/afterpartyd.sh; chmod 755 $T/d/services/afterpartyd.sh # with requires, as the real one: looking for its programs once overwrote the pid
mkdir -p $T/keep; cp -p $T/r/afterparty-svc-shairport.* $T/keep/ 2>/dev/null   # andere Dienste: Zustand wie vorher
UPTIME_FILE=$T/uptime; echo "500.00 1.00" > $T/uptime; mkdir -p $T/r/afterparty
services; rdv wp $T/r/afterparty-svc-afterpartyd.pid
echo "2026-12-22T01:00:00Z" > $T/r/afterparty/alarm.tick; services
echo "540.00 1.00" > $T/uptime; services
check "Takt 40 s alt: afterpartyd läuft weiter" 'kill -0 $wp'
echo "2026-12-22T01:00:40Z" > $T/r/afterparty/alarm.tick; echo "590.00 1.00" > $T/uptime; services
check "neuer Takt: Messung beginnt neu (50 s seit dem Wechsel)" 'kill -0 $wp'
echo "2026-12-22T01:00:00Z" > $T/r/afterparty/alarm.tick; echo "600.00 1.00" > $T/uptime; services
check "Uhr zurückgestellt (anderer Inhalt): kein Hängen" 'kill -0 $wp'
echo "665.00 1.00" > $T/uptime; services; sleep 0.3
check "Takt 65 s unverändert: afterpartyd beendet, im Protokoll" '! kill -0 $wp 2>/dev/null && grep -q "afterpartyd: no scheduler tick for 65 s" $T/d/hook.log'
read -r f0 _ _ _ < $T/r/afterparty-svc-afterpartyd.state
echo "1265.00 1.00" > $T/uptime; services
read -r f1 _ _ _ < $T/r/afterparty-svc-afterpartyd.state; rdv wp2 $T/r/afterparty-svc-afterpartyd.pid
check "zählt als Fehlschlag (auch nach langer Laufzeit), neu gestartet" '[ "$f1" = $((f0 + 1)) ] && [ "$wp2" != "$wp" ] && kill -0 $wp2'
# down for longer than a minute, then a pass before the new one's first tick: the time without it is no hang
services; kill $wp2; sleep 0.2; touch $T/r/afterparty-svc-afterpartyd.expected
echo "1400.00 1.00" > $T/uptime; services; rdv wp3 $T/r/afterparty-svc-afterpartyd.pid
echo "1402.00 1.00" > $T/uptime; services; sleep 0.2
check "just started after a long break: not taken for hung" '[ "$wp3" != "$wp2" ] && kill -0 $wp3'
wp2=$wp3
kill $wp2 2>/dev/null; rm -f $T/d/services/afterpartyd.sh $T/r/afterparty-svc-afterpartyd.state $T/r/afterparty-svc-afterpartyd.pid $T/r/afterparty-svc-afterpartyd.mode; UPTIME_FILE=/proc/uptime
rdv sp $T/r/afterparty-svc-shairport.pid; [ -n "$sp" ] && kill "$sp" 2>/dev/null; rm -f $T/r/afterparty-svc-shairport.*; cp -p $T/keep/* $T/r/

# ein cat, das bei PID- und Zustandsdateien hängt (auf einem Lautsprecher beobachtet): der Durchlauf liest sie selbst
mkdir -p $T/hang; printf '#!/bin/sh\ncase "$*" in *.pid*|*.mode*|*.state*|*unstable*|*uptime*) sleep 30 ;; esac\nexec /bin/cat "$@"\n' > $T/hang/cat; chmod 755 $T/hang/cat
t0=$(/bin/date +%s); PATH=$T/hang:$PATH; services; uptime_s >/dev/null; update_busy; PATH=${PATH#$T/hang:}
check "Dienste, Laufzeit, Update-Sperre: ohne cat gelesen" '[ $(( $(/bin/date +%s) - t0 )) -lt 20 ]'
head -c 1100000 /dev/zero | tr '\0' 'x' > $T/d/log/big.log
rotate_logs
check "Protokoll gekürzt" '[ "$(wc -c < $T/d/log/big.log)" -lt 1000 ] && [ "$(wc -c < $T/d/log/big.log.1)" = 262144 ]'

# ersetzte Klänge: einhängen, was fehlt; Eingehängtes nicht doppelt
cat > $T/bin/mount <<'S'
#!/bin/sh
echo "$*" >> "$MOUNTLOG"
S
chmod 755 $T/bin/mount
export MOUNTLOG=$T/mount.log
mkdir -p $T/d/sounds $T/sys
: > $T/sys/start.wav; : > $T/sys/fehler.wav; : > $T/d/sounds/v-1.wav
printf '%s\tv-1.wav\n%s\tfehlt.wav\n' "$T/sys/start.wav" "$T/sys/fehler.wav" > $T/d/sounds/vendor.map
sounds_mount
check "Klang eingehängt, fehlende Datei übersprungen" 'grep -q -- "--bind $T/d/sounds/v-1.wav $T/sys/start.wav" $T/mount.log && ! grep -q fehler $T/mount.log'
# Ersatzdatei ausgetauscht, eingehängt bleibt die alte (in /proc/mounts mit "(deleted)"): abhängen, neu einhängen
printf '#!/bin/sh\necho "umount $*" >> "$MOUNTLOG"\n' > $T/bin/umount; chmod 755 $T/bin/umount
: > $T/mount.log
printf '/dev/x %s\\040(deleted) yaffs2 rw 0 0\n' "$T/sys/start.wav" > $T/mounts
PROC_MOUNTS=$T/mounts sounds_mount
check "veraltete Ersatzdatei neu eingehängt" 'grep -q "^umount $T/sys/start.wav$" $T/mount.log && grep -q -- "--bind $T/d/sounds/v-1.wav $T/sys/start.wav" $T/mount.log'
printf '/dev/x %s yaffs2 rw 0 0\n' "$T/sys/start.wav" > $T/mounts; : > $T/mount.log
PROC_MOUNTS=$T/mounts sounds_mount
check "eingehängte Ersatzdatei bleibt" '! grep -q "start.wav" $T/mount.log'

# Watchdog: nur mit WATCHDOG=on und Gerät; nach 3 unruhigen Starts bleibt er aus
mkdir -p $T/d/bin
printf '#!/bin/sh\necho "$@" > %s/wd.args\nexec sleep 30\n' "$T" > $T/d/bin/afterpartyd
chmod 755 $T/d/bin/afterpartyd
cat > $T/bin/setsid <<'S'
#!/bin/sh
exec "$@"
S
chmod 755 $T/bin/setsid
# hook.sh ist schon geladen: WDDEV direkt setzen, sonst greift ein echtes /dev/watchdog des Rechners
export AFTERPARTY_WATCHDOG_DEV=$T/watchdog; WDDEV=$T/watchdog
# a fixed running time: after 30 minutes the count of short starts is cleared, and this computer may be up longer
_uf=$UPTIME_FILE; UPTIME_FILE=$T/up; echo "120.00 1.00" > $T/up
: > $T/d/config
watchdog_ctl
check "Watchdog aus ohne WATCHDOG=on" '[ ! -e $T/r/afterparty-watchdog.pid ]'
echo 'WATCHDOG="on"' > $T/d/config
watchdog_ctl
check "Watchdog aus ohne Gerät" '[ ! -e $T/r/afterparty-watchdog.pid ]'
: > $T/watchdog
WDDEV=$T/watchdog
watchdog_ctl; sleep 0.3
check "Watchdog scharf, Lebenszeichen-Datei übergeben" '[ -s $T/r/afterparty-watchdog.pid ] && grep -q -- "-watchdog $T/r/afterparty-hook.alive" $T/wd.args && [ "$(cat $T/d/watchdog-unstable)" = 1 ]'
kill "$(cat $T/r/afterparty-watchdog.pid)"; sleep 0.2
watchdog_ctl; kill "$(cat $T/r/afterparty-watchdog.pid)"; sleep 0.2
check "Neustart des Hooks zählt nicht als Gerätestart" '[ "$(cat $T/d/watchdog-unstable)" = 1 ]'
watchdog_ctl; wd1=$(cat $T/r/afterparty-watchdog.pid); watchdog_ctl
check "watchdog: a running one stays" 'kill -0 $wd1'
: > $T/r/afterparty-watchdog.renew; echo 3 > $T/d/watchdog-unstable; watchdog_ctl; sleep 0.2
check "watchdog: not renewed while it could not start again" 'kill -0 $wd1 && [ -e $T/r/afterparty-watchdog.renew ]'
echo 1 > $T/d/watchdog-unstable; watchdog_ctl; sleep 0.2
check "watchdog: renewed after a confirmed update" '! kill -0 $wd1 2>/dev/null && kill -0 "$(cat $T/r/afterparty-watchdog.pid)" && [ ! -e $T/r/afterparty-watchdog.renew ] && [ "$(cat $T/d/watchdog-unstable)" = 1 ]'
kill "$(cat $T/r/afterparty-watchdog.pid)"; sleep 0.2
rm -f $T/r/afterparty-watchdog.boot; watchdog_ctl; kill "$(cat $T/r/afterparty-watchdog.pid)"; sleep 0.2
rm -f $T/r/afterparty-watchdog.boot; watchdog_ctl; kill "$(cat $T/r/afterparty-watchdog.pid)"; sleep 0.2
rm -f $T/r/afterparty-watchdog.pid $T/r/afterparty-watchdog.boot
watchdog_ctl
check "nach 3 unruhigen Starts bleibt er aus" '[ ! -e $T/r/afterparty-watchdog.pid ] && [ -e $T/r/afterparty-watchdog.blocked ]'
echo "1900.00 1.00" > $T/up; watchdog_ctl; sleep 0.2
check "blocked, then 30 minutes of running: armed again" '[ -s $T/r/afterparty-watchdog.pid ] && [ ! -e $T/r/afterparty-watchdog.blocked ] && [ "$(cat $T/d/watchdog-unstable)" = 1 ]'
UPTIME_FILE=$_uf
echo 'WATCHDOG="off"' > $T/d/config
watchdog_ctl

# Invoke: dnsmasq fragt die Nameserver der Reihe nach (lokale Namen), genau einmal ergänzt
printf 'port=0\ndhcp-script=/data/afterparty/boot.sh\n' > $T/dnsmasq.conf
AFTERPARTY_DNSMASQ=$T/dnsmasq.conf dns_strict; AFTERPARTY_DNSMASQ=$T/dnsmasq.conf dns_strict
check "dnsmasq: strict-order genau einmal" '[ "$(grep -c "^strict-order" $T/dnsmasq.conf)" = 1 ] && grep -q "^port=0" $T/dnsmasq.conf'

# Zielgerät nur für diesen Test (Schnittstelle von target.sh ohne den Invoke): keine Invoke-Regeln, Firewall
# standardmäßig aus (eine alte Kette wird entfernt), FIREWALL=on schaltet ein
printf '# shellcheck shell=sh disable=SC2034\nTARGET_ID=standin\nTARGET_NAME="Stand-in"\nTARGET_FIREWALL=off\nTARGET_IFACE=eth9\n' > $T/d/target.sh
: > $T/d/config
unset WIFI_IFACE   # vom ersten Laden exportiert; cfg sähe es sonst als Einstellung
. "$ROOT/device/afterparty/hook.sh"
check "Stand-in: Umgebung" '[ "$AFTERPARTY_TARGET" = standin ] && [ "$AFTERPARTY_NAME" = Stand-in ] && [ "$WIFI_IFACE" = eth9 ]'
check "Stand-in: keine Setup-AP-Regeln" '! echo "$(fw_rules)" | grep -q p2p0'
: > $T/ipt.log
firewall
check "Stand-in: Firewall aus, alte Kette entfernt" 'grep -q "^-X AFTERPARTY" $T/ipt.log && ! grep -q -- "-A AFTERPARTY_NEW" $T/ipt.log && [ ! -e $T/r/afterparty-fw.rules ]'
: > $T/ipt.log
firewall
check "Stand-in: aus bleibt aus (kein iptables-Aufruf)" '[ ! -s $T/ipt.log ]'
echo 'FIREWALL="on"' > $T/d/config
firewall
check "Stand-in: FIREWALL=on baut die Kette" 'grep -q "^-E AFTERPARTY_NEW AFTERPARTY" $T/ipt.log'

# Ohne target.sh: kein Zielgerät gemeldet (afterpartyd nimmt dann TARGET aus der config), Firewall aus, keine Tonkette
# hinter einer Grundkonfiguration der alsa-lib, keine Ausgabe oder Karte aus der config für die Dienste
rm $T/d/target.sh
printf 'ALSA_CARD="2"\nALSA_OUTPUT="pulse"\n' > $T/d/config
unset WIFI_IFACE ALSA_CONFIG_PATH ALSA_CARD AFTERPARTY_OUT
. "$ROOT/device/afterparty/hook.sh"
check "ohne target.sh: kein Zielgerät, Firewall aus" '[ -z "$AFTERPARTY_TARGET" ] && [ "$TARGET_FIREWALL" = off ]'
check "ohne target.sh: nur die eigene Tonkette" '[ -z "${ALSA_CONFIG_PATH:-}" ] && [ -z "${ALSA_CARD:-}" ] && [ -z "${AFTERPARTY_OUT:-}" ]'
: > $T/d/config


# Dauer der Schritte: langsame (ab 5 s) ins Protokoll, schnelle nicht (kein Schreiben je Durchlauf); Laufzeit aus
# einer nachgebildeten /proc/uptime. Jeder Schritt der Schleife läuft über phase.
UPTIME_FILE=$T/uptime; echo "1000.00 5.00" > $T/uptime; : > $T/d/hook.log
slow_step(){ echo "1006.57 5.00" > $T/uptime; return 3; }
fast_step(){ echo "1007.01 5.00" > $T/uptime; }
phase slow_step; rc=$?; phase fast_step
check "langsamer Schritt protokolliert, Rückgabewert bleibt" 'grep -q "Hook: slow_step took 6.5 s" $T/d/hook.log && [ $rc = 3 ]'
check "schneller Schritt nicht protokolliert" '! grep -q fast_step $T/d/hook.log'
echo "1009.08 5.00" > $T/uptime; mono_cs
check "Hundertstel mit führender Null" '[ "$mono" = 100908 ]'
check "Schleife: jeder Schritt über phase" '(for f in target_tick harden firewall sounds_mount services update_watch watchdog_ctl target_net time_sync rotate_logs; do
  sed -n "/^while :; do/,/^done/p" "$ROOT/device/afterparty/hook.sh" | grep -q "phase $f" || exit 1; done)'


# Wecken (SIGUSR1 von afterpartyd): ein Signal mitten im Durchlauf geht nicht verloren (nächster Durchlauf sofort),
# eines während der Pause beendet sie.
hook_traps; wake=0
kill -USR1 $$; t0=$(cut -d. -f1 /proc/uptime); hook_sleep 5; t1=$(cut -d. -f1 /proc/uptime)
check "Signal im Durchlauf: keine Pause danach" '[ $((t1 - t0)) -le 1 ]'
( sleep 1; kill -USR1 $$ ) & t0=$(cut -d. -f1 /proc/uptime); hook_sleep 8; t1=$(cut -d. -f1 /proc/uptime)
check "Signal in der Pause: endet sie" '[ $((t1 - t0)) -le 3 ]'
t0=$(cut -d. -f1 /proc/uptime); hook_sleep 2; t1=$(cut -d. -f1 /proc/uptime)
check "ohne Signal: volle Pause" '[ $((t1 - t0)) -ge 1 ]'
trap - USR1

# Bestätigtes Update: die Rücknahme-Kopie (.prev) bleibt, auch bei knappem Platz (ein Fehler, der Tage später auffällt,
# lässt sich so noch mit einem Befehl zurücknehmen); Platz für das nächste Update schafft afterpartyd beim Auspacken
mkdir -p $T/d/.prev/bin; echo alt > $T/d/.prev/bin/x; echo 5 > $T/d/update-pending; UPTIME_FILE=$T/up2; echo "43.10 1.00" > $T/up2; echo 5 > $T/wall
printf '#!/bin/sh\necho "Filesystem 1K-blocks Used Available Use%% Mounted"\necho "/dev/x 125952 100000 20000 80%% /data"\n' > $T/bin/df
chmod 755 $T/bin/df
echo 2 > $T/d/update-starts
update_watch
check "Durchlauf erreicht: Zähler der Starts gelöscht" '[ ! -e $T/d/update-starts ]'
# 10 Minuten laufen, nicht 10 Minuten nach der Uhr: weder ihr Sprung nach dem Start noch die Zeit ohne Strom zählen
echo 1800000000 > $T/wall; echo "86.00 1.00" > $T/up2; update_watch
check "Uhr springt: Update nicht bestätigt" '[ -e $T/d/update-pending ]'
echo "640.00 1.00" > $T/up2; update_watch
check "597 s gelaufen: noch nicht" '[ -e $T/d/update-pending ]'
rm -f $T/r/* $T/r/afterparty/update.seen; echo "20.00 1.00" > $T/up2; update_watch; echo "600.00 1.00" > $T/up2; update_watch
check "Neustart dazwischen: zählt von vorn" '[ -e $T/d/update-pending ]'
echo 1800000900 > $T/d/update-pending; echo "640.00 1.00" > $T/up2; update_watch
check "nächstes Update im selben Lauf: zählt von vorn" '[ -e $T/d/update-pending ]'
# /run ist für alle beschreibbar: eine dort untergeschobene Datei gilt nicht, Unsinn und ein Beginn in der Zukunft auch nicht
echo "1800000900 1" > $T/r/afterparty-update.seen; rm -f $T/r/afterparty/update.seen; update_watch
check "untergeschobener Beginn in /run: nicht bestätigt" '[ -e $T/d/update-pending ]'
echo "1800000900 a[1]" > $T/r/afterparty/update.seen; update_watch
check "unlesbarer Beginn: zählt ab jetzt" '[ -e $T/d/update-pending ] && [ "$(cat $T/r/afterparty/update.seen)" = "1800000900 640" ]'
echo "1800000900 9999" > $T/r/afterparty/update.seen; update_watch
check "Beginn in der Zukunft: zählt ab jetzt" '[ "$(cat $T/r/afterparty/update.seen)" = "1800000900 640" ]'
echo "1241.00 1.00" > $T/up2; update_watch; UPTIME_FILE=/proc/uptime
check "bestätigt, Rücknahme-Kopie bleibt bei knappem Platz" '[ ! -e $T/d/update-pending ] && [ -f $T/d/.prev/bin/x ] && [ -e $T/r/afterparty-watchdog.renew ]'
rm -f $T/bin/df; rm -rf $T/d/.prev

# Alle Einstellungen löschen: ein unterbrochenes Löschen setzt der Start vor den Diensten fort, sonst nichts
mkdir -p $T/d/bin
printf '#!/bin/sh\necho "$*" >> %s/erase.calls\n' "$T" > $T/d/bin/afterpartyd; chmod 755 $T/d/bin/afterpartyd
erase_resume
check "ohne Merker kein Löschen" '[ ! -e $T/erase.calls ]'
echo "files 0" > $T/d/erase-pending
erase_resume
check "Merker: afterpartyd -erase-resume" '[ "$(cat $T/erase.calls)" = "-erase-resume" ]'
check "beim Start vor den Diensten" 'sed -n "/^update_interrupted$/,/^while :; do$/p" "$ROOT/device/afterparty/hook.sh" | grep -qx erase_resume'
rm -f $T/d/erase-pending $T/d/bin/afterpartyd $T/erase.calls

exit $fail
