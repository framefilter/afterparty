#!/bin/sh
# Übergang älterer Installationen (bis Oktober 2026 hieß alles "invoke"): /data/invoke -> /data/afterparty,
# invoked -> afterpartyd, /run/invoke-* -> /run/afterparty-*, Autostart-Pfad in /data/dnsmasq.conf.
# Läuft bei jedem Start (boot.sh vor dem Hook) und vor jeder Installation (install.sh); ohne alte Installation tut es
# nichts. Alte Prozesse (Hook, Dienste) werden beendet: der neue Hook startet sie mit den neuen Namen (Tonkette,
# Regler) neu. Das eigene dropbear läuft weiter (seine PID-Datei bekommt nur den neuen Namen), SSH reißt nicht ab.
# /data/invoke bleibt als Verweis auf /data/afterparty: der alte Autostart-Pfad und alte Skripte gehen weiter.
OLD=${AFTERPARTY_OLD_DIR:-/data/invoke}
NEW=${AFTERPARTY_DIR:-/data/afterparty}
R=${AFTERPARTY_RUN:-/run}
CONF=${AFTERPARTY_DNSMASQ:-/data/dnsmasq.conf}

# Protokoll ins vorhandene Verzeichnis (vor dem Umzug ins alte, es zieht mit um). Nie $NEW anlegen: sonst sähe
# Schritt 2 "beide vorhanden" und würde nicht verschieben.
log(){ d=$NEW; [ -d "$d" ] || d=$OLD; [ -d "$d" ] || return 0; echo "$(date '+%Y-%m-%d %H:%M:%S') migrate: $*" >> "$d/hook.log"; }

# 1. Laufende alte Prozesse: Hook und Dienste beenden, dropbear behalten
if [ -e "$R/invoke-hook.pid" ]; then
  p=$(cat "$R/invoke-hook.pid" 2>/dev/null)
  rm -f "$R/invoke-hook.pid"
fi
for pf in "$R"/invoke-svc-*.pid; do
  [ -f "$pf" ] || continue
  p=$(cat "$pf" 2>/dev/null)
  rm -f "$pf"
done
if [ -f "$R/invoke-dropbear.pid" ] && [ ! -e "$R/afterparty-dropbear.pid" ]; then
  mv "$R/invoke-dropbear.pid" "$R/afterparty-dropbear.pid"
fi
for f in "$R"/invoke-*; do [ -e "$f" ] && rm -f "$f"; done

# 2. Verzeichnis
if [ -d "$OLD" ] && [ ! -L "$OLD" ]; then
  if [ ! -e "$NEW" ]; then
    mv "$OLD" "$NEW" && ln -s "$NEW" "$OLD" && log "$OLD -> $NEW moved (symlink kept)"
  else
    # beide vorhanden (z. B. Installer hat schon kopiert): was im neuen fehlt, aus dem alten übernehmen
    # (Konfiguration, Schlüssel, Kopplungen, Spotify-Anmeldung), dann das alte beiseite legen. Verschieben statt
    # kopieren: /data ist auf dem Invoke nur 123 MB groß, eine zweite Kopie der Programme passt nicht.
    (cd "$OLD" && find . -type f -o -type l) | while read -r f; do
      { [ -e "$NEW/$f" ] || [ -L "$NEW/$f" ]; } && continue
      mkdir -p "$(dirname "$NEW/$f")" && mv "$OLD/$f" "$NEW/$f"
    done
  fi
fi
[ -d "$NEW" ] || exit 0

# 3. alte Datei- und Programmnamen
if [ -f "$NEW/invoked.json" ] && [ ! -e "$NEW/afterpartyd.json" ]; then
  mv "$NEW/invoked.json" "$NEW/afterpartyd.json" && log "invoked.json -> afterpartyd.json"
fi
for f in services/invoked.sh bin/invoked lib/ladspa/invoke-viz-tap.so lib/ladspa/invoke-eq.so; do
done

running(){ p=; { read -r p < "$1"; } 2>/dev/null || :; [ -n "$p" ] && kill -0 "$p" 2>/dev/null; }
# 4. Autostart-Pfad
if grep -q "dhcp-script=$OLD/boot.sh" "$CONF" 2>/dev/null; then
  sed -e "s#dhcp-script=$OLD/boot.sh#dhcp-script=$NEW/boot.sh#" -e "s#Autostart-Haken ($OLD/boot.sh)#Autostart-Haken ($NEW/boot.sh)#" \
      -e "s#Invoke-Hack: Autostart-Haken#Afterparty: Autostart-Haken#" "$CONF" > "$CONF.new" &&
  rm -f "$CONF.new"
fi
    # Buchführung des Programms unter dem anderen Namen: es läuft nicht mehr (late), seine PID gehörte bald einem
    # fremden Prozess
    case $s in "-svc-${1}d".*) rm -f "$e"; continue ;; esac
exit 0
