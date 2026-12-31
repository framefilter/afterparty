#!/bin/sh
# Härtung je Lautsprecher (alles aus, solange die config nichts sagt): Kernel-Einstellungen (HARDEN_SYSCTL), Quellen je
# Port mit Probezeit (FIREWALL_FROM, hook.sh --confirm-firewall), Bluetooth-Funk aus (SERVICE_BLUETOOTH=off),
# dnsmasq ohne root (DNSMASQ_USER), kein Hersteller-sshd mehr. /proc/sys, rfkill, iptables, init und mount sind nachgebildet.
# Mehrzeilige Ausgaben erst einsammeln, dann mit grep -q prüfen (Grund: tests/hook_test.sh, Kopf).
#   sh tests/lockdown_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r HOOK_LIB=1 AFTERPARTY_SYSCTL=$T/sys AFTERPARTY_RFKILL=$T/rfkill \
  AFTERPARTY_DNSMASQ=$T/dnsmasq.conf AFTERPARTY_DNSMASQ_SRC=$T/vendor AFTERPARTY_DNSMASQ_BIN=$T/bin/dnsmasq AFTERPARTY_DNSMASQ_DIR=$T/data/afterparty-dns \
  AFTERPARTY_VENDOR_SSHD="$T/usr/sbin/dropbearmulti $T/usr/bin/dropbearmulti" \
  AFTERPARTY_DATA_ROOT=$T/data AFTERPARTY_DATA_DIRS="misc misc/bt crash" AFTERPARTY_BOOT_CHAIN="$T/dnsmasq.conf $T/data/afterparty-dns" \
  AFTERPARTY_DNS_OWNERS="0 1013 $(id -u)"
mkdir -p $T/d/services $T/d/log $T/r $T/bin $T/vendor $T/usr/sbin $T/usr/bin $T/data
# $D ist auf dem Gerät nur für root zugänglich (Schlüssel, Zugangsdaten)
chmod 700 $T/d
echo 1000 > $T/now; echo 5 > $T/wall   # Laufzeit seit dem Einschalten; Uhr
cat > $T/bin/date <<'S'
#!/bin/sh
case "${1:-}" in +%s) cat "$NOWFILE" ;; *) echo "2026-12-19 12:00:00" ;; esac
S
for c in iptables start stop mount umount; do printf '#!/bin/sh\necho "%s $*" >> "$CALLS"\n' $c > $T/bin/$c; done
chmod 755 $T/bin/*
export PATH=$T/bin:$PATH NOWFILE=$T/wall CALLS=$T/calls UPTIME_FILE=$T/now
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
val(){ cat "$T/sys/$1"; }
# offen <datei>: kann ein anderer Benutzer jedes Verzeichnis bis zur Datei durchqueren und sie lesen?
offen(){ p=$1; case $(stat -c %a "$p") in *[4567]) ;; *) return 1 ;; esac; p=$(dirname "$p")
  while [ "$p" != "$T" ]; do case $(stat -c %a "$p") in *[1357]) ;; *) return 1 ;; esac; p=$(dirname "$p"); done; }

# /proc/sys eines alten Kernels (3.8: ohne die TCP-Korrekturen von 2016/2019)
for k in net/ipv4/conf/all/accept_redirects=1 net/ipv4/conf/default/accept_redirects=1 net/ipv4/conf/wlan0/accept_redirects=1 \
  net/ipv4/conf/all/send_redirects=1 net/ipv4/conf/wlan0/send_redirects=1 net/ipv4/conf/wlan0/secure_redirects=1 \
  net/ipv4/tcp_challenge_ack_limit=100 net/ipv4/tcp_sack=1 net/ipv4/icmp_echo_ignore_broadcasts=0 \
  kernel/kptr_restrict=0 kernel/dmesg_restrict=0 kernel/sysrq=1 fs/protected_symlinks=0 fs/protected_hardlinks=0; do
  mkdir -p "$T/sys/$(dirname "${k%%=*}")"; echo "${k#*=}" > "$T/sys/${k%%=*}"
done
mkdir -p $T/rfkill/rfkill0 $T/rfkill/rfkill1
echo wlan > $T/rfkill/rfkill0/type; echo 0 > $T/rfkill/rfkill0/soft
echo bluetooth > $T/rfkill/rfkill1/type; echo 0 > $T/rfkill/rfkill1/soft
# dnsmasq des Geräts: kennt nur "shell" (Android-Namen), beendet sich sonst sofort
printf '#!/bin/sh\ncase "$*" in *--user=shell*) exec sleep 5 ;; esac\necho "dnsmasq: unknown user or group" >&2; exit 1\n' > $T/bin/dnsmasq
chmod 755 $T/bin/dnsmasq
cp "$ROOT/targets/invoke/target.sh" $T/d/target.sh
printf 'tcp 6053 esphome\n' > $T/d/ports.afterpartyd
: > $T/d/config

. "$ROOT/device/afterparty/hook.sh"

# ---- Kernel-Einstellungen ----
harden
check "HARDEN_SYSCTL fehlt: nichts geändert" '[ "$(val kernel/kptr_restrict)" = 0 ] && [ "$(val net/ipv4/tcp_sack)" = 1 ]'
echo 'HARDEN_SYSCTL="on"' > $T/d/config
harden
check "Umleitungen aus, auch je Schnittstelle" '[ "$(val net/ipv4/conf/wlan0/accept_redirects)" = 0 ] && [ "$(val net/ipv4/conf/all/send_redirects)" = 0 ] && [ "$(val net/ipv4/conf/wlan0/secure_redirects)" = 0 ]'
check "Kernel-Adressen, dmesg und SysRq sind nicht Sache von HARDEN_SYSCTL" '[ "$(val kernel/kptr_restrict)" = 0 ]'
data_guard
check "Kernel-Adressen und dmesg verborgen, SysRq aus" '[ "$(val kernel/kptr_restrict)" = 2 ] && [ "$(val kernel/dmesg_restrict)" = 1 ] && [ "$(val kernel/sysrq)" = 0 ]'
check "CVE-2016-5696: Challenge-ACK-Grenze hoch" '[ "$(val net/ipv4/tcp_challenge_ack_limit)" = 999999999 ]'
check "CVE-2019-11477: SACK aus (Kernel ohne tcp_min_snd_mss)" '[ "$(val net/ipv4/tcp_sack)" = 0 ]'
check "fehlende Einstellung übersprungen" '[ ! -e $T/sys/net/ipv4/icmp_ignore_bogus_error_responses ]'
harden
check "zweiter Durchlauf: Originale bleiben die ersten Werte" '[ "$(grep -c "^net/ipv4/tcp_sack " $T/r/afterparty/sysctl.orig)" = 1 ] && grep -q "^net/ipv4/tcp_sack 1$" $T/r/afterparty/sysctl.orig'
: > $T/d/config
harden
check "aus: Originale zurück" '[ "$(val net/ipv4/tcp_sack)" = 1 ] && [ "$(val kernel/kptr_restrict)" = 2 ] && [ "$(val net/ipv4/tcp_challenge_ack_limit)" = 100 ] && [ ! -e $T/r/afterparty/sysctl.orig ]'
echo 1 > $T/sys/net/ipv4/tcp_min_snd_mss; echo 'HARDEN_SYSCTL="on"' > $T/d/config
harden
check "Kernel mit SACK-Korrektur: SACK bleibt an" '[ "$(val net/ipv4/tcp_sack)" = 1 ]'
: > $T/d/config; harden; rm $T/sys/net/ipv4/tcp_min_snd_mss
# Originale nur in $RL (nur root): eine in /run (für alle beschreibbar) untergeschobene Liste wird nicht gelesen, und
# auch eine Liste mit Pfaden aus /proc/sys hinaus schreibt nicht daneben
echo alt > $T/opfer-sysctl
printf 'kernel/sysrq 7\n../../opfer-sysctl boese\n' > $T/r/afterparty-sysctl.orig
harden
check "untergeschobene Originale in /run nicht gelesen" '[ "$(val kernel/sysrq)" != 7 ] && [ "$(cat $T/opfer-sysctl)" = alt ]'
mkdir -p $T/r/afterparty; printf 'kernel/sysrq 0\n../../opfer-sysctl boese\n' > $T/r/afterparty/sysctl.orig
harden
check "Originale: Pfad aus /proc/sys hinaus nicht geschrieben" '[ "$(cat $T/opfer-sysctl)" = alt ] && [ ! -e $T/r/afterparty/sysctl.orig ]'
rm -f $T/r/afterparty-sysctl.orig

# ---- Quellen je Port mit Probezeit ----
r=$(fw_rules | fw_restrict)
check "FIREWALL_FROM fehlt: Ports für alle offen" 'echo "$r" | grep -qx -- "-p tcp --dport 22 -j RETURN" && echo "$r" | grep -qx -- "-p tcp --dport 6053 -j RETURN"'
echo 'FIREWALL_FROM="22=10.0.0.0/24,192.168.1.10 6053,8009=192.168.1.10 80=unsinn x=1.2.3.4"' > $T/d/config
r=$(fw_rules | fw_restrict)
check "SSH nur aus dem Netz und vom Rechner" 'echo "$r" | grep -qx -- "-p tcp -s 10.0.0.0/24 --dport 22 -j RETURN" && echo "$r" | grep -qx -- "-p tcp -s 192.168.1.10 --dport 22 -j RETURN" && ! echo "$r" | grep -qx -- "-p tcp --dport 22 -j RETURN"'
check "ESPHome nur vom Home-Assistant-Rechner" 'echo "$r" | grep -qx -- "-p tcp -s 192.168.1.10 --dport 6053 -j RETURN" && ! echo "$r" | grep -qx -- "-p tcp --dport 6053 -j RETURN"'
check "ungültige Angaben ändern nichts (Port 80 offen)" 'echo "$r" | grep -qx -- "-p tcp --dport 80 -j RETURN" && ! echo "$r" | grep -q unsinn'
check "Setup-AP-Regeln unverändert, DROP am Ende" 'echo "$r" | grep -qx -- "-i p2p0 -p tcp --dport 443 -j RETURN" && [ "$(echo "$r" | tail -n 1)" = "-j DROP" ]'
check "Probezeit gemeldet" 'grep -q "on trial" $T/d/hook.log'
echo 1299 > $T/now; echo 1800000000 > $T/wall
check "in der Probezeit: gilt" 'echo "$(fw_rules | fw_restrict)" | grep -q -- "-s 192.168.1.10 --dport 6053"'
echo 1300 > $T/now
r=$(fw_rules | fw_restrict)
check "nach 5 Minuten ohne Bestätigung: zurückgenommen" 'echo "$r" | grep -qx -- "-p tcp --dport 22 -j RETURN" && ! echo "$r" | grep -q -- "-s " && grep -q "not confirmed" $T/d/hook.log'
printf '1800000000\n%s\n' "$(sed 1d $T/r/afterparty/fw-trial)" > $T/r/afterparty/fw-trial; fw_rules | fw_restrict >/dev/null
check "Beginn der Probe liegt in der Zukunft (Uhrzeit aus einer älteren Fassung): zählt ab jetzt" '[ "$(head -n 1 $T/r/afterparty/fw-trial)" = 1300 ]'
echo 1600 > $T/now; fw_rules | fw_restrict >/dev/null
check "zurückgenommen: Bestätigen geht nicht mehr" '! sh "$ROOT/device/afterparty/hook.sh" --confirm-firewall >/dev/null'
rm -f $T/r/afterparty/fw-trial
fw_rules | fw_restrict >/dev/null
echo 1100 > $T/now
n=$(grep -c "hook started" $T/d/hook.log)
out=$(HOOK_LIB= sh "$ROOT/device/afterparty/hook.sh" --confirm-firewall)
check "neue Probe, bestätigt" '[ "$out" = confirmed ] && [ -s $T/d/firewall-from.confirmed ]'
check "Bestätigen startet keinen Hook" '[ "$(grep -c "hook started" $T/d/hook.log)" = "$n" ]'
echo 5000 > $T/now
check "bestätigt: gilt auch nach der Probezeit" 'echo "$(fw_rules | fw_restrict)" | grep -q -- "-s 10.0.0.0/24 --dport 22"'
( FW_OK=$T/zero-ok; echo 'FIREWALL_FROM="022=10.0.0.9"' > $T/d/config; fw_from_active(){ fw_from_spec; }; echo "-p tcp --dport 22 -j RETURN" | fw_restrict > $T/zero )
check "a leading zero in the port still limits it" '[ "$(cat $T/zero)" = "-p tcp -s 10.0.0.9 --dport 22 -j RETURN" ]'
echo 'FIREWALL_FROM="22=10.0.0.0/24"' > $T/d/config
r=$(fw_rules | fw_restrict)
check "geänderte Angabe: wieder auf Probe" 'echo "$r" | grep -qx -- "-p tcp -s 10.0.0.0/24 --dport 22 -j RETURN" && [ "$(sed 1d $T/r/afterparty/fw-trial)" = "22 10.0.0.0/24" ]'
: > $T/d/config
check "leer: keine Probe mehr" '[ -z "$(fw_rules | fw_restrict | grep -- "-s ")" ] && [ ! -e $T/r/afterparty/fw-trial ]'

# ---- Firewall früh beim Start (boot.sh) und Hersteller-Ports auch für bestehende Verbindungen zu ----
# DHCP-Name: ohne Client-ID (-C), wie das dhcpcd des Herstellers; sonst hält mancher Router das für ein zweites Gerät und
# vergibt nach dem nächsten Start eine andere Adresse
(ip(){ echo "    inet 10.0.0.5/24 scope global wlan0"; }; busybox(){ echo "busybox $*" >> $T/dhcp; }
 echo 'DHCP_HOSTNAME="raum"' > $T/d/config; dhcp_name)
: > $T/d/config
check "DHCP-Name ohne Client-ID gemeldet" 'grep -q "^busybox udhcpc .*-C " $T/dhcp && grep -q -- "-r 10.0.0.5 .*hostname:raum" $T/dhcp'

# Erstinstallation über adb: 5555 nur mit adb-install (install.sh, bis SSH geprüft ist) und nur im Heimnetz offen; sonst
# gäbe es keinen Weg mehr hinein, wenn SSH nach dem Neustart nicht hochkommt. Ohne die Datei zu, auch ohne disable-adb
closed(){ echo "$r" | grep -qx -- "-p tcp --dport 5555 -j DROP" && ! echo "$r" | grep -q -- "--dport 5555 -j RETURN"; }
rm -f $T/d/disable-adb $T/d/adb-install; r=$(fw_rules)
check "disable-adb fehlt, keine Installation: adb zu" closed
touch $T/d/adb-install; r=$(fw_rules)
check "während der Erstinstallation: adb nur im Heimnetz, nicht am Einrichtungs-Zugangspunkt" 'echo "$r" | grep -qx -- "-i wlan0 -p tcp --dport 5555 -j RETURN" && [ "$(echo "$r" | grep -c -- "--dport 5555 -j RETURN")" = 1 ] && echo "$r" | grep -qx -- "-i p2p0 -p tcp --dport 5555 -j DROP" && echo "$r" | grep -qx -- "-p tcp --dport 7777 -j DROP"'
touch $T/d/disable-adb; r=$(fw_rules)
check "disable-adb geht vor adb-install" closed
rm -f $T/d/adb-install
r=$(fw_rules | fw_restrict)
check "Hersteller-Ports gesperrt, vor der ESTABLISHED-Regel" 'echo "$r" | awk "/--dport 7777 -j DROP/{d=NR} /--dport 5555 -j DROP/{a=NR} /ESTABLISHED/{e=NR} END{exit !(d && a && d<e && a<e)}"'
check "lo zuerst, davor nur adb zu" '[ "$(echo "$r" | sed -n 2p)" = "-i lo -j RETURN" ] && [ "$(echo "$r" | head -n 1)" = "-i lo -p tcp --dport 5555 -j DROP" ]'
printf 'tcp 7777 hersteller-app\n' > $T/d/ports.local
check "selbst geöffneter Hersteller-Port bleibt offen" '! echo "$(fw_rules)" | grep -q -- "--dport 7777 -j DROP" && echo "$(fw_rules)" | grep -qx -- "-p tcp --dport 7777 -j RETURN"'
rm $T/d/ports.local
# iptables: noch keine Kette (-C und -D scheitern), sonst angenommen
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\ncase "$1" in -C|-D) exit 1 ;; esac\n' > $T/bin/iptables
: > $T/calls; rm -f $T/r/afterparty-fw.rules; n=$(grep -c "hook started" $T/d/hook.log); cp $T/r/afterparty-hook.pid $T/pid.vorher
HOOK_LIB= timeout 20 sh "$ROOT/device/afterparty/hook.sh" --firewall >/dev/null 2>&1
check "hook.sh --firewall: Kette gesetzt, kein Hook gestartet" 'grep -qx "iptables -A AFTERPARTY_NEW -j DROP" $T/calls && grep -q "iptables -I INPUT 1 -j AFTERPARTY_NEW" $T/calls && [ "$(grep -c "hook started" $T/d/hook.log)" = "$n" ] && cmp -s $T/pid.vorher $T/r/afterparty-hook.pid && [ -s $T/r/afterparty-fw.rules ]'
# eine Regel scheitert: unvollständige Kette nie einhängen, nächster Durchlauf versucht es neu
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\ncase "$1 $*" in -C*|-D*|*"--dport 22 "*) exit 1 ;; esac\n' > $T/bin/iptables
: > $T/calls; rm -f $T/r/afterparty-fw.rules
firewall
check "Regel gescheitert: Kette nicht eingehängt, gemeldet" '! grep -q "iptables -I INPUT" $T/calls && [ ! -e $T/r/afterparty-fw.rules ] && grep -q "ERROR: firewall rule failed" $T/d/hook.log'
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\n' > $T/bin/iptables

# the new chain cannot be put in place: the old one stays, nothing is noted as done
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\ncase "$1 $*" in -C*|-D*|-I*) exit 1 ;; esac\n' > $T/bin/iptables
: > $T/calls; rm -f $T/r/afterparty-fw.rules
firewall
check "neue Kette nicht einhängbar: alte bleibt, gemeldet" '! grep -q "iptables -D INPUT -j AFTERPARTY$" $T/calls && ! grep -q "iptables -X AFTERPARTY$" $T/calls && [ ! -e $T/r/afterparty-fw.rules ] && grep -q "ERROR: firewall chain could not be put in place" $T/d/hook.log'
# bad lines in ports.local: skipped and named once, the firewall comes up with all the others
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\ncase "$1 $*" in -C*|-D*) exit 1 ;; esac\nfor p; do case $p in *[*a-z]80*|99999|90:80) exit 1 ;; esac; done\n' > $T/bin/iptables
printf 'tcp 7001\r\nudp 7002:7003 range\ntcp 99999\ntcp 80a\ntcp 90:80\ntcp 8*\n# tcp 7004\ntcp\t7005\ntcp 07006\nudp 65000:\ntcp :90\ntcp :\n' > $T/d/ports.local
: > $T/calls; rm -f $T/r/afterparty-fw.rules
firewall; firewall; r=$(fw_rules)
check "ports.local mit Fehlern: gültige Zeilen offen" '(for p in 7001 7002:7003 7005 7006 65000:65535 0:90; do echo "$r" | grep -qxe "-p [a-z]* --dport $p -j RETURN" || exit 1; done)'
check "ports.local mit Fehlern: ungültige und Kommentare nicht" '! echo "$r" | grep -qE -- "--dport (99999|80a|90:80|8\*|7004)"'
check "ports.local mit Fehlern: Firewall steht trotzdem" 'grep -qx "iptables -A AFTERPARTY_NEW -j DROP" $T/calls && grep -q "iptables -I INPUT 1 -j AFTERPARTY_NEW" $T/calls && [ -s $T/r/afterparty-fw.rules ]'
check "ports.local mit Fehlern: einmal gemeldet" '[ "$(grep -c "line without a valid port skipped: tcp 99999;tcp 80a;tcp 90:80;tcp 8\*;tcp :;" $T/d/hook.log)" = 1 ]'
rm $T/d/ports.local
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\n' > $T/bin/iptables

# ---- Bluetooth-Funk ----
bt_radio
check "Vorgabe: Bluetooth-Funk bleibt an" '[ "$(cat $T/rfkill/rfkill1/soft)" = 0 ]'
echo 'SERVICE_BLUETOOTH="off"' > $T/d/config
bt_radio
check "SERVICE_BLUETOOTH=off: Funk gesperrt, WLAN nicht" '[ "$(cat $T/rfkill/rfkill1/soft)" = 1 ] && [ "$(cat $T/rfkill/rfkill0/soft)" = 0 ]'
: > $T/d/config
bt_radio
check "wieder an: entsperrt" '[ "$(cat $T/rfkill/rfkill1/soft)" = 0 ]'
echo 1 > $T/rfkill/rfkill1/soft
bt_radio
check "fremde Sperre bleibt" '[ "$(cat $T/rfkill/rfkill1/soft)" = 1 ]'

# ---- dnsmasq ohne root ----
printf 'resolv-file=/etc/dnsmasq-resolv.conf\nuser=root\ngroup=root\naddn-hosts=/etc/dnsmasq-hosts\ndhcp-script=/data/afterparty/boot.sh\n' > $T/dnsmasq.conf
cp $T/dnsmasq.conf $T/d/dnsmasq.conf.orig
printf 'nameserver 192.168.1.1\n' > $T/vendor/dnsmasq-resolv.conf; printf '127.0.0.1 localhost\n' > $T/vendor/dnsmasq-hosts
chmod 600 $T/vendor/*
echo 'DNSMASQ_USER="root"' > $T/d/config; dns_user
check "DNSMASQ_USER=root: unverändert" 'cmp -s $T/dnsmasq.conf $T/d/dnsmasq.conf.orig'
: > $T/d/config; dns_user
check "DNSMASQ_USER fehlt: shell" 'grep -qx "user=shell" $T/dnsmasq.conf'
echo 'DNSMASQ_USER="shell"' > $T/d/config
dns_user
check "dnsmasq läuft als shell, liest Kopien" 'grep -qx "user=shell" $T/dnsmasq.conf && grep -qx "group=shell" $T/dnsmasq.conf && grep -qx "resolv-file=$T/data/afterparty-dns/dnsmasq-resolv.conf" $T/dnsmasq.conf && grep -qx "addn-hosts=$T/data/afterparty-dns/dnsmasq-hosts" $T/dnsmasq.conf'
check "Kopien auch ohne root erreichbar (nicht im nur für root offenen \$D)" 'offen "$(sed -n "s/^resolv-file=//p" $T/dnsmasq.conf)" && offen "$(sed -n "s/^addn-hosts=//p" $T/dnsmasq.conf)"'
check "Haken unverändert, Kopie gleich dem Original" 'grep -qx "dhcp-script=/data/afterparty/boot.sh" $T/dnsmasq.conf && cmp -s $T/vendor/dnsmasq-resolv.conf $T/data/afterparty-dns/dnsmasq-resolv.conf'
printf 'nameserver 192.168.1.2\n' > $T/vendor/dnsmasq-resolv.conf
dns_user
check "neue Nameserver vom DHCP: Kopie folgt" 'grep -q 192.168.1.2 $T/data/afterparty-dns/dnsmasq-resolv.conf'
echo 'DNSMASQ_USER="nobody"' > $T/d/config
cp $T/d/dnsmasq.conf.orig $T/dnsmasq.conf
dns_user
check "Name, den dnsmasq nicht kennt (nobody): unverändert" 'cmp -s $T/dnsmasq.conf $T/d/dnsmasq.conf.orig && grep -q "does not know user/group nobody" $T/d/hook.log'
echo 'DNSMASQ_USER="shell"' > $T/d/config; dns_user; echo 'DNSMASQ_USER="root"' > $T/d/config
dns_user
check "wieder root: Werte des Herstellers zurück" 'cmp -s $T/dnsmasq.conf $T/d/dnsmasq.conf.orig'

# ---- /data und die Startkette (der Hersteller setzt /data bei jedem Start auf 0777) ----
mkdir -p $T/data/misc $T/data/crash; chmod 777 $T/data $T/data/misc; echo 0 > $T/sys/fs/protected_symlinks
data_guard
check "/data und misc: 1777 (klebrig, dhcpcd darf weiter anlegen)" '[ "$(stat -c %a $T/data)" = 1777 ] && [ "$(stat -c %a $T/data/misc)" = 1777 ]'
check "protected_symlinks an, auch ohne HARDEN_SYSCTL" '[ "$(val fs/protected_symlinks)" = 1 ]'
check "Laufzeit-Dateien nur für root (0700)" '[ "$(stat -c %a $T/r/afterparty)" = 700 ] && [ ! -L $T/r/afterparty ]'
rm -rf $T/r/afterparty; mkdir -p $T/elsewhere; ln -s $T/elsewhere $T/r/afterparty
data_guard
check "untergeschobener Verweis statt Laufzeit-Verzeichnis: ersetzt" '[ -d $T/r/afterparty ] && [ ! -L $T/r/afterparty ] && [ "$(stat -c %a $T/r/afterparty)" = 700 ]'
grep -q "boot chain" $T/d/hook.log && echo "FEHLER Startkette in Ordnung, trotzdem gemeldet" && fail=1
# Verweis, wo ein Verzeichnis erwartet wird: das Ziel behält seinen Modus, der Verweis kommt beiseite
mkdir -p $T/victim; chmod 755 $T/victim; ln -s $T/victim $T/data/misc/bt
data_guard
check "Verweis statt /data/misc/bt: Ziel unverändert, beiseite gelegt, neu angelegt" '[ "$(stat -c %a $T/victim)" = 755 ] && [ ! -L $T/data/misc/bt ] && [ "$(stat -c %a $T/data/misc/bt)" = 1777 ] && ls -d $T/data/misc/.afterparty-refused.*/bt >/dev/null 2>&1 && grep -q "$T/data/misc/bt was not ours" $T/d/hook.log'
# Tausch zwischen Prüfung und chmod: stat (nachgebildet) ersetzt misc durch einen Verweis, während der Hook prüft
cat > $T/bin/stat <<S
#!/bin/sh
if [ -e $T/swap ]; then
  for a; do l=\$a; done
  if [ "\$l" = $T/data/misc ] || [ "\$(pwd -P)" = $T/data/misc ]; then
    rm $T/swap; mv $T/data/misc $T/data/misc.alt; ln -s $T/victim $T/data/misc
  fi
fi
exec $(command -v stat) "\$@"
S
chmod 755 $T/bin/stat; chmod 777 $T/data/misc; touch $T/swap
data_guard
check "Tausch während der Prüfung: Ziel bleibt 755" '[ ! -e $T/swap ] && [ "$(stat -c %a $T/victim)" = 755 ]'
rm $T/data/misc; mv $T/data/misc.alt $T/data/misc
# dasselbe in boot.sh (läuft vor dem Hook)
mkdir -p $T/boot; cp "$ROOT/targets/invoke/boot.sh" $T/boot/
printf 'echo migrate $* >> "$CALLS"\n' > $T/boot/migrate.sh; printf 'echo "hook $*" >> "$CALLS"\n' > $T/boot/hook.sh
printf '#!/bin/sh\necho "setsid $*" >> "$CALLS"\n' > $T/bin/setsid; chmod 755 $T/bin/setsid
chmod 777 $T/data $T/data/misc $T/data/crash; rmdir $T/data/misc/bt; ln -s $T/victim $T/data/misc/bt; echo 0 > $T/sys/fs/protected_symlinks
: > $T/calls; mv $T/r/afterparty-hook.pid $T/pid.test
sh $T/boot/boot.sh init
mv $T/pid.test $T/r/afterparty-hook.pid
check "boot.sh: Umzug, dann Firewall, dann der Hook (migrate.sh vor allem, was \$D liest)" '[ "$(head -n 2 $T/calls)" = "$(printf "migrate\nhook --firewall")" ] && grep -q "^setsid" $T/calls'
# von dnsmasq bei dessen Start gerufen (Elternprozess dnsmasq): migrate.sh erfährt es
mkdir -p $T/proc/$$; echo dnsmasq > $T/proc/$$/comm; : > $T/calls; mv $T/r/afterparty-hook.pid $T/pid.test
AFTERPARTY_PROC=$T/proc sh $T/boot/boot.sh init
mv $T/pid.test $T/r/afterparty-hook.pid
check "boot.sh von dnsmasq gestartet: migrate.sh dnsmasq-start" '[ "$(head -n 1 $T/calls)" = "migrate dnsmasq-start" ]'
check "boot.sh: /data, misc, crash 1777, protected_symlinks an" '[ "$(stat -c %a $T/data)" = 1777 ] && [ "$(stat -c %a $T/data/misc)" = 1777 ] && [ "$(stat -c %a $T/data/crash)" = 1777 ] && [ "$(val fs/protected_symlinks)" = 1 ]'
check "boot.sh: Verweis statt Verzeichnis, Ziel unverändert" '[ "$(stat -c %a $T/victim)" = 755 ]'
rm $T/data/misc/bt; chmod 777 $T/data/misc; touch $T/swap
sh $T/boot/boot.sh init
check "boot.sh: Tausch während der Prüfung, Ziel bleibt 755" '[ ! -e $T/swap ] && [ "$(stat -c %a $T/victim)" = 755 ]'
rm $T/data/misc; mv $T/data/misc.alt $T/data/misc; rm $T/bin/stat
# Pid-Datei des Hooks: ein untergeschobener Verweis wird ersetzt, nicht beschrieben
echo opfer > $T/opfer-pid; rm -f $T/r/afterparty-hook.pid; ln -s $T/opfer-pid $T/r/afterparty-hook.pid
( . "$ROOT/device/afterparty/hook.sh" )
check "Pid-Datei: Verweis ersetzt, Ziel unverändert" '[ "$(cat $T/opfer-pid)" = opfer ] && [ ! -L $T/r/afterparty-hook.pid ] && [ -s $T/r/afterparty-hook.pid ]'

mv $T/data/afterparty-dns $T/data/dns-echt; ln -s $T/elsewhere $T/data/afterparty-dns
data_guard; data_guard
check "Startkette: Verweis gemeldet, einmal" '[ "$(grep -c "boot chain: $T/data/afterparty-dns" $T/d/hook.log)" = 1 ]'
rm $T/data/afterparty-dns; mv $T/data/dns-echt $T/data/afterparty-dns
# Liegengebliebene Kopien in $D (etwa der config samt Passwort-Hash): einmal melden, nie selbst löschen
echo 'WEB_PASSWORD_HASH="x"' > $T/d/config.round9.bak
data_guard; data_guard
check "Kopie *.bak in \$D: einmal gemeldet, nicht gelöscht" '[ "$(grep -c "config.round9.bak" $T/d/hook.log)" = 1 ] && [ -e $T/d/config.round9.bak ]'
rm $T/d/config.round9.bak
# Dateien in $D gehören root und sind für niemanden sonst schreibbar (install.sh entpackte früher mit der Nummer des
# Installationsrechners). Fremdes (hier: für andere schreibbar) wird nie übernommen: mit dem Inhalt aus der
# Prüfsummenliste des Pakets durch eine eigene Kopie ersetzt, sonst beiseitegelegt. Nichts wird über einen Pfad
# geändert, den jemand tauschen könnte; Verweise bleiben, wie sie sind.
mkdir -p $T/d/lib $T/d/bin $T/d/sub
echo pod > $T/d/podium.conf; chmod 666 $T/d/podium.conf; ino=$(stat -c %i $T/d/podium.conf)
echo fremd > $T/d/bin/unbekannt; chmod 777 $T/d/bin/unbekannt
echo gruppe > $T/d/bin/gruppe; chmod 775 $T/d/bin/gruppe
echo inhalt > $T/d/bin/tausch; chmod 666 $T/d/bin/tausch
chmod 777 $T/d/sub; echo x > $T/d/sub/drin
mkdir -p $T/d/gdir; chmod 775 $T/d/gdir
echo opfer > $T/outside; chmod 666 $T/outside; ln -sf $T/outside $T/d/link-out
# fremd mit setuid: die Kopie bekommt die Rechte aus der Liste, nie setuid
echo prog > $T/d/bin/suid; chmod 4777 $T/d/bin/suid
(cd $T/d && for f in ./podium.conf ./bin/tausch; do echo "$(sha256sum $f | cut -d" " -f1) 644 $f"; done
  echo "$(sha256sum ./bin/suid | cut -d" " -f1) 4755 ./bin/suid") > $T/d/lib/afterparty-manifest.sha256
chmod 755 $T/d/lib; chmod 644 $T/d/lib/afterparty-manifest.sha256
# Tausch zwischen Prüfung und Handlung: stat meldet die Datei, danach ist sie ein Verweis auf ein root-Ziel
cat > $T/bin/stat <<S
#!/bin/sh
for a; do :; done
out=\$($(command -v stat) "\$@") || exit 1
if [ "\$a" = tausch ] && [ ! -e $T/swapped ]; then : > $T/swapped; mv tausch $T/tausch.echt; ln -s $T/outside tausch; fi
echo "\$out"
S
chmod 755 $T/bin/stat
chmod 777 $T/d $T/d/log; echo 'SSH="on"' > $T/d/config; echo tcp > $T/d/ports.local; chmod 666 $T/d/config $T/d/ports.local $T/d/dnsmasq.conf.orig   # as after an install over adb
rm -f $RL/owners-checked; data_guard; rm $T/bin/stat
check "\$D offen für alle (Installation über adb): nur noch für root, config, Ports und Log bleiben" '[ "$(stat -c %a $T/d)" = 700 ] && [ "$(stat -c %a $T/d/log)" = 700 ] && [ "$(cat $T/d/config)" = "SSH=\"on\"" ] && [ "$(stat -c %a $T/d/config)" = 644 ] && [ "$(cat $T/d/ports.local)" = tcp ] && [ -s $T/d/dnsmasq.conf.orig ]'
rm $T/d/ports.local; : > $T/d/config
mkdir -p $T/snd; : > $T/snd/pcmC1D0c; : > $T/snd/pcmC1D0p; chmod 777 $T/snd/pcm*
AFTERPARTY_SND=$T/snd; mic_private; unset AFTERPARTY_SND
check "Mikrofon nur für root, Wiedergabe bleibt offen" '[ "$(stat -c %a $T/snd/pcmC1D0c)" = 600 ] && [ "$(stat -c %a $T/snd/pcmC1D0p)" = 777 ]'
check "adb auch für Programme auf dem Lautsprecher zu, vor der Regel für lo" 'fw_rules | head -n 1 | grep -qx -- "-i lo -p tcp --dport 5555 -j DROP"'
check "\$D: fremde Datei mit Paketinhalt durch eigene Kopie ersetzt (neue Inode, 644)" '[ "$(cat $T/d/podium.conf)" = pod ] && [ "$(stat -c %a $T/d/podium.conf)" = 644 ] && [ "$(stat -c %i $T/d/podium.conf)" != "$ino" ]'
check "\$D: fremde Datei ohne Paketinhalt beiseitegelegt" '[ ! -e $T/d/bin/unbekannt ] && ls $T/d/bin/.afterparty-refused.*/unbekannt >/dev/null 2>&1'
check "\$D: eigene, für die Gruppe schreibbare Datei: Kopie 755" '[ "$(cat $T/d/bin/gruppe)" = gruppe ] && [ "$(stat -c %a $T/d/bin/gruppe)" = 755 ]'
check "\$D: für alle schreibbares Verzeichnis beiseitegelegt, darin nichts geändert" '[ ! -e $T/d/sub ] && [ "$(stat -c %a $T/d/.afterparty-refused.*/sub)" = 777 ]'
check "\$D: Verzeichnis nur über cd -P repariert" '[ "$(stat -c %a $T/d/gdir)" = 755 ]'
check "\$D: Tausch gegen einen Verweis: Ziel unverändert" '[ -e $T/swapped ] && [ "$(cat $T/outside)" = opfer ] && [ "$(stat -c %a $T/outside)" = 666 ]'
check "\$D: Verweise bleiben, Ziel unverändert" '[ -L $T/d/link-out ]'
check "\$D: fremde Datei mit setuid: Kopie 0755 ohne Sonderrechte" '[ "$(cat $T/d/bin/suid)" = prog ] && [ "$(stat -c %a $T/d/bin/suid)" = 755 ]'
# Liste, die für andere schreibbar ist: gilt als nicht da, nichts wird nach ihr ersetzt
echo neu > $T/d/bin/fremd2; chmod 666 $T/d/bin/fremd2
(cd $T/d && echo "$(sha256sum ./bin/fremd2 | cut -d" " -f1) 644 ./bin/fremd2") > $T/d/lib/afterparty-manifest.sha256
chmod 666 $T/d/lib/afterparty-manifest.sha256
rm -f $RL/owners-checked; data_guard
check "\$D: unsichere Prüfsummenliste nicht verwendet: beiseitegelegt" '[ ! -e $T/d/bin/fremd2 ] && ls $T/d/bin/.afterparty-refused.*/fremd2 >/dev/null 2>&1'
rm -rf $T/d/podium.conf $T/d/bin/unbekannt $T/d/bin/gruppe $T/d/bin/tausch $T/d/bin/suid $T/d/gdir $T/d/link-out $T/d/.afterparty-refused.* $T/d/bin/.afterparty-refused.* $T/d/lib $T/swapped $T/tausch.echt
# podium.conf und CA-Bündel: ersetzte die Hook-Reparatur die Quelle, zeigt /proc/mounts "(deleted)"; neu einhängen,
# ohne podium neu zu starten (gleicher Inhalt). Ein aktueller Mount bleibt, wie er ist.
echo pod > $T/d/podium.conf; echo ca > $T/d/ca-certificates.crt
printf '%s\n' 'yaffs2 /etc/podium/podium.conf\040(deleted) yaffs2 rw 0 0' 'yaffs2 /etc/ssl/certs/ca-certificates.crt yaffs2 rw 0 0' > $T/mounts
: > $T/calls; AFTERPARTY_MOUNTS=$T/mounts; MOUNTS=$T/mounts
podium_trim; ca_bundle
check "ersetzte Quelle: neu eingehängt, podium nicht neu gestartet" 'grep -qx "umount /etc/podium/podium.conf" $T/calls && grep -qx "mount --bind $T/d/podium.conf /etc/podium/podium.conf" $T/calls && ! grep -q "stop podium" $T/calls'
check "aktueller Mount bleibt" '! grep -q "ca-certificates" $T/calls'
rm -f $T/d/podium.conf $T/d/ca-certificates.crt

# Geräteschlüssel des Herstellers (startup.sh setzt ihn je Start auf 0644): eine 0600-Kopie aus /run darüber, der
# Flash bleibt unberührt
mkdir -p $T/factory; echo schluessel > $T/factory/lsc-device.key; chmod 644 $T/factory/lsc-device.key
DEVICE_KEY=$T/factory/lsc-device.key; : > $T/calls
device_key_private
check "Geräteschlüssel: 0600-Kopie darübergelegt, Original unverändert" 'grep -q "mount --bind $RL/device.key $T/factory/lsc-device.key" $T/calls && [ "$(stat -c %a $RL/device.key)" = 600 ] && cmp -s $RL/device.key $T/factory/lsc-device.key && [ "$(stat -c %a $T/factory/lsc-device.key)" = 644 ]'
check "boot.sh: Schutz vor allem anderen" 'awk "/protected_symlinks/{p=NR} /chmod 1777/{c=NR} /migrate.sh/{m=NR} END{exit !(p && c && p<m && c<m)}" "$ROOT/targets/invoke/boot.sh"'
# Nameserver-Quelle als Verweis auf ein Geheimnis: nicht kopieren
echo geheim > $T/d/esphome.key; echo 'DNSMASQ_USER="shell"' > $T/d/config
rm $T/vendor/dnsmasq-resolv.conf; ln -s $T/d/esphome.key $T/vendor/dnsmasq-resolv.conf
dns_user
check "Quelle ist ein Verweis: abgelehnt, gemeldet" '! grep -q geheim $T/data/afterparty-dns/dnsmasq-resolv.conf && grep -q "dnsmasq-resolv.conf refused" $T/d/hook.log'
rm $T/vendor/dnsmasq-resolv.conf; ln $T/d/esphome.key $T/vendor/dnsmasq-resolv.conf
dns_user
check "Quelle ist ein zweiter Name (Hardlink) eines Geheimnisses: abgelehnt" '! grep -q geheim $T/data/afterparty-dns/dnsmasq-resolv.conf'
rm $T/vendor/dnsmasq-resolv.conf; printf 'nameserver 192.168.1.3\n' > $T/vendor/dnsmasq-resolv.conf
# Kopien-Verzeichnis durch einen Verweis ersetzt: neu angelegt, nichts durch den Verweis geschrieben
rm -rf $T/data/afterparty-dns; ln -s $T/d $T/data/afterparty-dns
dns_user
check "Kopien-Verzeichnis als Verweis: neu angelegt" '[ -d $T/data/afterparty-dns ] && [ ! -L $T/data/afterparty-dns ] && [ ! -e $T/d/dnsmasq-resolv.conf ] && grep -q 192.168.1.3 $T/data/afterparty-dns/dnsmasq-resolv.conf'
# untergeschobene feste Zwischendatei neben dnsmasq.conf wird nicht beschrieben
echo opfer > $T/opfer; ln -s $T/opfer $T/dnsmasq.conf.new; echo 'DNSMASQ_USER="root"' > $T/d/config
dns_user
check "dnsmasq.conf ohne feste Zwischendatei daneben" '[ "$(cat $T/opfer)" = opfer ] && cmp -s $T/dnsmasq.conf $T/d/dnsmasq.conf.orig'
rm -f $T/dnsmasq.conf.new

# ---- kein Hersteller-sshd (dropbear 2016.72, -B: root ohne Passwort) ----
check "kein Rückfall auf den Hersteller-sshd" '! grep -q "start sshd" $T/d/target.sh'
check "boot.sh hält den Hersteller-sshd sofort an" 'grep -q "stop sshd" "$ROOT/targets/invoke/boot.sh"'
: > $T/calls; : > $T/usr/sbin/dropbearmulti; : > $T/usr/bin/dropbearmulti
vendor_sshd_off
check "Hersteller-dropbear durch Sperre ersetzt" 'grep -qx "mount --bind $T/r/afterparty/no-sshd $T/usr/sbin/dropbearmulti" $T/calls && grep -qx "mount --bind $T/r/afterparty/no-sshd $T/usr/bin/dropbearmulti" $T/calls'
check "Sperre startet nichts" '! sh $T/r/afterparty/no-sshd 2>/dev/null'

# ---- Harmans Zurücksetzen (löschte ganz /data samt Afterparty): gesperrt, ein kurzer Druck geht an afterpartyd ----
: > $T/calls; : > $T/mounts; mkdir -p $T/vreset $T/d/bin
printf '#!/bin/sh\nrm -rf /data/*\n' > $T/vreset/factory-reset
{ printf 'RIFF\000\000\000\000WAVEfmt \020\000\000\000\001\000\002\000\200\273\000\000\000\356\002\000\004\000\020\000data'; head -c 9000 /dev/urandom; } > $T/vreset/S_309.wav
printf '#!/bin/sh\necho "$*" > %s/vreset/args\n' "$T" > $T/d/bin/afterpartyd; chmod 755 $T/d/bin/afterpartyd
VENDOR_RESET=$T/vreset/factory-reset VENDOR_RESET_SOUND=$T/vreset/S_309.wav vendor_reset_off
check "Hersteller-Zurücksetzen durch Sperre ersetzt" 'grep -qx "mount --bind $T/r/afterparty/no-factory-reset $T/vreset/factory-reset" $T/calls'
check "Klang des Zurücksetzens still" 'grep -qx "mount --bind $T/r/afterparty/pinreset-quiet.wav $T/vreset/S_309.wav" $T/calls && [ "$(tail -c 4800 $T/r/afterparty/pinreset-quiet.wav | tr -d "\\000" | wc -c)" = 0 ]'
sh $T/r/afterparty/no-factory-reset now; sleep 1
check "init-Dienst factory_reset: nichts" '[ ! -e $T/vreset/args ]'
sh $T/r/afterparty/no-factory-reset; sleep 1
check "kurzer Druck: Taste reset an afterpartyd" '[ "$(cat $T/vreset/args)" = "-source-event button reset short" ]'
# fünfmal in 10 s: zurück zur vorigen Version, ohne afterpartyd und Hook; langsamer oder seltener nicht
RP=$ROOT/device/afterparty/bin/reset-press
press(){ for u in "$@"; do echo "$u.50 1.0" > $T/vreset/up; UPTIME_FILE=$T/vreset/up AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r sh $RP; done; }
: > $T/calls; press 100 101 102 103 114 118 122 126 130 134; check "vier schnelle oder langsame Drücke: kein Rückfall" '[ ! -s $T/calls ]'
press 200 202 204 206 208; check "fünf Drücke in 10 s: Rückfall auf die vorige Version" '[ "$(cat $T/calls)" = "setsid sh $T/d/apply-update.sh rollback reset button" ] && grep -q "pressed five times" $T/d/hook.log'
press 209; check "sechster Druck: kein zweiter Rückfall" '[ "$(wc -l < $T/calls)" = 1 ]'
check "Sperre ruft reset-press" 'grep -q "/bin/reset-press " $T/r/afterparty/no-factory-reset'
printf '#!/bin/sh\nold stub\n' > $T/r/afterparty/no-factory-reset
# so zeigt der Lautsprecher eine ersetzte Quelle: der Einhängepunkt trägt "\040(deleted)"
printf 'tmpfs %s\\040(deleted) tmpfs rw 0 0\n' $T/vreset/factory-reset > $T/mounts; : > $T/calls
VENDOR_RESET=$T/vreset/factory-reset VENDOR_RESET_SOUND=$T/vreset/S_309.wav vendor_reset_off
check "alte Sperre nach einem Update erneuert und neu eingehängt" '[ "$(grep -cF "040(deleted)" $T/mounts)" = 1 ] && grep -q "button reset short" $T/r/afterparty/no-factory-reset && [ "$(head -n 2 $T/calls)" = "$(printf "umount %s\nmount --bind %s %s" $T/vreset/factory-reset $T/r/afterparty/no-factory-reset $T/vreset/factory-reset)" ]'
: > $T/calls; VENDOR_RESET=$T/vreset/factory-reset VENDOR_RESET_SOUND=$T/vreset/S_309.wav vendor_reset_off
check "Sperre schon neu, aber noch die alte eingehängt (Update davor): neu eingehängt" 'grep -qx "umount $T/vreset/factory-reset" $T/calls'
: > $T/mounts
echo "x $T/vreset/factory-reset x" > $T/mounts; echo "x $T/vreset/S_309.wav x" >> $T/mounts; : > $T/calls
VENDOR_RESET=$T/vreset/factory-reset VENDOR_RESET_SOUND=$T/vreset/S_309.wav vendor_reset_off
check "schon eingehängt: nichts doppelt" '[ ! -s $T/calls ]'
check "in jedem Durchlauf und beim Start" 'sed -n "/^target_tick(){/,/^}/p;/^target_init(){/,/^}/p" $T/d/target.sh | grep -c vendor_reset_off | grep -qx 2'
rm -f $T/d/bin/afterpartyd

# ---- Weboberfläche nicht über den offenen Einrichtungs-Zugangspunkt (p2p0) ----
printf '#!/bin/sh\necho "iptables $*" >> "$CALLS"\n' > $T/bin/iptables
check "Weboberfläche nicht über den Einrichtungs-Zugangspunkt" 'target_fw_rules | grep -qx -- "-i p2p0 -p tcp --dport 80 -j DROP"'
check "Home Assistant (6053) ebenso" 'target_fw_rules | grep -qx -- "-i p2p0 -p tcp --dport 6053 -j DROP"'
printf 'WEB_TLS="on"\nWEB_TLS_PORT="8443"\n' > $T/d/config
check "HTTPS-Port ebenso" 'target_fw_rules | grep -qx -- "-i p2p0 -p tcp --dport 8443 -j DROP"'
printf 'WEB_TLS="acme"\n' > $T/d/config
check "HTTPS auf 443 (braucht der Hersteller): offen, afterpartyd weist ab" '! target_fw_rules | grep -q -- "--dport 443 -j DROP" && target_fw_rules | grep -qx -- "-i p2p0 -p tcp --dport 80 -j DROP"'
: > $T/d/config

# ---- Cast-Player ohne root (CAST_PLAYER_UID) ----
mkdir -p $T/d/bin; cp "$ROOT/device/afterparty/bin/player-user" "$ROOT/device/afterparty/bin/chain-copy" $T/d/bin/
mkdir -p $T/d/bin $T/d/lib/ladspa $T/d/bluez/lib
printf '#!/bin/sh\necho "$@" > %s/cast.args\necho "$ALSA_CONFIG" >> %s/cast.args\n' "$T" "$T" > $T/d/bin/castrecv
chmod 755 $T/d/bin/castrecv; : > $T/d/lib/ladspa/afterparty-eq.so
printf 'path "%s/lib/ladspa"\n<%s/output.conf>\n' "$T/d" "$T/d" > $T/d/asound-music.conf; : > $T/d/output.conf
: > $T/d/config
AFTERPARTY_CAST_PLAYER_UID=10954 sh "$ROOT/device/afterparty/services/castrecv.sh" 2>/dev/null
check "empty setting: Cast player as the target's own user" 'grep -q -- "-player-uid 10954 " $T/cast.args'
echo 'CAST_PLAYER_UID="root"' > $T/d/config
sh "$ROOT/device/afterparty/services/castrecv.sh" 2>/dev/null
check "CAST_PLAYER_UID=root: Cast-Player als root" '! grep -q -- -player-uid $T/cast.args && grep -qx "$T/d/asound-music.conf" $T/cast.args'
echo 'CAST_PLAYER_UID="23456"' > $T/d/config
sh "$ROOT/device/afterparty/services/castrecv.sh" 2>/dev/null
check "CAST_PLAYER_UID: Player-Benutzer und eigenes HOME" 'grep -q -- "-player-uid 23456 -player-home $T/r/afterparty-players/cast-home" $T/cast.args'
check "lesbare Kopie der Tonkette ohne Pfade in \$D" 'grep -qx "$T/r/afterparty-players/cast/asound-music.conf" $T/cast.args && ! grep -q "$T/d/" $T/r/afterparty-players/cast/asound-music.conf && [ -f $T/r/afterparty-players/cast/lib/ladspa/afterparty-eq.so ]'
echo 'CAST_PLAYER_UID="0; rm -rf /"' > $T/d/config
sh "$ROOT/device/afterparty/services/castrecv.sh" 2>/dev/null
check "ungültige Nummer: wie bisher" '! grep -q -- -player-uid $T/cast.args'

# ---- Defaults of the target (bin/player-user), the working folder (bin/chain-copy), UPnP ----
check "Invoke: seven different users" 'env -u AFTERPARTY_CAST_PLAYER_UID -u AFTERPARTY_MEDIA_UID -u AFTERPARTY_SENDSPIN_UID -u AFTERPARTY_UPNP_UID -u AFTERPARTY_SPOTIFY_UID -u AFTERPARTY_AIRPLAY_UID -u AFTERPARTY_SNAPCAST_UID sh -c ". $ROOT/targets/invoke/target.sh >/dev/null 2>&1; env" | sed -n "s/^AFTERPARTY_[A-Z_]*_UID=\([1-9][0-9]*\)$/\1/p" | sort -u | grep -c . | grep -qx 7'
pu(){ AFTERPARTY_UPNP_UID=10953 sh "$ROOT/device/afterparty/bin/player-user" "$1" 2>/dev/null; }
for v in '=10953' '"10953"=10953' '"77"=77' '"root"=' '"0"=' '"1 2"='; do
  echo "UPNP_UID=${v%=*}" > $T/d/config
  check "player-user: UPNP_UID=${v%=*} -> ${v##*=}" '[ "$(pu UPNP_UID)" = "${v##*=}" ]'
done
: > $T/d/config; echo '  type bluealsa' > $T/d/output.conf
check "player-user: sound to a Bluetooth speaker: root" '[ -z "$(pu UPNP_UID)" ]'
: > $T/d/output.conf
check "player-user: other names refused" '! pu PATH'
printf '#!/bin/sh\necho "$1 $2 $3" > %s/upnp.args\necho "$ALSA_CONFIG|$HOME|$GST_REGISTRY" >> %s/upnp.args\n' "$T" "$T" > $T/d/bin/afterpartyd
printf '#!/bin/sh\necho "$ALSA_CONFIG|$GST_REGISTRY" > %s/upnp.root\n' "$T" > $T/d/bin/gmediarender
printf '#!/bin/sh\nexec "$@"\n' > $T/d/bin/alsa-quiet; chmod 755 $T/d/bin/*
AFTERPARTY_UPNP_UID=10953 WIFI_IFACE=lo sh "$ROOT/device/afterparty/services/gmrender.sh"
check "UPnP: without root, readable copies, own folder" 'grep -qx -- "-run-as 10953 $T/r/afterparty-players/upnp/bin/gmediarender" $T/upnp.args && grep -qx "$T/r/afterparty-players/upnp/asound-music.conf|$T/r/afterparty-players/upnp-home|$T/r/afterparty-players/upnp-home/gst-registry.bin" $T/upnp.args'
echo 'UPNP_UID="root"' > $T/d/config; AFTERPARTY_UPNP_UID=10953 WIFI_IFACE=lo sh "$ROOT/device/afterparty/services/gmrender.sh"
check "UPNP_UID=root: as root, its registry where only root gets in" 'grep -qx "$T/d/asound-music.conf|$T/r/afterparty/upnp/gst-registry.bin" $T/upnp.root && [ "$(stat -c %a $T/r/afterparty/upnp)" = 700 ]'
: > $T/r/afterparty-players/upnp-home/kept
sh "$ROOT/device/afterparty/bin/chain-copy" $T/r/afterparty-players/upnp 10953
check "chain-copy: the user's folder stays between starts" '[ -f $T/r/afterparty-players/upnp/asound-music.conf ] && [ -e $T/r/afterparty-players/upnp-home/kept ] && [ "$(stat -c %a $T/r/afterparty-players)" = 711 ]'
mkdir -p $T/else; ln -s $T/else $T/r/planted
check "chain-copy: a link instead of the common folder is refused" '! sh "$ROOT/device/afterparty/bin/chain-copy" $T/r/planted/upnp 10953 2>/dev/null && [ -z "$(ls $T/else)" ]'

# the shared program: one copy, nothing half done left when there is no room, and starts at the same time do not collide
rm -rf $T/r/ev; printf 'prog' > $T/d/bin/afterpartyd
cc(){ PATH=$T/fb:$PATH sh "$ROOT/device/afterparty/bin/chain-copy" $T/r/ev/$1 10955 event 2>/dev/null; }
mkdir -p $T/fb; printf '#!/bin/sh\nfor a; do l=$a; done\ncase $l in *afterpartyd.new) echo half > "$l"; exit 1 ;; esac\nexec /bin/cp "$@"\n' > $T/fb/cp; chmod 755 $T/fb/cp
check "shared program: no room, refused and nothing left" '! cc a && [ -z "$(ls -A $T/r/ev/bin)" ]'
rm $T/fb/cp; for n in a b c; do cc $n & done; wait
check "shared program: three starts at once, one whole copy" '[ "$(ls -A $T/r/ev/bin)" = afterpartyd ] && [ "$(cat $T/r/ev/bin/afterpartyd)" = prog ]'

exit $fail
