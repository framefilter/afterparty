#!/bin/sh
# Update with a step that hangs once hook and services are stopped (device/afterparty/apply-update.sh, guard): the guard
# stops the step, the script carries on and starts the services. And: the first update to a version with the watchdog
# on by default switches it on once; later "off" is the owner's choice.
#   sh tests/update_guard_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r CALLS=$T/calls
AU="$ROOT/device/afterparty/apply-update.sh"
mkdir -p $T/bin
# stand-in for "afterpartyd -update-guard <pid>": stops the test's hanging step (the real one: update_guard_test.go)
guard_fake(){ printf '#!/bin/sh\necho "guard $*" >> "$CALLS"\ni=0; while [ $i -lt 50 ]; do\n  [ -s "%s/hung" ] && { kill -9 "$(cat "%s/hung")"; exit 0; }\n  /bin/sleep 0.1; i=$((i + 1))\ndone\n' "$T" "$T" > "$1"; chmod 755 "$1"; }
hang(){ printf '#!/bin/sh\n[ "$1" = 1 ] && [ ! -e "%s/hung" ] || exit 0\necho $$ > "%s/hung"\nexec /bin/sleep 20\n' "$T" "$T"; }   # only the first "sleep 1" (stop_all)
setup(){
  rm -rf $T/d $T/s $T/r $T/hung $T/bin/*; mkdir -p $T/d/bin $T/s $T/r; : > $CALLS; : > $T/d/hook.log
  echo v1 > $T/d/VERSION; echo v2 > $T/s/VERSION; echo 'echo "boot $*" >> "$CALLS"' > $T/d/boot.sh
  printf 'NAME="x"\nWATCHDOG="off"\nSSH="off"\n' > $T/d/config; chmod 600 $T/d/config
  guard_fake $T/d/bin/afterpartyd
}
run(){ t0=$(date +%s); PATH=$T/bin:$PATH sh "$AU" "$@" >/dev/null 2>&1; took=$(( $(date +%s) - t0 )); }

setup; hang > $T/bin/sleep; chmod 755 $T/bin/sleep; run apply $T/s nowatch
check "a step hangs while the services stop: stopped, services started" '[ $took -lt 15 ] && [ -s $T/hung ] && grep -q "^guard -update-guard [0-9]" $CALLS && [ "$(grep -c "^boot init" $CALLS)" = 1 ]'

setup; { echo 'if [ ! -e "'$T'/hung" ]; then echo $$ > "'$T'/hung"; exec /bin/sleep 20; fi'; echo 'echo "boot $*" >> "$CALLS"'; } > $T/d/boot.sh; run apply $T/s nowatch
check "the start itself hangs: stopped and started again" '[ $took -lt 15 ] && [ "$(grep -c "^boot init" $CALLS)" = 1 ] && grep -q "trying again" $T/d/hook.log'

# Its own run folder: notes of the updates above may still be running and would keep this one alive
export AFTERPARTY_RUN=$T/r2; mkdir -p $T/r2
# a hanging pause of the note to the watchdog (busy_keep, "sleep 5") must not end the note
setup; hang | sed 's/= 1 \]/= 5 ]/' > $T/bin/sleep; chmod 755 $T/bin/sleep; echo 'i=0; while [ ! -e "'$T'/hung" ] && [ $i -lt 30 ]; do /bin/sleep 0.1; i=$((i+1)); done; /bin/sleep 1; rm -f "$AFTERPARTY_RUN/afterparty-busy"; /bin/sleep 1; [ -e "$AFTERPARTY_RUN/afterparty-busy" ] && echo "note kept" >> "$CALLS"' > $T/d/boot.sh; run apply $T/s nowatch
echo 999999999 > $T/r2/afterparty-hook.alive   # ends the note
check "a stopped pause does not end the note to the watchdog" 'grep -q "^note kept" $CALLS'

export AFTERPARTY_RUN=$T/r
setup; echo ':' > $T/d/boot.sh; printf '#!/bin/sh\nexit 0\n' > $T/bin/sleep; chmod 755 $T/bin/sleep; run apply $T/s
check "going back after a failed start: one guard, not two" '[ "$(grep -c "^guard" $CALLS)" = 1 ] && [ "$(cat $T/d/VERSION)" = v1 ]'

setup; rm -f $T/d/bin/afterpartyd; run apply $T/s nowatch
check "no guard program: the update runs as before" '[ "$(cat $T/d/VERSION)" = v2 ] && [ "$(grep -c "^boot init" $CALLS)" = 1 ]'

setup; echo old > $T/d/apply-update.sh; cp "$AU" $T/s/; run apply $T/s nowatch
check "update from a version before: watchdog on, rest and mode kept" '[ "$(cat $T/d/config)" = "$(printf "NAME=\"x\"\nWATCHDOG=\"on\"\nSSH=\"off\"")" ] && [ "$(stat -c %a $T/d/config)" = 600 ] && [ "$(ls $T/d | grep -c "^config")" = 1 ]'
setup; cp "$AU" $T/d/; cp "$AU" $T/s/; run apply $T/s nowatch
check "update from a version with the new default: off stays off" 'grep -q "^WATCHDOG=\"off\"" $T/d/config'
setup; cp "$AU" $T/s/; run apply $T/s nowatch
check "first install: the chosen settings stay" 'grep -q "^WATCHDOG=\"off\"" $T/d/config'
exit $fail
