#!/bin/sh
# Setzt ein Update in Kraft und kann es zurücknehmen (genutzt von install.sh, der Weboberfläche und vom Hook).
#
#   apply-update.sh apply <Stufe> [norestart] [nowatch]
#                                               Dateien aus <Stufe> (Verzeichnis, Pfade wie unter /data/afterparty) an
#                                               ihren Platz bringen. Vorher werden die ersetzten Dateien nach
#                                               /data/afterparty/.prev gesichert; <Stufe>/.remove listet Dateien, die
#                                               entfallen. Danach update-pending setzen: der Hook beobachtet die
#                                               Dienste 10 Minuten und nimmt das Update bei Ausfällen zurück
#                                               (nowatch: nicht, z. B. bei der Erstinstallation). Nach dem Neustart
#                                               wartet es, bis der neue Hook seine Schleife erreicht und afterpartyd
#                                               läuft; bleibt das aus, nimmt es das Update selbst zurück.
#   apply-update.sh rollback [Grund]            vorigen Stand aus .prev wiederherstellen, Dienste neu starten.
#
# podium.conf und ca-certificates.crt sind per Bind-Mount eingehängt: sie werden an Ort und Stelle überschrieben
# (gleiche Inode), sonst sähe der Mount die neue Datei nicht.
#
# Zielgerät (target.sh aus der Stufe, sonst $D/target.sh; optional, wie beim Hook) kann definieren:
#   target_update_note <apply|rollback>   merkt sich, ob die Hersteller-Software neu starten muss (im Verzeichnis
#                                         der Stufe bzw. von .prev, vor dem Ersetzen: was dort liegt, kommt gleich)
#   target_update_restart                 startet die Hersteller-Software neu, wenn nötig (nach dem Neustart der Dienste)
set -e
D=${AFTERPARTY_DIR:-/data/afterparty}
R=${AFTERPARTY_RUN:-/run}
# Ein Lautsprecher von vor der Umbenennung (Dezember 2026) hat noch das alte Verzeichnis: diese Version zieht nicht
# mehr um. Abbruch, bevor sich etwas ändert; erst die Version davor installieren, sie zieht um.
if [ "${D##*/}" = afterparty ] && [ ! -e "$D" ] && [ -d "${D%/*}/leuchtfeuer" ] && [ ! -L "${D%/*}/leuchtfeuer" ]; then
  echo "update refused: this speaker still has the layout from before the rename; install.sh moves it (the update does not)" >&2
  exit 4
fi
# Starter des Umzugs (migrate.sh der Version davor): nach dem Umzug unbenutzt, das Update entfernt ihn
M=${D%/*}/.afterparty-migrate
P=$D/.prev
# Protokoll: darf nie scheitern (volles /data), sonst bräche set -e das Update mitten im Neustart ab
log(){ { echo "$(date '+%Y-%m-%d %H:%M:%S') update: $*" >> $D/hook.log; } 2>/dev/null || true; echo "$*"; }

target_update_note(){ :; }
target_update_restart(){ :; }
# shellcheck disable=SC1091
[ -f $D/target.sh ] && . $D/target.sh

# Abbruch durch einen Fehler (set -e), je nach Abschnitt: beim Ersetzen den vorigen Stand zurücklegen und die Dienste
# starten; nach dem Beenden von Hook und Diensten diese wieder starten; beim Rückfall die Dienste trotzdem starten.
# Sonst bliebe der Lautsprecher ohne Dienste, bis der Watchdog ihn neu startet.
PHASE=
on_exit(){
  rc=$?; p=$PHASE; PHASE=
  [ $rc = 3 ] && [ -z "$p" ] && return 0   # nicht gestartet (Sperre): nichts zurückzunehmen, Sperre gehört anderen
  case $p in
    backup) log "update not applied (exit $rc), nothing changed" ;;
    replacing) set +e
               if [ ! -d "$P" ]; then   # by hand without a rollback copy: nothing to go back to; the services still run
                 rm -f $D/update-applying
                 log "applying failed (exit $rc) without a rollback copy: old and new files are mixed, install the update again"
                 unlock; return 0
               fi
               log "applying failed (exit $rc), restoring the previous version"
               rollback "apply failed"; [ "${RESTART:-1}" = 0 ] || restart_all ;;
    stopped) set +e; log "restart interrupted (exit $rc), starting the services"; sh $D/boot.sh init ;;
    rolling) set +e; log "rollback interrupted (exit $rc), starting the services"; restart_all ;;
  esac
  unlock
}
trap on_exit EXIT

# Sperre: nur ein Update oder Rückfall zur Zeit (Weboberfläche, afterpartyd -update-file, install.sh, Beobachtung im
# Hook). afterpartyd legt sie vor dem Auspacken an und übergibt sie (AFTERPARTY_UPDATE_LOCK=held). Eine Sperre, deren
# Prozess nicht mehr lebt, ist verwaist und wird übernommen; /run ist nach einem Neustart ohnehin leer.
L=$R/afterparty-update.lock
# Only a real folder of our own counts as a lock: in $R any program could make one and block every update and rollback.
lock_ours(){ [ -d $L ] && [ ! -L $L ] && [ -O $L ]; }
lock(){
  if { [ -e $L ] || [ -L $L ]; } && ! lock_ours; then
    q=$(mktemp -d $R/.afterparty-refused.XXXXXX) && mv $L "$q/" && log "ERROR: $L was not ours, moved to $q"
  fi
  if [ "${AFTERPARTY_UPDATE_LOCK:-}" = held ] && lock_ours; then echo $$ > $L/pid; return 0; fi
  if ! mkdir $L 2>/dev/null; then
    p=$(cat $L/pid 2>/dev/null) || p=""
    if [ -z "$p" ] || kill -0 "$p" 2>/dev/null; then log "another update or rollback is running (pid ${p:-?}), not started"; exit 3; fi
    rm -rf $L; mkdir $L 2>/dev/null || { log "update lock taken meanwhile, not started"; exit 3; }
  fi
  echo $$ > $L/pid
}
unlock(){ lock_ours && [ "$(cat $L/pid 2>/dev/null)" = $$ ] && rm -rf $L; return 0; }

inplace(){ case $1 in ./podium.conf|./ca-certificates.crt) return 0 ;; esac; return 1; }

# busy_keep: solange Hook und Dienste ruhen, alle 5 s "<Laufzeit> update" nach afterparty-busy - so füttert der
# Watchdog-Wächter weiter (wie bei einem klingelnden Wecker), statt das Gerät mitten im Update neu zu starten. Endet,
# sobald der neue Hook ein frisches Lebenszeichen schreibt (der alte ist dann seit Sekunden beendet), spätestens nach
# 300 s. Im Hintergrund: das Update wartet nicht darauf. Nur Shell-Bordmittel beim Lesen (read).
busy_keep(){
  (
    u0=; { read -r u0 _ < /proc/uptime; } 2>/dev/null || :; u0=${u0%%.*}
    [ -n "$u0" ] || exit 0
    while :; do
      u=; { read -r u _ < /proc/uptime; } 2>/dev/null || :; u=${u%%.*}
      a=; { read -r a _ < $R/afterparty-hook.alive; } 2>/dev/null || :; a=${a%%.*}
      [ -n "$u" ] && [ $((u - u0)) -lt 300 ] || exit 0
      [ -n "$a" ] && [ "$a" -ge $((u0 + 5)) ] 2>/dev/null && exit 0
      { echo "$u update" > $R/afterparty-busy; } 2>/dev/null || :
      sleep 5 || :
    done
  ) </dev/null >/dev/null 2>&1 &
}

# guard: a program of its own that stops any single step below this script that hangs for a minute, and names it in
# hook.log (update_guard.go). Seen on a speaker: a step hung with hook and services already stopped, and the speaker
# stayed silent until the hardware watchdog restarted it. A version without -update-guard ends at once.
# One per script: a second one (rollback after a failed start) would take the first for a step that hangs.
GUARD=
guard(){
  [ -z "$GUARD" ] && [ -x $D/bin/afterpartyd ] || return 0
  GUARD=1
  $D/bin/afterpartyd -update-guard $$ </dev/null >/dev/null 2>&1 &
}

# boot_services: a stopped step must not end the script before the hook runs; boot.sh does nothing if it already does
boot_services(){
  sh $D/boot.sh init && return 0
  log "starting the services failed (exit $?), trying again"
  sh $D/boot.sh init || log "starting the services failed again (exit $?)"
}

restart_all(){
  # ab hier laufen Hook und Dienste nicht mehr: boot.sh init muss folgen (on_exit), was davor auch scheitert
  PHASE=stopped
  busy_keep
  guard
  stop_all
  START_UP=$(up_s)
  # Hersteller-Software neu starten (Zielgerät): ein Fehler darin hält den Neustart der Dienste nicht auf
  target_update_restart || log "restarting the stock software failed (exit $?), continuing"
  rm -f $R/afterparty-fw.rules $R/afterparty-svc-*.state || true
  PHASE=
  boot_services
}

up_s(){ u=0; { read -r u _ < /proc/uptime; } 2>/dev/null || :; echo "${u%%.*}"; }

# hook_started: Lebenszeichen des Hooks von nach dem Neustart (START_UP; es entsteht in jedem Durchlauf, nach Firewall
# und target_init) und afterpartyd läuft? Wartet höchstens 120 x 2 s: ein Durchlauf mit langsamer Firewall dauerte auf
# einem Lautsprecher schon über 30 s.
hook_started(){
  n=0
  while [ $n -lt 120 ]; do
    a=; { read -r a _ < $R/afterparty-hook.alive; } 2>/dev/null || :; a=${a%%.*}
    if [ -n "$a" ] && [ "$a" -gt "$START_UP" ] 2>/dev/null; then
      [ -x $D/services/afterpartyd.sh ] || return 0
      p=; { read -r p < $R/afterparty-svc-afterpartyd.pid; } 2>/dev/null || :
      [ -n "$p" ] && kill -0 "$p" 2>/dev/null && return 0
    fi
    sleep 2 || :; n=$((n + 1))
  done
  return 1
}

# confirm_start: nach dem Neustart eines Updates. Der Hook beobachtet die Dienste - aber erst in seiner Schleife. Kommt er
# nie dort an, nähme niemand das Update zurück. Hier läuft noch dieses Skript (alles im Speicher, Sperre gehalten).
confirm_start(){
  [ -e $D/update-pending ] && [ ! -e $D/disable-hook ] || return 0
  [ -d "$P" ] || { confirm_back; return 0; }
  hook_started && return 0
  log "the new version did not start (no sign of life from the hook or afterpartyd), restoring the previous version"
  rollback "hook did not start"; restart_all; confirm_back
}

# confirm_back: after a rollback, or an update without a rollback copy, there is no version left to go back to. If the hook
# hung while starting (it no longer belongs to this script then, so the guard does not see it), start everything once more.
confirm_back(){
  [ ! -e $D/disable-hook ] && ! hook_started || return 0
  log "no sign of life from the hook or afterpartyd, starting the services once more"
  restart_all
}

# stop_all: Hook beenden, laufende Dienste beenden (sie werden vom neuen Hook gestartet), auf ihr Ende warten
# (höchstens 10 s: afterpartyd schreibt beim Beenden seine Einstellungen). PID-Dateien liest die Shell selbst (read, ohne Unterprozess): ein hängendes Programm beim Lesen hielte
# sonst das Update auf, mit beendetem Hook und Dienst (auf einem Lautsprecher beobachtet)
stop_all(){
  # in $R any program could name another process: only pid files of our own count
  pid=; ! ours $R/afterparty-hook.pid || { read -r pid < $R/afterparty-hook.pid; } 2>/dev/null || :
  [ -n "$pid" ] && kill "$pid" 2>/dev/null || true
  # it ends with the hook by itself; asked as well, because it must not start again what is stopped below
  p=; ! ours $R/afterparty-keeper.pid || { read -r p < $R/afterparty-keeper.pid; } 2>/dev/null || :
  [ -n "$p" ] && kill "$p" 2>/dev/null || true
  sleep 1 || :
  pids=
  for pf in $R/afterparty-svc-*.pid; do
    ours "$pf" || continue
    touch "${pf%.pid}.expected" 2>/dev/null || true
    p=; { read -r p < "$pf"; } 2>/dev/null || :
    [ -n "$p" ] && kill "$p" 2>/dev/null && pids="$pids $p"
  done
  n=0
  while [ -n "$pids" ] && [ $n -lt 10 ]; do
    left=; for p in $pids; do kill -0 "$p" 2>/dev/null && left="$left $p"; done
    pids=$left; [ -z "$pids" ] || { sleep 1 || :; n=$((n + 1)); }
  done
  return 0
}

# Zeilen aus .remove als ./Pfad. Erlaubt nur, was removablePath (update.go) erlaubt: Ersetzbares und alte Tidal-Dateien, nie
# Einstellungen oder Schlüssel. Übersprungen und protokolliert: alles andere, dazu .., ./, // und / am Anfang.
# scrub_logs: Zeilen mit einem Sendspin-Pairing-Token ("SP:" und mindestens 32 Buchstaben oder Ziffern: heute
# Version und base32, ältere Fassungen mit anderem Alphabet; ein dauerhaftes Geheimnis) aus den
# Protokollen entfernen. Ältere Fassungen schrieben ihn ohne -f ins Protokoll von sendspin-cli; neue tun es nie
# (alsa-quiet, afterpartyd). An Ort und Stelle (cat >): laufende Dienste schreiben mit O_APPEND weiter.
TOKEN_RE='SP:[0-9A-Za-z]{32,}'
scrub_logs(){
  for f in $D/log/*.log $D/log/*.log.1 $D/hook.log $D/hook.log.1; do
    [ -f "$f" ] && grep -Eq "$TOKEN_RE" "$f" 2>/dev/null || continue
    t=$(mktemp) || return 1
    n=$(grep -Ec "$TOKEN_RE" "$f")
    grep -Ev "$TOKEN_RE" "$f" > "$t"; cat "$t" > "$f"; rm -f "$t"
    log "$n lines with a pairing token removed from ${f#$D/}"
  done
}

removelist(){
  while read -r f; do
    case $f in
      "") continue ;;
      /*|*..*|*./*|*//*) log "skipped (.remove): $f" >&2; continue ;;
      bin/*|lib/*|services/*|bluez/bin/*|bluez/lib/*|bluez/libexec/*|tidal/lib/*|tidal/dbus-system.conf) echo "./$f" ;;
      *) log "skipped (.remove): $f" >&2 ;;
    esac
  done < .remove
}

# backup: Sicherung der Dateien, die ersetzt oder entfernt werden, nach .prev. Als Hardlink: die neue Datei kommt per
# mv, die alte bleibt so ohne zweite Kopie erhalten (/data ist auf dem Invoke nur 123 MB groß). An Ort und Stelle
# überschriebene Dateien (inplace) und Dateisysteme ohne Hardlinks: Kopie. afterpartyd prüft vorher den Platz dafür.
backup(){
  mkdir -p "$P"; : > "$P/.new-files"
  { find . -type f ! -name .remove ! -name VERSION; [ -n "$RM" ] && printf '%s\n' "$RM"; } | while read -r f; do
    if [ -f "$D/$f" ]; then
      mkdir -p "$P/$(dirname "$f")"
      if inplace "$f" || ! ln "$D/$f" "$P/$f" 2>/dev/null; then cp -p "$D/$f" "$P/$f"; fi
    else echo "$f" >> "$P/.new-files"; fi
  done
  # update-applying: ein abgebrochenes Ersetzen, VERSION kann schon neu sein, ohne dass die Programme da sind
  [ -e $D/update-applying ] || cat $D/VERSION > "$P/VERSION" 2>/dev/null || true
}

# not_judged: services that were switched off, not installed or failing (3 times or more) before the update. If one of them
# fails afterwards, that says nothing about the new version, so the watch in hook.sh leaves it out. One that is only down for
# a moment is judged. In $R any program could claim such a thing: only files of our own count.
ours(){ [ -f "$1" ] && [ ! -L "$1" ] && [ -O "$1" ]; }
not_judged(){
  for f in $D/services/*.sh; do
    s=${f##*/}; s=${s%.sh}; [ "$s" != afterpartyd ] && [ -f "$f" ] || continue
    m=; x=0
    ! ours $R/afterparty-svc-$s.mode || { read -r m < $R/afterparty-svc-$s.mode; } 2>/dev/null || :
    ! ours $R/afterparty-svc-$s.state || { read -r x _ < $R/afterparty-svc-$s.state; } 2>/dev/null || :
    case $m in off|missing) printf ' %s' "$s"; continue ;; esac
    [ "${x:-0}" -lt 3 ] 2>/dev/null || printf ' %s' "$s"
  done
}

# watchdog_default_on: from this version on the hardware watchdog is on by default. Speakers installed before have the
# old default "off" written in their settings; the first update to such a version switches it on once. If the installed
# version already has this function, "off" is the owner's choice and stays.
watchdog_default_on(){
  grep -q '^WATCHDOG="off"' $D/config 2>/dev/null || return 0
  t=$(mktemp $D/config.XXXXXX) || return 1
  if cp -p $D/config "$t" && sed 's/^WATCHDOG="off"/WATCHDOG="on"/' $D/config > "$t" && [ -s "$t" ] && mv -f "$t" $D/config; then
    log "hardware watchdog switched on (new default; WATCHDOG in config)"
  else rm -f "$t"; return 1; fi
}

apply(){
  S=$1
  [ -d "$S" ] || { echo "Staging dir $S missing" >&2; exit 1; }
  cd "$S"
  PHASE=backup
  # Bringt das Paket eine target.sh, gelten deren Funktionen (die installierte kann älter sein); sie bleiben im
  # Speicher, auch für restart_all und einen späteren Rückfall
  # shellcheck disable=SC1091
  [ -f target.sh ] && . ./target.sh
  leave=$(not_judged) || leave=
  rm -rf "$P"
  RM=; [ -f .remove ] && RM=$(removelist)
  # Starter des Umzugs: nach dem Umzug (state done) unbenutzt
  [ "$(cat "$M/state" 2>/dev/null)" = "done" ] && rm -rf "$M"
  if [ "${AFTERPARTY_NO_PREV:-}" = 1 ]; then
    # von Hand (afterpartyd -update-file … -without-rollback): keine Sicherung; die alte ist entfernt (andere Fassung)
    log "applying without a rollback copy (by hand): no rollback for this update"
  else backup; fi
  wdnew=0; [ -f $D/apply-update.sh ] && ! grep -q '^watchdog_default_on()' $D/apply-update.sh && wdnew=1
  target_update_note apply || log "noting the stock software's files failed, continuing"
  # Vermerk vor dem Ersetzen, auf dem Flash: ein Stromausfall mitten darin hinterließe sonst einen Mischstand, den
  # niemand bemerkt. Der Hook nimmt ihn beim nächsten Start zurück (update_interrupted).
  echo "$S" > $D/update-applying; sync
  PHASE=replacing
  find . -type f ! -name .remove | while read -r f; do
    if inplace "$f" && [ -f "$D/$f" ]; then cat "$f" > "$D/$f"; rm -f "$f"; continue; fi
    mkdir -p "$D/$(dirname "$f")"; mv -f "$f" "$D/$f"
  done
  [ -n "$RM" ] && printf '%s\n' "$RM" | while read -r f; do rm -f "$D/$f"; done
  sync; rm -f $D/update-applying; sync
  chmod 600 $D/authorized_keys 2>/dev/null || true
  chmod 755 $D/*.sh $D/bin/* $D/services/*.sh 2>/dev/null || true
  PHASE=
  cd $D; rm -rf "$S" || true
  rm -f $D/update-starts || true
  # Vorher keine vollständige Version da (Erstinstallation, auch eine fortgesetzte): .prev enthielte nur "alles löschen",
  # und ein Rückfall nähme dem Lautsprecher jeden Zugang
  [ -s "$P/VERSION" ] || rm -rf "$P"
  if [ "${WATCH:-1}" = 1 ]; then { date +%s && echo "$leave "; } > $D/update-pending || log "update-pending not written: no watch"; fi
  rm -f $D/update-rolledback || true
  [ $wdnew = 0 ] || watchdog_default_on || log "switching the hardware watchdog on failed, it stays off"
  scrub_logs || log "removing pairing tokens from the logs failed"
  log "applied ($(cat $D/VERSION 2>/dev/null || echo '?'))"
}

rollback(){
  [ -d "$P" ] || { log "no previous version (.prev)"; rm -f $D/update-pending $D/update-applying; exit 1; }
  cd "$P"
  PHASE=rolling
  echo rollback > $D/update-applying && sync || true   # a power cut from here on: the next start goes on with this
  # Version, von der zurückgefallen wird: die nächtliche Installation nimmt sie nicht wieder (update_night.go)
  cat $D/VERSION > $D/update-heldback 2>/dev/null || true
  # Vor dem Zurücklegen: nur wenn sich die Dateien der Hersteller-Software dabei ändern, startet sie neu (hörbar)
  target_update_note rollback || log "noting the stock software's files failed, continuing"
  # Zurücklegen per mv: ersetzt den Verzeichniseintrag, statt in die Datei zu schreiben. Ein laufendes Programm ("Text
  # file busy") hält den Rückfall so nicht auf, und geladene Bibliotheken laufender Prozesse bleiben unberührt.
  # Liste vorher sammeln, damit find nicht durch einen Ordner läuft, aus dem gerade verschoben wird.
  list=$(find . -type f ! -name .new-files ! -name VERSION)
  printf '%s\n' "$list" | while read -r f; do
    [ -n "$f" ] || continue
    # eine Datei, die nicht zurückkommt, hält den Rest nicht auf
    if inplace "$f" && [ -f "$D/$f" ]; then cat "$f" > "$D/$f" || log "not restored: $f"
    else { mkdir -p "$D/$(dirname "$f")" && mv -f "$f" "$D/$f"; } || log "not restored: $f"; fi
  done
  [ ! -f .new-files ] || while read -r f; do [ -z "$f" ] || rm -f "$D/$f" || true; done < .new-files
  [ -f VERSION ] && cp VERSION $D/VERSION
  cd $D; rm -rf "$P"
  rm -f $D/update-pending $D/update-starts
  echo "$(date +%s) ${1:-}" > $D/update-rolledback
  sync; rm -f $D/update-applying
  # Rückfall auf eine Version vor der Umbenennung (Oktober 2026): deren Hook sucht das eigene dropbear unter dem alten
  # Namen - sonst hielte er SSH für tot und schaltete den Original-sshd und adbd ein
  if grep -q "invoke-dropbear.pid" $D/hook.sh 2>/dev/null && [ -f $R/afterparty-dropbear.pid ]; then
    cp $R/afterparty-dropbear.pid $R/invoke-dropbear.pid
  fi
  PHASE=
  log "rolled back (${1:-no reason}), previous version restored"
}

case ${1:-} in
  apply)
    WATCH=1; RESTART=1
    for o in "${3:-}" "${4:-}"; do case $o in nowatch) WATCH=0 ;; norestart) RESTART=0 ;; esac; done
    lock; apply "${2:?staging dir missing}"; [ $RESTART = 0 ] || { restart_all; confirm_start; } ;;
  rollback)
    lock
    # .prev einer Erstinstallation durch einen älteren Installer: dasselbe (ein unterbrochenes Ersetzen darf zurück)
    if [ -d "$P" ] && [ ! -s "$P/VERSION" ] && [ ! -e $D/update-applying ]; then log "the rollback copy holds no version, removed"; rm -rf "$P"; fi
    rollback "${2:-}"; restart_all; confirm_back ;;
  *) sed -n '2,14p' "$0"; exit 2 ;;
esac
