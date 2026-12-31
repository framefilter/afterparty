#!/bin/sh
# keeper together with the hook: it ends with the hook, also when that is killed hard, and leaves the services running
# (every updater, also an older one, stops the hook first and then the services); the next one takes them over.
#   sh tests/keeper_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'kill $(cat $T/r/*.pid 2>/dev/null) 2>/dev/null; rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p $T/d/services $T/d/bin $T/r
(cd "$ROOT/src/keeper" && CGO_ENABLED=0 go build -o $T/keeper .) || { echo "FEHLER build"; exit 1; }
cp $T/keeper $T/d/bin/
printf '#!/bin/sh\nexec sleep 300\n' > $T/d/services/a.sh; chmod 755 $T/d/services/a.sh
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r
cp "$ROOT/device/afterparty/hook.sh" $T/d/
printf 'target_tick(){ echo x >> %s/ticks; [ ! -e %s/slow ] || { echo x >> %s/began; sleep 2; echo x >> %s/late; }; }\n' $T $T $T $T > $T/d/target.sh
ticks(){ wc -l < $T/ticks; }
up(){ i=0; while [ $i -lt 50 ]; do [ -s $T/r/afterparty-svc-a.pid ] && kill -0 "$(cat $T/r/afterparty-svc-a.pid)" 2>/dev/null && return 0; sleep 0.1; i=$((i + 1)); done; return 1; }
gone(){ i=0; while [ $i -lt 30 ]; do kill -0 "$1" 2>/dev/null || return 0; sleep 0.1; i=$((i + 1)); done; return 1; }
changed(){ i=0; while [ $i -lt 60 ] && [ "$(cat $T/r/$1 2>/dev/null)" = "$2" ]; do sleep 0.1; i=$((i + 1)); done; }
start(){ o1=$(cat $T/r/afterparty-hook.pid 2>/dev/null); o2=$(cat $T/r/afterparty-keeper.pid 2>/dev/null)
  setsid sh $T/d/hook.sh >/dev/null 2>&1 & changed afterparty-hook.pid "$o1"; changed afterparty-keeper.pid "$o2"; sleep 0.7; up; hp=$(cat $T/r/afterparty-hook.pid); kp=$(cat $T/r/afterparty-keeper.pid); a=$(cat $T/r/afterparty-svc-a.pid); }

start; a1=$a
check "hook starts keeper, keeper the service" 'kill -0 $kp && kill -0 $a1'
sleep 1; n=$(ticks); kill -USR1 $kp; sleep 1
check "the other steps ran at the start, and not again without a change" '[ $n -ge 1 ] && [ "$(ticks)" = $n ]'
echo 'SSH="off"' > $T/d/config; kill -USR1 $kp; sleep 1.5
check "settings changed: they run at once" '[ "$(ticks)" -gt $n ]'
# going back to an older version: its hook.sh is in place while keeper still runs, and does not know --mend
mv $T/d/hook.sh $T/new; echo "echo x >> $T/second" > $T/d/hook.sh; kill -USR1 $kp; sleep 1
check "an older hook.sh is not started as a second hook" '[ ! -e $T/second ]'
mv $T/new $T/d/hook.sh
kill -9 $a1; sleep 0.5
check "ended service is noticed at once" 'grep -q "Service a keeps dying (1 x)" $T/d/hook.log'
printf '0 0 0 0\n' > $T/r/afterparty-svc-a.state; kill -USR1 $kp; sleep 0.3; up; a2=$(cat $T/r/afterparty-svc-a.pid)
check "SIGUSR1: a round at once" '[ "$a2" != "$a1" ] && kill -0 $a2'
touch $T/slow; echo 'SSH="on"' > $T/d/config; kill -USR1 $kp; sleep 1
kill -9 $hp
check "hook killed: keeper ends, the service plays on" 'gone $kp && kill -0 $a2'
sleep 2.5
check "and a step in progress does not go on" '[ -e $T/began ] && [ ! -e $T/late ]'
rm $T/slow; start
check "next hook: a new keeper takes the service over" '[ "$a" = "$a2" ] && [ "$(grep -c "Service a started" $T/d/hook.log)" = 2 ]'
kill -9 $kp; changed afterparty-keeper.pid $kp; sleep 0.5; k2=$(cat $T/r/afterparty-keeper.pid)
check "keeper killed: the hook starts another, the service plays on" '[ $k2 != $kp ] && kill -0 $k2 && kill -0 $a2'

# the script sleeps while keeper runs; what keeper does not live to see, it does itself
check "no children but keeper" '[ "$(ps -o pid= --ppid $hp | wc -l)" = 1 ]'
rm $T/r/afterparty-hook.alive; kill -USR1 $k2; sleep 0.5; check "keeper gives the sign of life" '[ -s $T/r/afterparty-hook.alive ]'
again(){ kill $hp; gone $hp; start; }   # a second crash within 5 minutes would wait 30 s
again; echo 5 > $T/d/update-pending; echo "8 0 0 0" > $T/r/afterparty-svc-x.state
printf '#!/bin/sh\necho "$*" >> %s/rolled\n' $T > $T/d/apply-update.sh; chmod 755 $T/d/apply-update.sh
kill -9 $kp; changed afterparty-keeper.pid $kp; sleep 0.5
check "a service keeps failing after an update: taken back" 'grep -q "rollback x" $T/rolled'
rm -f $T/d/update-pending $T/r/afterparty-svc-x.state $T/d/apply-update.sh
again; touch $T/d/disable-hook; check "emergency brake: script and keeper end, the service plays on" 'gone $hp && ! kill -0 $(cat $T/r/afterparty-keeper.pid) 2>/dev/null && kill -0 $a2'
sleep 300 & wd=$!; echo $wd > $T/r/afterparty-watchdog.pid; sh "$ROOT/device/afterparty/hook.sh" >/dev/null 2>&1
check "emergency brake set, the script starts: closes the watchdog, or the speaker would restart" '! kill -0 $wd 2>/dev/null || gone $wd'
sleep 300 & wd=$!; echo $wd > $T/planted; ln -s $T/planted $T/r/afterparty-watchdog.pid; sh "$ROOT/device/afterparty/hook.sh" >/dev/null 2>&1; sleep 0.3
check "a process somebody else names there stays alive" 'kill -0 $wd'; kill $wd
rm $T/d/disable-hook; start

# stop_all of the updater: this version's, and one that does not know keeper
kill $hp; gone $hp
for v in this older; do
  start 2>/dev/null; a=$(cat $T/r/afterparty-svc-a.pid)
  { echo "R=$T/r"; sed -n '/^ours(){/p; /^stop_all(){/,/^}/p' "$ROOT/device/afterparty/apply-update.sh"; echo stop_all; } > $T/stop.sh
  [ $v = this ] || sed -i '/keeper/d; /because it must not start/d; /\[ -n "\$p" \] && kill "\$p" 2>\/dev\/null || true/d' $T/stop.sh
  sh $T/stop.sh; sleep 1.5
  check "updater ($v version) stops everything, nothing comes back" 'gone $a && ! kill -0 "$(cat $T/r/afterparty-svc-a.pid)" 2>/dev/null && ! kill -0 "$(cat $T/r/afterparty-keeper.pid)" 2>/dev/null'
  rm -f $T/r/*.state
done

# an update arrives while keeper waits for a hung afterpartyd that ignores the stop signal: it ends at once, starts nothing
mkdir -p $T/r/afterparty; echo t1 > $T/r/afterparty/alarm.tick; echo "1000.00 1" > $T/up; export UPTIME_FILE=$T/up
printf '#!/bin/sh\ntrap "" TERM\nwhile :; do sleep 0.1; done\n' > $T/d/services/afterpartyd.sh; chmod 755 $T/d/services/afterpartyd.sh
start 2>/dev/null; kill -USR1 $kp; sleep 0.3; echo "1070.00 1" > $T/up; kill -USR1 $kp; sleep 0.5
check "keeper is busy with the hung one" 'grep -q "no scheduler tick" $T/d/hook.log && kill -0 $kp'
kill $hp; sleep 0.5
check "stopped in the middle of a round: gone at once" '! kill -0 $kp 2>/dev/null'
n=$(grep -c " started (pid" $T/d/hook.log); sleep 6
check "and nothing starts afterwards" '[ "$(grep -c " started (pid" $T/d/hook.log)" = $n ]'
kill -9 "$(cat $T/r/afterparty-svc-afterpartyd.pid)" 2>/dev/null
exit $fail
