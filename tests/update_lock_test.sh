#!/bin/sh
# Ein Update oder Rückfall zur Zeit (Weboberfläche, -update-file, install.sh, Beobachtung im Hook), und ein durch
# Stromausfall unterbrochenes Ersetzen wird beim nächsten Start zurückgenommen statt als Mischstand zu bleiben.
#   sh tests/update_lock_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'kill $hold 2>/dev/null; rm -rf "$T"' EXIT
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
AU="$ROOT/device/afterparty/apply-update.sh"
L=$T/r/afterparty-update.lock
fresh(){
  rm -rf $T/d $T/s $T/r; mkdir -p $T/d/bin $T/s/bin $T/r
  echo alt > $T/d/bin/a; echo alt > $T/d/bin/b; echo v1 > $T/d/VERSION; : > $T/d/hook.log
  echo neu > $T/s/bin/a; echo neu > $T/s/bin/b; echo v2 > $T/s/VERSION
}

# Sperre eines laufenden Prozesses: nichts angefasst
fresh; sleep 60 & hold=$!
mkdir $L; echo $hold > $L/pid
sh "$AU" apply $T/s norestart nowatch >/dev/null 2>&1; rc=$?
check "laufendes Update: zweites abgelehnt, nichts geändert" '[ $rc = 3 ] && [ "$(cat $T/d/VERSION)" = v1 ] && [ -d $T/s ] && [ "$(cat $L/pid)" = $hold ]'
sh "$AU" rollback Test >/dev/null 2>&1; rc=$?
check "laufendes Update: Rückfall abgelehnt" '[ $rc = 3 ] && [ "$(cat $T/d/VERSION)" = v1 ]'
kill $hold; wait $hold 2>/dev/null

# verwaiste Sperre (Prozess tot): übernommen, danach frei
sh "$AU" apply $T/s norestart nowatch >/dev/null 2>&1
check "verwaiste Sperre übernommen, Update in Kraft, Sperre frei" '[ "$(cat $T/d/VERSION)" = v2 ] && [ ! -e $L ]'

# Something else in the lock's place (any program may write to /run): moved aside, never followed. Another user's folder
# cannot be made here; a link stands for it, the same check refuses both.
fresh; mkdir $T/elsewhere; sleep 60 & hold=$!; echo $hold > $T/elsewhere/pid; ln -s $T/elsewhere $L
sh "$AU" apply $T/s norestart nowatch >/dev/null 2>&1
check "foreign lock: update goes on, lock aside, nothing followed" '[ "$(cat $T/d/VERSION)" = v2 ] && [ ! -L $L ] && [ "$(cat $T/elsewhere/pid)" = $hold ] && grep -q "was not ours" $T/d/hook.log'
ln -s $T/elsewhere $L
check "foreign lock: the hook does not take it for an update" '! ( export HOOK_LIB=1; . "$ROOT/device/afterparty/hook.sh"; update_busy )'
kill $hold; wait $hold 2>/dev/null; rm -rf $T/elsewhere

# afterpartyd hält die Sperre schon und übergibt sie
fresh; mkdir $L; echo $$ > $L/pid
AFTERPARTY_UPDATE_LOCK=held sh "$AU" apply $T/s norestart nowatch >/dev/null 2>&1
check "übergebene Sperre: Update in Kraft, Sperre danach frei" '[ "$(cat $T/d/VERSION)" = v2 ] && [ ! -e $L ]'

# Stromausfall beim Ersetzen: mv beendet das Skript (eigene Prozessgruppe) hart nach der ersten Datei
fresh; mkdir -p $T/bin
printf '#!/bin/sh\nif [ -e %s/once ]; then kill -9 0; sleep 5; fi\n: > %s/once\nexec %s "$@"\n' $T $T "$(command -v mv)" > $T/bin/mv
chmod 755 $T/bin/mv
PATH=$T/bin:$PATH setsid -w sh "$AU" apply $T/s norestart nowatch >/dev/null 2>&1
check "unterbrochen: Mischstand und Vermerk update-applying" '[ -e $T/d/update-applying ] && [ "$(cat $T/d/VERSION $T/d/bin/a $T/d/bin/b | grep -c "neu\|v2")" = 1 ]'
# Hook beim nächsten Start: Rückfall (restart_all ausgelassen)
sed 's/rollback "${2:-}"; restart_all/rollback "${2:-}"/' "$AU" > $T/d/apply-update.sh
export HOOK_LIB=1 PATH="$PATH"
echo 999999999 > "$AFTERPARTY_RUN/afterparty-hook.alive"   # the rollback in the background then ends at once
( . "$ROOT/device/afterparty/hook.sh"; update_interrupted ) >/dev/null 2>&1
i=0; while [ $i -lt 50 ] && [ -e $T/d/update-applying ]; do sleep 0.1; i=$((i + 1)); done
check "nächster Start: vorheriger Stand zurück, Vermerk weg" '[ "$(cat $T/d/bin/a)" = alt ] && [ "$(cat $T/d/bin/b)" = alt ] && [ "$(cat $T/d/VERSION)" = v1 ] && [ ! -e $T/d/update-applying ] && grep -q interrupted $T/d/update-rolledback'

# Beobachtung im Hook: während einer Sperre kein Rückfall
fresh; date +%s > $T/d/update-pending; echo "5 0 0 0" > $T/r/afterparty-svc-x.state
sleep 60 & hold=$!; mkdir $L; echo $hold > $L/pid
( . "$ROOT/device/afterparty/hook.sh"; update_watch ) >/dev/null 2>&1
sleep 0.5
check "Beobachtung: kein Rückfall während eines Updates" '! grep -q "restoring the previous version" $T/d/hook.log && [ ! -e $T/d/update-rolledback ]'
exit $fail
