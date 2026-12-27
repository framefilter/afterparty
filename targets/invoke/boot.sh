#!/bin/sh
# Autostart-Haken: dnsmasq (/etc/dnsmasq.conf -> /data/dnsmasq.conf) ruft dieses Skript als
# dhcp-script auf; wegen "leasefile-ro" beim Start mit "init". dnsmasq erwartet auf stdout
# eine Lease-Liste -> nichts ausgeben, sofort zurückkehren, eigentliche Arbeit in hook.sh.
# Mit dem eigenen Systemabbild (Installationswerkzeug, eigenes Projekt) ruft es zuerst run-dnscacher.sh mit "init early" auf, noch vor dem
# WLAN; der Aufruf von dnsmasq findet dann den Hook schon laufen.
[ "$1" = init ] || exit 0
# Zuerst die Startkette schützen (hook.sh: data_guard): die Hersteller-Firmware setzt /data bei jedem Start auf 0777,
# dann könnte jeder Benutzer dnsmasq.conf oder /data/afterparty ersetzen. Verweise in Sticky-Verzeichnissen nur noch
# für ihren Besitzer; /data 1777, nicht 0755 (dhcpcd legt als Benutzer dhcp dort seine Dateien an). chmod nur auf "."
# nach cd -P und Prüfung von Ort und Besitzer: ein Pfad könnte zwischen Prüfung und chmod ausgetauscht werden.
# Was nicht passt, bleibt hier unverändert; der Hook legt es gleich danach beiseite.
for k in protected_symlinks protected_hardlinks; do echo 1 > "${AFTERPARTY_SYSCTL:-/proc/sys}/fs/$k"; done 2>/dev/null
me=$(id -u)
top=$(cd -P "${AFTERPARTY_DATA_ROOT:-/data}" 2>/dev/null && [ "$(stat -c %u .)" = "$me" ] && chmod 1777 . && pwd -P)
for d in misc crash misc/bluedroid; do
  [ -n "$top" ] && [ ! -L "$top/$d" ] || continue
  (cd -P "$top/$d" && [ "$(pwd -P)" = "$top/$d" ] && [ "$(stat -c %u .)" = "$me" ] && [ "$(stat -c %u ..)" = "$me" ] &&
    chmod 1777 .) 2>/dev/null
done
# Übergang älterer Installationen: siehe migrate.sh. Vor allem, was $D liest (adb, sshd, Firewall): nach einem
# Stromausfall mitten in einem Update liegt $D sonst noch unter dem alten Namen. Ruft dnsmasq dieses Skript bei seinem
# eigenen Start (nicht apply-update.sh), hat es dnsmasq.conf eben neu gelesen ("dnsmasq-start").
# Kleine Dateien mit "read" (ohne Unterprozess), siehe rdv in hook.sh
c=; { read -r c < "${AFTERPARTY_PROC:-/proc}/$PPID/comm"; } 2>/dev/null || :
how=; [ "$c" = dnsmasq ] && how=dnsmasq-start
sh "$(dirname "$0")/migrate.sh" $how </dev/null >/dev/null 2>&1
# Nach der Installation die adb-Root-Shell (Port 5555) sofort schließen, noch vor dem Hook (target.sh: adb_off)
[ -e /data/afterparty/disable-adb ] && stop adbd >/dev/null 2>&1
# Original-sshd (dropbear 2016.72 mit -B: root ohne Passwort) sofort aus; das eigene startet der Hook
[ -e /data/afterparty/disable-adb ] && stop sshd >/dev/null 2>&1
# Firewall sofort und synchron (vor dem Hook): sonst wäre das Gerät die ersten Sekunden nach dem DHCP
# ohne die Kette erreichbar. Dieselbe Kette, die der Hook in jedem Durchlauf prüft. Die knapp 1 s zwischen DHCP und
# diesem Skript bleibt: einen früheren Haken gibt es nicht.
sh "$(dirname "$0")/hook.sh" --firewall </dev/null >/dev/null 2>&1
# nur eine Pid-Datei von root zählt (sonst hielte eine untergeschobene den Hook auf)
pf=${AFTERPARTY_RUN:-/run}/afterparty-hook.pid
pid=; [ ! -L "$pf" ] && [ "$(stat -c %u "$pf" 2>/dev/null)" = "$(id -u)" ] && { read -r pid < "$pf"; } 2>/dev/null
[ -n "$pid" ] && kill -0 "$pid" 2>/dev/null && exit 0
# Update, dessen Hook seine Schleife nie erreicht (das Gerät startet vorher neu, etwa durch den Watchdog oder von
# Hand): zwei solche Starts, dann beim dritten den vorigen Stand zurück; apply-update.sh startet danach alles. Der Hook
# löscht den Zähler in seinem ersten Durchlauf. Nicht beim Löschen aller Einstellungen (startet absichtlich vorher neu).
d=$(dirname "$0")
if { [ "$how" = dnsmasq-start ] || [ "${2:-}" = early ]; } && [ -d "$d/.prev" ] && [ ! -e "$d/disable-hook" ] && [ ! -e "$d/erase-pending" ] &&
   { [ -e "$d/update-pending" ] || [ -e "$d/update-applying" ]; }; then
  n=; { read -r n < "$d/update-starts"; } 2>/dev/null
  case $n in ''|*[!0-9]*) n=0 ;; esac
  if [ "$n" -ge 2 ]; then
    rm -f "$d/update-starts"
    setsid sh "$d/apply-update.sh" rollback "hook did not start" </dev/null >/dev/null 2>&1 &
    exit 0
  fi
  { echo $((n + 1)) > "$d/update-starts"; } 2>/dev/null; sync
fi
setsid /data/afterparty/hook.sh </dev/null >/dev/null 2>&1 &
exit 0
