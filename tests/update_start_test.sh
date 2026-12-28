#!/bin/sh
# Update, dessen neuer Hook seine Schleife nie erreicht: apply-update.sh wartet nach dem Neustart auf ein frisches
# Lebenszeichen und ein laufendes afterpartyd und nimmt das Update sonst zurück. Startet das Gerät vorher neu, zählt
# boot.sh die Starts ohne Lebenszeichen und nimmt es beim dritten zurück.
#   sh tests/update_start_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r CALLS=$T/calls
mkdir -p $T/bin
printf '#!/bin/sh\n:\n' > $T/bin/sleep; chmod 755 $T/bin/sleep   # Warten ohne Zeit
AU="$ROOT/device/afterparty/apply-update.sh"

# Lautsprecher mit v1; Paket v2, dessen boot.sh <Befehle> ausführt (statt des Hooks)
setup(){
  rm -rf $T/d $T/s $T/r; mkdir -p $T/d/services $T/s $T/r; : > $CALLS; : > $T/d/hook.log
  echo v1 > $T/d/VERSION; echo v2 > $T/s/VERSION
  printf '#!/bin/sh\n:\n' > $T/d/services/afterpartyd.sh; chmod 755 $T/d/services/afterpartyd.sh
  printf 'echo boot-v1 >> "$CALLS"\n' > $T/d/boot.sh
  printf 'echo boot-v2 >> "$CALLS"\n%s\n' "$1" > $T/s/boot.sh
}
alive='echo 999999999 > "$AFTERPARTY_RUN/afterparty-hook.alive"'
daemon="echo $$ > \"\$AFTERPARTY_RUN/afterparty-svc-afterpartyd.pid\""
run(){ PATH=$T/bin:$PATH sh "$AU" "$@" >/dev/null 2>&1; }
version(){ cat $T/d/VERSION; }

setup "$alive; $daemon"; run apply $T/s
check "Hook und afterpartyd laufen: Update bleibt, wird beobachtet" '[ "$(version)" = v2 ] && [ -e $T/d/update-pending ] && [ "$(cat $CALLS)" = boot-v2 ]'
check "Sperre danach frei" '[ ! -e $T/r/afterparty-update.lock ]'

setup ":"; run apply $T/s
check "kein Lebenszeichen: zurück, alter Hook gestartet" '[ "$(version)" = v1 ] && [ "$(tail -n 1 $CALLS)" = boot-v1 ]'
check "kein Lebenszeichen: vermerkt, nachts nicht noch einmal" 'grep -q "hook did not start" $T/d/update-rolledback && [ "$(cat $T/d/update-heldback)" = v2 ] && [ ! -e $T/d/update-pending ] && [ ! -e $T/r/afterparty-update.lock ]'

check "no sign of life after going back either: started once more, not more often" '[ "$(grep -c boot-v1 $CALLS)" = 2 ] && grep -q "once more" $T/d/hook.log'

setup ":"; echo 1 > $T/r/afterparty-hook.alive; run apply $T/s
check "nur das alte Lebenszeichen: zurück" '[ "$(version)" = v1 ]'

setup "$alive"; run apply $T/s
check "Lebenszeichen, aber kein afterpartyd: zurück" '[ "$(version)" = v1 ]'

setup ":"; touch $T/d/disable-hook; run apply $T/s
check "disable-hook: der Hook läuft absichtlich nicht, kein Rückfall" '[ "$(version)" = v2 ]'

setup ":"; run apply $T/s nowatch
check "nowatch: kein Warten, kein Rückfall" '[ "$(version)" = v2 ]'

setup ":"
PATH=$T/bin:$PATH AFTERPARTY_NO_PREV=1 sh "$AU" apply $T/s >/dev/null 2>&1
check "ohne Rücknahme-Kopie: Update bleibt, ein zweiter Start" '[ "$(version)" = v2 ] && [ "$(grep -c boot-v2 $CALLS)" = 2 ]'

# ---- boot.sh: Starts ohne Lebenszeichen (von dnsmasq gerufen) ----
B=$T/b; mkdir -p $T/proc/$$
echo dnsmasq > $T/proc/$$/comm
printf '#!/bin/sh\necho "setsid $*" >> "$CALLS"\n' > $T/bin/setsid; chmod 755 $T/bin/setsid
boot_setup(){
  rm -rf $B $T/r; mkdir -p $B/.prev $T/r $T/sys/fs $T/data; : > $CALLS
  cp "$ROOT/targets/invoke/boot.sh" $B/; : > $B/hook.sh; : > $B/migrate.sh; : > $B/apply-update.sh
}
boot(){ : > $CALLS; AFTERPARTY_PROC=$T/proc AFTERPARTY_SYSCTL=$T/sys AFTERPARTY_DATA_ROOT=$T/data PATH=$T/bin:$PATH sh $B/boot.sh init "$@"
  i=0; while [ $i -lt 50 ] && [ ! -s $CALLS ]; do /bin/sleep 0.1; i=$((i + 1)); done; }
hook(){ grep -q "hook.sh" $CALLS && ! grep -q rollback $CALLS; }
back(){ grep -q "apply-update.sh rollback" $CALLS && ! grep -q "hook.sh" $CALLS; }

boot_setup; boot; boot; boot
check "boot.sh ohne Update: nie gezählt" 'hook && [ ! -e $B/update-starts ]'
boot_setup; echo 1 > $B/update-pending
boot; check "boot.sh: erster Start nach dem Update: Hook" 'hook'
boot; check "boot.sh: zweiter Start: Hook" 'hook'
boot; check "boot.sh: dritter Start ohne Lebenszeichen: zurück" 'back'
boot_setup; echo 1 > $B/update-applying; boot; boot; boot
check "boot.sh: unterbrochenes Ersetzen zählt auch" 'back'
boot_setup; echo 1 > $B/update-pending; echo "files 1" > $B/erase-pending; boot; boot; boot
check "boot.sh: Neustarts beim Löschen aller Einstellungen zählen nicht" 'hook'
boot_setup; echo 1 > $B/update-pending; rm -rf $B/.prev; boot; boot; boot
check "boot.sh: ohne Rücknahme-Kopie startet immer der Hook" 'hook'
boot_setup; echo 1 > $B/update-pending; echo sh > $T/proc/$$/comm; boot; boot; boot
check "boot.sh: von Hand oder vom Update gerufen zählt nicht" 'hook'
boot_setup; echo 1 > $B/update-pending; boot early; boot early; boot early
check "boot.sh: früher Start (eigenes Systemabbild) zählt wie der von dnsmasq" 'back'
exit $fail
