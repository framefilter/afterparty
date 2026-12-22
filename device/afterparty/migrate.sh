#!/bin/sh
# Übergang älterer Installationen. Läuft bei jedem Start (boot.sh vor allem anderen, was $D liest) und vor jeder
# Installation (install.sh); ohne alte Installation tut es nichts.
#
# 1. bis Oktober 2026 hieß alles "invoke": /data/invoke -> /data/afterparty, invoked -> afterpartyd,
#    /run/invoke-* -> /run/afterparty-*, Autostart-Pfad in /data/dnsmasq.conf. Alte Prozesse (Hook, Dienste) werden
#    beendet; der neue Hook startet sie mit den neuen Namen neu. /data/invoke bleibt als Verweis.
# 2. bis Dezember 2026 hieß das Projekt "Leuchtfeuer": /data/leuchtfeuer, -dns und -sendspin -> /data/afterparty…,
#    Autostart-Pfad und Nameserver-Dateien in /data/dnsmasq.conf, Einstellungen und Protokolle von leuchtfeuerd,
#    /run/leuchtfeuer-*. So wechselt auch eine Installation des Originals zu Afterparty (install.sh). Einen Rückweg in
#    die alte Anordnung gibt es seit Release 6 nicht mehr.
#
# Zu 2: Ein Verzeichnis lässt sich nicht in einem Schritt gegen einen Verweis tauschen (Kernel 3.8, kein
# RENAME_EXCHANGE), und dnsmasq.conf nennt den einzigen Autostart. Während des Umzugs zeigt dhcp-script deshalb auf
# einen Starter an festem Ort ($M/boot.sh): ein Stromausfall in jedem Schritt hinterlässt einen Autostart, der den
# Umzug zu Ende führt (Zustand in $M/state: forward, done) und dann das passende boot.sh startet. $M liegt in /data,
# gehört root und ist nur für root zugänglich; dort liegen auch das Original von dnsmasq.conf (für eine Wiederherstellung
# von Hand) und eine Kopie dieses Skripts. Jede Änderung an dnsmasq.conf: Zwischendatei, dann rename. Das nächste
# Update entfernt $M (apply-update.sh).
# Die alten Namen bleiben als Verweise von root (relativ, im selben Verzeichnis), solange der laufende dnsmasq die
# alten Nameserver-Pfade liest: bis zu seinem nächsten Start. Danach entfallen sie, einen Start von dnsmasq später als
# nötig (drop_links). Der neue Code schreibt nie über die alten Pfade.
# Was laufende alte Prozesse noch offen haben (Einstellungen von leuchtfeuerd, /run), zieht erst um, wenn Hook und
# leuchtfeuerd nicht mehr laufen (nach dem Neustart durch apply-update.sh oder beim nächsten Start). Der Watchdog-Wächter
# läuft durch: seine Lebenszeichen-Dateien unter dem alten Namen werden Verweise auf die neuen.
NEW=${AFTERPARTY_DIR:-/data/afterparty}
DR=${AFTERPARTY_DATA_ROOT:-${NEW%/*}}
OLD=${AFTERPARTY_OLD_DIR:-$DR/invoke}
R=${AFTERPARTY_RUN:-/run}
CONF=${AFTERPARTY_DNSMASQ:-$DR/dnsmasq.conf}
LF=$DR/leuchtfeuer
M=$DR/.afterparty-migrate
ME=$(id -u)
SELF=$0

# Protokoll ins vorhandene Verzeichnis (vor dem Umzug ins alte, es zieht mit um). Nie $NEW anlegen: sonst sähe der
# Umzug "beide vorhanden" und würde nicht verschieben.
log(){
  for d in "$NEW" "$LF" "$OLD"; do
    [ -d "$d" ] || continue
    echo "$(date '+%Y-%m-%d %H:%M:%S') migrate: $*" >> "$d/hook.log"; return 0
  done
}

# Prüfpunkte für den Test (Stromausfall nach dem Schritt): AFTERPARTY_TEST_CUT=<Name> bricht dort ab
cut(){
  [ -n "${AFTERPARTY_TEST_TRACE:-}" ] && echo "$1" >> "$AFTERPARTY_TEST_TRACE"
  [ "${AFTERPARTY_TEST_CUT:-}" = "$1" ] && exit 99
  return 0
}

# ======================================================================== 1. invoke -> afterparty (Oktober 2026)
from_invoke(){
  invoke_procs
  invoke_dir
  [ -d "$NEW" ] || return 0
  if [ -f "$NEW/invoked.json" ] && [ ! -e "$NEW/afterpartyd.json" ]; then
    mv "$NEW/invoked.json" "$NEW/afterpartyd.json" && log "invoked.json -> afterpartyd.json"
  fi
  for f in services/invoked.sh bin/invoked lib/ladspa/invoke-viz-tap.so lib/ladspa/invoke-eq.so; do
    [ -e "$NEW/$f" ] && rm -f "$NEW/$f" && log "$f removed (now called afterparty…)"
  done
  if grep -q "dhcp-script=$OLD/boot.sh" "$CONF" 2>/dev/null; then
    sed -e "s#dhcp-script=$OLD/boot.sh#dhcp-script=$NEW/boot.sh#" -e "s#Autostart-Haken ($OLD/boot.sh)#Autostart-Haken ($NEW/boot.sh)#" \
        -e "s#Invoke-Hack: Autostart-Haken#Afterparty: Autostart-Haken#" "$CONF" > "$CONF.new" &&
      grep -q "dhcp-script=$NEW/boot.sh" "$CONF.new" && cat "$CONF.new" > "$CONF" && log "Autostart path in $CONF updated"
    rm -f "$CONF.new"
  fi
}

# Laufende alte Prozesse: Hook und Dienste beenden, dropbear behalten (seine PID-Datei bekommt den neuen Namen)
invoke_procs(){
  if [ -e "$R/invoke-hook.pid" ]; then
    p=$(cat "$R/invoke-hook.pid" 2>/dev/null)
    [ -n "$p" ] && [ "$p" != "$$" ] && kill "$p" 2>/dev/null && log "old hook (pid $p) stopped"
    rm -f "$R/invoke-hook.pid"
  fi
  for pf in "$R"/invoke-svc-*.pid; do
    [ -f "$pf" ] || continue
    p=$(cat "$pf" 2>/dev/null)
    [ -n "$p" ] && kill "$p" 2>/dev/null && log "old service $(basename "$pf" .pid) (pid $p) stopped"
    rm -f "$pf"
  done
  if [ -f "$R/invoke-dropbear.pid" ] && [ ! -e "$R/afterparty-dropbear.pid" ]; then
    mv "$R/invoke-dropbear.pid" "$R/afterparty-dropbear.pid"
  fi
  for f in "$R"/invoke-*; do [ -e "$f" ] && rm -f "$f"; done
}

invoke_dir(){
  [ -d "$OLD" ] && [ ! -L "$OLD" ] || return 0
  if [ ! -e "$NEW" ]; then
    mv "$OLD" "$NEW" && ln -s "$NEW" "$OLD" && log "$OLD -> $NEW moved (symlink kept)"
    return 0
  fi
  # beide vorhanden (z. B. Installer hat schon kopiert): was im neuen fehlt, aus dem alten übernehmen
  # (Konfiguration, Schlüssel, Kopplungen, Spotify-Anmeldung), dann das alte beiseite legen. Verschieben statt
  # kopieren: /data ist auf dem Invoke nur 123 MB groß, eine zweite Kopie der Programme passt nicht.
  (cd "$OLD" && find . -type f -o -type l) | while read -r f; do
    { [ -e "$NEW/$f" ] || [ -L "$NEW/$f" ]; } && continue
    mkdir -p "$(dirname "$NEW/$f")" && mv "$OLD/$f" "$NEW/$f"
  done
  rm -rf "$OLD.alt"; mv "$OLD" "$OLD.alt" && ln -s "$NEW" "$OLD" && log "$OLD merged into $NEW (rest in $OLD.alt)"
}

# ======================================================================== 2. leuchtfeuer -> afterparty (Dezember 2026)
PAIRS="leuchtfeuer:afterparty leuchtfeuer-dns:afterparty-dns leuchtfeuer-sendspin:afterparty-sendspin"
FILES="leuchtfeuerd.json:afterpartyd.json leuchtfeuerd.json.prev:afterpartyd.json.prev ports.leuchtfeuerd:ports.afterpartyd
log/leuchtfeuerd.log:log/afterpartyd.log log/leuchtfeuerd.log.1:log/afterpartyd.log.1"

state(){ cat "$M/state" 2>/dev/null; }
# put <Datei> <Inhalt>: nur in $M (root, 0700), daher ein fester Zwischenname
put(){ printf '%s\n' "$2" > "$1.tmp" && mv -f "$1.tmp" "$1"; }
real_dir(){ [ -d "$1" ] && [ ! -L "$1" ]; }
absent(){ [ ! -e "$1" ] && [ ! -L "$1" ]; }
running(){ p=; { read -r p < "$1"; } 2>/dev/null || :; [ -n "$p" ] && kill -0 "$p" 2>/dev/null; }

# conf_put <Quelle>: dnsmasq.conf atomar ersetzen, Rechte wie bisher. Zwischendatei mit zufälligem Namen: /data ist
# für alle beschreibbar.
conf_put(){
  mode=$(stat -c %a "$CONF" 2>/dev/null) || mode=644
  t=$(mktemp "$CONF.XXXXXX") || return 1
  if cat "$1" > "$t" && chmod "$mode" "$t" && mv -f "$t" "$CONF"; then sync; return 0; fi
  rm -f "$t"; return 1
}
conf_launcher(){
  [ -f "$CONF" ] || return 0
  sed "s#^dhcp-script=.*#dhcp-script=$M/boot.sh#" "$CONF" > "$M/conf.new" && conf_put "$M/conf.new"
}
conf_forward(){
  [ -f "$M/dnsmasq.conf.orig" ] || return 0
  sed -e "s#$DR/leuchtfeuer-dns/#$DR/afterparty-dns/#g" -e "s#$DR/leuchtfeuer/#$DR/afterparty/#g" \
      -e '/^#/s/Leuchtfeuer: /Afterparty: /' "$M/dnsmasq.conf.orig" > "$M/conf.new" && conf_put "$M/conf.new"
}

# launcher: Starter und Kopie dieses Skripts nach $M (der Starter ruft nur die Kopie, die bleibt bis zum Ende)
launcher(){
  if [ ! -f "$M/migrate.sh" ]; then
    cp "$SELF" "$M/migrate.sh.tmp" && mv -f "$M/migrate.sh.tmp" "$M/migrate.sh" || return 1
  fi
  printf '#!/bin/sh\n# Autostart während der Umbenennung (siehe migrate.sh)\n[ "$1" = init ] || exit 0\nexec sh %s/migrate.sh launch\n' \
    "$M" > "$M/boot.sh.tmp" && chmod 755 "$M/boot.sh.tmp" && mv -f "$M/boot.sh.tmp" "$M/boot.sh"
}

# prepare: $M neu anlegen (nur root), Original von dnsmasq.conf sichern, Starter bereitlegen
prepare(){
  [ -f "$SELF" ] || { log "ERROR: rename needs migrate.sh as a file, not on stdin"; return 1; }
  rm -rf "$M"; mkdir -m 700 "$M" 2>/dev/null || { log "ERROR: $M cannot be created"; return 1; }
  real_dir "$M" && [ "$(stat -c %u "$M")" = "$ME" ] || { log "ERROR: $M is not ours"; return 1; }
  if [ -f "$CONF" ]; then
    cp -p "$CONF" "$M/dnsmasq.conf.orig.tmp" && mv -f "$M/dnsmasq.conf.orig.tmp" "$M/dnsmasq.conf.orig" || return 1
  fi
  launcher && put "$M/state" forward && sync && cut prepared
}

# compat_link <alter Pfad> <neuer Name>: Verweis von root. Was ein anderer Benutzer dort angelegt hat (in der kurzen
# Lücke nach dem Verschieben), kommt nach $M; ein echtes Verzeichnis von root bleibt unberührt (Fehler).
compat_link(){
  if [ -L "$1" ] && [ "$(readlink "$1")" = "$2" ] && [ "$(stat -c %u "$1")" = "$ME" ]; then return 0; fi
  if ! absent "$1"; then
    if [ -L "$1" ] || [ "$(stat -c %u "$1")" != "$ME" ]; then
      mv "$1" "$M/foreign.${1##*/}.$$" && log "WARNING: unexpected $1 set aside to $M"
    else log "ERROR: $1 and $DR/$2 both exist, left as they are"; return 1; fi
  fi
  ln -s "$2" "$1" && sync
}

# move_dirs: die drei Verzeichnisse, mit Verweis unter dem alten Namen
move_dirs(){
  for p in $PAIRS; do
    a=$DR/${p%%:*} b=$DR/${p#*:}
    if real_dir "$a" && absent "$b"; then mv "$a" "$b" && sync && cut "moved-${b##*/}" || return 1; fi
    if real_dir "$b"; then compat_link "$a" "${b##*/}" && cut "linked-${a##*/}" || return 1; fi
  done
}

forward(){
  conf_launcher || { log "ERROR: rename: dnsmasq.conf not changed, stopped"; return 1; }
  cut launcher-on
  move_dirs || { log "ERROR: rename: moving the directories failed, retried at the next start"; return 1; }
  conf_forward || { log "ERROR: rename: dnsmasq.conf not updated, retried at the next start"; return 1; }
  cut conf-new
  put "$M/state" "done" && rm -f "$M/boot.sh" && sync && cut "done"
  log "$LF -> $NEW (also -dns, -sendspin) moved, old names kept as symlinks"
}

# files_rename <Verzeichnis>: Einstellungen, Ports und Protokolle von leuchtfeuerd; im Mikrofon der Tonkette steht
# ihr Name (leuchtfeuer_mic)
files_rename(){
  for p in $FILES; do
    a=$1/${p%%:*} b=$1/${p#*:}
    [ -f "$a" ] && absent "$b" && mv "$a" "$b" && log "${a##*/} -> ${b##*/}"
  done
  f=leuchtfeuer_mic t=afterparty_mic j=afterpartyd
  for s in "$1/$j.json" "$1/$j.json.prev"; do
    grep -q "\"$f\"" "$s" 2>/dev/null || continue
    cp -p "$s" "$s.mig" && sed "s/\"$f\"/\"$t\"/g" "$s" > "$s.mig" && mv -f "$s.mig" "$s" && log "${s##*/}: $f -> $t"
  done
  return 0
}

# run_names <von> <nach>: Laufzeitdateien in /run (nur wenn die Prozesse dazu nicht laufen). Ausgenommen: die
# übergebene Update-Sperre und Sockets. Lebenszeichen für den Watchdog (hook.alive, busy): unter dem alten Namen ein
# Verweis auf den neuen, damit ein laufender Wächter beider Fassungen sie findet.
run_names(){
  for x in -hook.alive -busy; do [ -L "$R/$2$x" ] && rm -f "$R/$2$x"; done
  for e in "$R/$1" "$R/$1"-*; do
    absent "$e" && continue
    s=${e#"$R/$1"}
    case $s in -update.lock|*.sock|-hook.alive|-busy) continue ;; esac
    # Buchführung des Programms unter dem anderen Namen: es läuft nicht mehr (late), seine PID gehörte bald einem
    # fremden Prozess
    case $s in "-svc-${1}d".*) rm -f "$e"; continue ;; esac
    if [ -L "$e" ]; then rm -f "$e"; elif absent "$R/$2$s"; then mv "$e" "$R/$2$s" 2>/dev/null || true; fi
  done
  for x in -hook.alive -busy; do
    [ -L "$R/$1$x" ] && continue
    [ -f "$R/$1$x" ] && absent "$R/$2$x" && cp -p "$R/$1$x" "$R/$2$x"
    ln -s "$2$x" "$R/$1$x.tmp" 2>/dev/null && mv -f "$R/$1$x.tmp" "$R/$1$x"
  done
  return 0
}

# late: was alte Prozesse noch offen haben: Einstellungen erst, wenn leuchtfeuerd nicht mehr läuft (es schriebe sie
# sonst unter dem alten Namen neu), /run erst, wenn der alte Hook nicht mehr läuft (er führt dort Buch)
late(){
  real_dir "$NEW" || return 0
  running "$R/leuchtfeuer-svc-leuchtfeuerd.pid" || files_rename "$NEW"
  running "$R/leuchtfeuer-hook.pid" && return 0
  for e in "$R/leuchtfeuer" "$R"/leuchtfeuer-*; do
    absent "$e" && continue
    case $e in *-hook.alive|*-busy|*.sock|*-update.lock) [ -L "$e" ] && continue ;; esac
    run_names leuchtfeuer afterparty; return 0
  done
}

# drop_links: beim Start von dnsmasq (boot.sh: "dnsmasq-start"), erst einen Start später als nötig. Der Zustand jetzt
# sagt nicht, was dieses dnsmasq gelesen hat: es kann die alte dnsmasq.conf gelesen haben, bevor ein gleichzeitiger
# Umzug fertig wurde, und nutzt die alten Pfade dann weiter. Darum merkt sich der erste Start nach dem fertigen Umzug
# (dnsmasq.conf ohne alten Pfad) das nur ($LINKS_MARK); entfernt wird beim nächsten Start von dnsmasq, der
# zwangsläufig danach begann und damit die neue dnsmasq.conf las (einen Rückweg zu den alten Pfaden gibt es nicht).
# Nur eigene Verweise auf das passende neue Verzeichnis.
LINKS_MARK=$NEW/.links-drop-next
drop_links(){
  { [ "$(state)" = "done" ] || absent "$M"; } && real_dir "$NEW" || return 0
  if grep -q -e "$DR/leuchtfeuer/" -e "$DR/leuchtfeuer-dns/" "$CONF" 2>/dev/null; then rm -f "$LINKS_MARK"; return 0; fi
  n=0
  for p in $PAIRS; do
    a=$DR/${p%%:*} b=${p#*:}
    [ -L "$a" ] && [ "$(readlink "$a")" = "$b" ] && [ "$(stat -c %u "$a")" = "$ME" ] || continue
    n=$((n + 1))
    [ -f "$LINKS_MARK" ] && [ ! -L "$LINKS_MARK" ] || continue
    rm -f "$a" && log "$a removed (link from the rename, dnsmasq now reads the new paths)"
  done
  if [ -f "$LINKS_MARK" ] || [ $n = 0 ]; then rm -f "$LINKS_MARK"; return 0; fi
  : > "$LINKS_MARK" && log "links from the rename stay until the next start of dnsmasq"
}

rename_step(){
  case $(state) in
    forward) forward ;;
    *) real_dir "$LF" && absent "$NEW" && prepare && forward ;;
  esac
  late
}

case ${1:-} in
  launch)
    # Starter (dnsmasq, dhcp-script): Umzug zu Ende führen, dann das passende boot.sh
    rename_step </dev/null >/dev/null 2>&1
    b=$NEW/boot.sh; real_dir "$NEW" && [ -f "$b" ] || b=$LF/boot.sh
    exec sh "$b" init ;;
  dnsmasq-start) from_invoke; drop_links; rename_step; exit 0 ;;
  *) from_invoke; rename_step; exit 0 ;;
esac
