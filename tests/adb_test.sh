#!/bin/sh
# Invoke (targets/invoke/target.sh): Die offene adb-Root-Shell (Port 5555) geht nach der Installation sofort beim Start
# aus, vor allem anderen, und bleibt aus, auch wenn das eigene dropbear nicht startet. init-Befehle sind nachgebildet.
#   sh tests/adb_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
D=$T/d R=$T/r AFTERPARTY_DNSMASQ=$T/dnsmasq.conf
mkdir -p "$D" "$R"
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
log(){ :; }
cfg(){ :; }
RL=$R/afterparty; own_dir(){ mkdir -p "$1"; }   # aus hook.sh
start(){ echo "start $*" >> "$T/calls"; }
stop(){ echo "stop $*" >> "$T/calls"; }
pidof(){ return 0; }
sleep(){ :; }
. "$ROOT/targets/invoke/target.sh"
setup_home(){ :; }   # schreibt /home/root
ipv6_off(){ :; }     # schreibt /proc/sys

touch "$D/disable-adb" "$D/podium.conf"
mount(){ echo "mount $*" >> "$T/calls"; }
target_init
check "adbd zuerst aus, vor den Herstellerdiensten" '[ "$(head -n 1 "$T/calls")" = "stop adbd" ]'

: > "$T/calls"
ssh_up
check "dropbear startet nicht: adbd bleibt aus" '! grep -q "start adbd" "$T/calls"'
target_tick
check "adbd auch ohne dropbear aus" 'grep -q "stop adbd" "$T/calls"'

touch "$D/disable-adb"; : > "$T/calls"; target_init
check "Werks-Schleife serviceport aus" 'grep -qx "stop serviceport" "$T/calls"'
: > "$T/calls"; cfg(){ [ "$1" = SERVICEPORT ] && echo on; }
target_init
check "SERVICEPORT=on: serviceport bleibt" '! grep -q serviceport "$T/calls"'
cfg(){ :; }

rm "$D/disable-adb"; : > "$T/calls"
target_init
check "vor der Installation (ohne disable-adb) bleibt adbd an" '! grep -q adbd "$T/calls"'
exit $fail
