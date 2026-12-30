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
eval "$(sed -n "/^rdv()/p; /^ssh_on()/p" "$ROOT/device/afterparty/hook.sh")"   # der echte Schalter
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

# SSH="off": jedes eigene dropbear samt offenen Sitzungen endet, nichts startet neu; "on" startet es wieder.
# drop: ein Prozess, der wie auf dem Gerät als $D/dropbearmulti läuft
drop(){ bash -c 'exec -a "$0" sleep 60' "$D/dropbearmulti" & NEW=$!
  while ! grep -q "^$D/dropbearmulti" /proc/$NEW/cmdline 2>/dev/null; do command sleep 0.05; done; }
alive(){ kill -0 "$1" 2>/dev/null && ! grep -q '^State:.Z' /proc/$1/status; }
printf '#!/bin/sh\necho dropbear >> "$CALLS"\n' > "$D/dropbearmulti"; chmod 755 "$D/dropbearmulti"
export CALLS=$T/calls; : > "$T/calls"; cfg(){ [ "$1" != SSH ] || echo "$SSHSW"; }
command sleep 60 & OTHER=$!
drop; L=$NEW; drop; SESSION=$NEW   # eine Sitzung, die nicht (mehr) am laufenden dropbear hängt
echo $L > "$PIDF"; SSHSW=on; target_tick
check "SSH an: laufendes dropbear bleibt" 'alive $L && alive $SESSION && ! grep -q "^dropbear" "$T/calls"'
SSHSW=off; target_tick; command sleep 0.2
check "SSH aus: dropbear beendet, PID-Datei weg" '! alive $L && [ ! -e "$PIDF" ]'
check "SSH aus: auch die Sitzung eines früheren dropbear beendet" '! alive $SESSION'
check "SSH aus: das des Herstellers angehalten" 'grep -qx "stop sshd" "$T/calls"'
echo $OTHER > "$PIDF"; target_tick
check "SSH aus: alte PID-Datei trifft keinen fremden Prozess" 'alive $OTHER && [ ! -e "$PIDF" ]'
check "SSH aus: startet nicht neu, auch nicht das des Herstellers" '! grep -q "^dropbear\|start sshd" "$T/calls"'
SSHSW=on; target_tick
check "SSH wieder an: dropbear gestartet" 'grep -q "^dropbear" "$T/calls"'

# target_settled: only true when everything is really in place; otherwise keeper tries again in 30 s
touch "$T/vsshd" "$T/vreset"; VENDOR_SSHD=$T/vsshd; VENDOR_RESET=$T/vreset; MOUNTS=$T/mounts
printf 'x %s y\nx %s y\n' "$T/vsshd" "$T/vreset" > $MOUNTS; pidof(){ return 1; }; echo $OTHER > "$PIDF"
check "settled: everything in place" target_settled
pidof(){ return 0; }; check "adbd still runs: not settled" '! target_settled'; pidof(){ return 1; }
for b in vsshd vreset; do
  grep -v "/$b " $MOUNTS > $T/m2; check "$b not covered: not settled" '! MOUNTS=$T/m2 target_settled'
done
rm "$PIDF"; check "SSH on, server down: not settled" '! target_settled'
SSHSW=off; check "SSH off, nothing runs: settled" target_settled
drop; check "SSH off, one of ours still runs: not settled" '! target_settled'; kill $NEW
kill $OTHER 2>/dev/null

rm "$D/disable-adb"; : > "$T/calls"
target_init
check "vor der Installation (ohne disable-adb) bleibt adbd an" '! grep -q adbd "$T/calls"'
exit $fail
