#!/bin/sh
# Hook von Afterparty: läuft als root, startet keeper (src/keeper) und wartet auf dessen Ende. Gemeinsam für alle Zielgeräte; was nur ein Gerät braucht,
# steht in $D/target.sh (Quelle: targets/<ziel>/target.sh, siehe docs/TARGETS.md). Gestartet auf dem Invoke von
# boot.sh (dnsmasq-Haken).
#  - Firewall (Kette AFTERPARTY vor INPUT; FIREWALL="on|off" in config, Vorgabe je Ziel): SSH, mDNS, DHCP-Antworten,
#    ICMP, bestehende Verbindungen, die Weboberfläche, die Ports der EINGESCHALTETEN Dienste (Kopfzeile "# ports:" der
#    Dienstskripte), Regeln des Ziels (target_fw_rules), eigene Ports aus $D/ports.local ("tcp 1234" / "udp 5678") und
#    die von afterpartyd geschriebenen aus $D/ports.afterpartyd (Sprachassistent).
#    Ändert sich etwas (Dienst an/aus, ports.local), wird die Kette neu aufgebaut, offene Ports schließen sich wieder.
#  - Uhrzeit: sobald das Netz da ist (target_net) und dann alle 6 h einmal per NTP stellen (busybox ntpd -q, Server
#    NTP_SERVER), falls kein Zeitdienst läuft. Wecker hängen an der richtigen Uhr.
#  - Dienste: jedes ausführbare $D/services/<name>.sh (endet mit exec) wird gestartet, wenn seine Gruppe
#    eingeschaltet ist (Kopfzeile "# group:", Schalter SERVICE_<GRUPPE>="on|off" in config, Vorgabe "# default:")
#    und die Programme aus "# requires:" vorhanden sind (sonst Zustand "missing"; $D/bin liegt vorn im PATH; "a|b": eines).
#    Die Dienste erben AFTERPARTY_DIR, AFTERPARTY_RUN, AFTERPARTY_NAME (Gerätename, solange DEVICE_NAME fehlt),
#    WIFI_IFACE und ALSA_CONFIG ($D/asound-music.conf).
#    Stirbt ein Dienst kurz nach dem Start immer wieder, wartet der Hook zunehmend länger (30 s ... 30 min) und
#    meldet ihn als fehlerhaft; Zustand in $R/afterparty-svc-<name>.state ("Fehlschläge nächsterStart gestartet Neustarts").
#    Ein absichtliches Beenden (afterpartyd: Neustart-Knopf) kündigt $R/afterparty-svc-<name>.expected an und zählt nicht.
#  - Protokolle: $D/log/<name>.log und hook.log werden ab 1 MiB gekürzt (die letzten 256 KiB -> .1); das geht auch
#    bei laufenden Diensten, die Datei bleibt dieselbe.
#  - Update-Rückfall: Nach einem Update ($D/update-pending) beobachtet der Hook 10 Minuten lang die Dienste;
#    fällt einer wiederholt aus, stellt apply-update.sh den vorigen Stand wieder her. Erreicht der neue Hook seine
#    Schleife nie, nehmen apply-update.sh (confirm_start) oder nach Neustarts boot.sh das Update zurück. Die
#    Rücknahme-Kopie (.prev) bleibt nach bestandener Beobachtung.
#  - Hardware-Watchdog (WATCHDOG="on" in config, falls /dev/watchdog da ist): "afterpartyd -watchdog" setzt die Frist auf
#    60 s und füttert ihn nur, solange dieser Hook läuft (Lebenszeichen $R/afterparty-hook.alive je Durchlauf). Hängt das
#    System oder der Hook, startet das Gerät neu. Schutz vor einer Neustart-Schleife: Nach 3 Starts mit scharfem
#    Watchdog ohne 30 Minuten stabile Laufzeit bleibt er aus, bis das Gerät 30 Minuten gelaufen ist.
#  - Klänge: von afterpartyd ersetzte Klänge der Hersteller-Software (sounds/vendor.map: "<Original>\t<Datei>") per
#    Bind-Mount einhängen, beim Start vor target_init (das startet auf dem Invoke die Hersteller-Dienste neu).
# Zielgerät ($D/target.sh, optional): setzt TARGET_ID, TARGET_NAME, TARGET_FIREWALL, TARGET_IFACE, TARGET_DBUS
# (System-Bus der Dienste, wenn nicht der Standard) und kann definieren:
#   target_init      einmal beim Start          target_tick   beim Start und nach Änderungen
#   target_fw_rules  zusätzliche Firewall-Regeln target_net    Netz bereit? (DHCP-Name melden u. Ä.; alle 6 h)
#  - Härtung je Lautsprecher, aus, solange die config nichts sagt: Kernel-Einstellungen (HARDEN_SYSCTL="on") und Quellen
#    je Port (FIREWALL_FROM) mit Probezeit; "hook.sh --confirm-firewall" (aus einer NEUEN SSH-Sitzung) bestätigt.
#  - "hook.sh --firewall" setzt nur die Firewall (boot.sh beim Start, vor allem anderen).
#  - Alle Einstellungen löschen: unterbrach ein Stromausfall das Löschen ($D/erase-pending), macht afterpartyd beim
#    Start vor allen Diensten weiter (erase_resume; src/afterpartyd/erase_run.go).
# Notbremse: /data/afterparty/disable-hook anlegen -> Skript macht nichts.
D=${AFTERPARTY_DIR:-/data/afterparty}
R=${AFTERPARTY_RUN:-/run}   # Laufzeit-Dateien (Tests setzen beides um)
# --mend: the steps of mend() once (keeper runs it when something they look at has changed); --net: net() once
# --firewall: nur die Firewall setzen und enden (boot.sh, vor allem anderen beim Start)
MODE=run; case "${1:-}" in --confirm-firewall) MODE=confirm ;; --firewall) MODE=firewall ;; --mend) MODE=mend ;; --net) MODE=net ;; esac
log(){ echo "$(date '+%Y-%m-%d %H:%M:%S') $*" >> $D/hook.log; }
# rdv <Variable> <Datei>: erste Zeile einer kleinen Datei (PID, Zustand, Kernelwert) in die Variable, mit "read" -
# ohne Unterprozess. Ein gestartetes cat hing auf einem Lautsprecher minutenlang (Seitenfehler-Schleife im Kernel, CPU
# voll, kein Systemaufruf); Lesen ohne neuen Prozess umgeht das.
rdv(){ eval "$1="; { read -r "$1" < "$2"; } 2>/dev/null || :; }
# Watchdog ordentlich schließen (Notbremse): SIGTERM -> "V" -> kein Neustart
watchdog_stop(){
  f=$R/afterparty-watchdog.pid; p=
  [ -f $f ] && [ ! -L $f ] && [ -O $f ] && rdv p $f   # only our own: in /run any program could name another process
  case $p in ''|*[!0-9]*) ;; *) kill "$p" 2>/dev/null && log "Watchdog closed" ;; esac
  rm -f $R/afterparty-watchdog.pid
}
if [ $MODE = run ]; then
  # über eine neue Datei und Umbenennen: ein untergeschobener Verweis oder eine fremde Datei wird ersetzt, nie beschrieben
  pt=$(mktemp $R/.afterparty-hook.pid.XXXXXX) && echo $$ > "$pt" && chmod 644 "$pt" && mv -f "$pt" $R/afterparty-hook.pid
  [ -e $D/disable-hook ] && { watchdog_stop; log "disable-hook set – nothing to do"; exit 0; }   # else it restarts the speaker
  log "hook started (pid $$)"
fi

# Wert aus der Konfiguration (sh-Datei) lesen, ohne sie im Hook-Prozess zu laden
# Always as $(cfg NAME): that subshell keeps the settings out of the hook.
cfg(){ . $D/config 2>/dev/null; eval "printf '%s' \"\${$1:-}\""; }

# ---- Dienste: Kopfzeilen und Schalter ----
# svc_head <script>: "# <field>: ..." of the first 12 lines into h_group, h_default, h_requires, h_ports. No processes, here and
# below: this runs for every service every 30 s. Names with "_" or "h_", because services() needs its own $p, $s and $n.
svc_head(){
  h_group='' h_default='' h_requires='' h_ports='' _i=0
  while [ $_i -lt 12 ] && { read -r _l || [ -n "$_l" ]; }; do
    _i=$((_i + 1))
    _w=${_l#*:}; _w=${_w#"${_w%%[! ]*}"}
    case $_l in
      "# group:"*) h_group=${h_group:-$_w} ;; "# default:"*) h_default=${h_default:-$_w} ;;
      "# requires:"*) h_requires=${h_requires:-$_w} ;; "# ports:"*) h_ports=${h_ports:-$_w} ;;
    esac
  done < "$1"
}

# svc_on <Skript>: Gruppe eingeschaltet? SERVICE_<GRUPPE> in config, sonst Vorgabe; "core" immer.
_upper=" "   # known groups in capitals: " spotify=SPOTIFY upnp=UPNP "
svc_on(){
  svc_head "$1"; [ -n "$h_group" ] && [ "$h_group" != core ] || return 0
  case $_upper in *" $h_group="*) ;; *) _upper="$_upper$h_group=$(echo "$h_group" | tr 'a-z-' 'A-Z_') " ;; esac
  _w=${_upper#*" $h_group="}
  _v=$(cfg "SERVICE_${_w%% *}")
  [ -z "$_v" ] && [ "$h_group" = airplay ] && _v=$(cfg AIRPLAY)   # alter Schalter
  [ "${_v:-$h_default}" != off ]
}

# svc_ready <Skript>: alle Programme aus "# requires:" vorhanden ($D/bin zuerst, dann PATH)? "a|b": eines davon genügt.
svc_ready(){
  svc_head "$1"; _ifs=$IFS; IFS=', '; _ok=0
  for _q in $h_requires; do
    _ok=1; IFS='|'; for _a in $_q; do command -v "$_a" >/dev/null 2>&1 && { _ok=0; break; }; done
    [ $_ok = 0 ] || break
  done
  IFS=$_ifs; return $_ok
}

# ---- Firewall ----
# fw_rules: gewünschte Regeln (eine je Zeile, Argumente für iptables -A AFTERPARTY)
# Ports des Herstellers (TARGET_FW_CLOSE), die die Kette nicht öffnet, schon VOR der ESTABLISHED-Regel verwerfen: eine
# Verbindung, die beim Start vor der Kette aufging, bleibt sonst offen
fw_rules(){
  open=$(fw_open)
  case " $TARGET_FW_CLOSE " in *" 5555 "*) echo "-i lo -p tcp --dport 5555 -j DROP" ;; esac   # adb is a root shell, for programs on the speaker too
  echo "-i lo -j RETURN"
  for p in $TARGET_FW_CLOSE; do
    case $open in *"--dport $p -j RETURN"*) ;; *) echo "-p tcp --dport $p -j DROP" ;; esac
  done
  echo "-m state --state ESTABLISHED,RELATED -j RETURN"
  echo "$open"
  echo "-j DROP"
}

# ssh_on: SSH="off" heißt aus, auch wenn afterpartyd ausfällt: kein Zugang, den der Besitzer abgeschaltet hat, geht von
# selbst wieder auf. Ausnahme: die Erstinstallation, bis install.sh fertig ist (es arbeitet über SSH).
ssh_on(){ [ "$(cfg SSH)" != off ] || [ -e $D/adb-install ]; }

# fw_open: was die Kette erlaubt
fw_open(){
  if ssh_on; then echo "-p tcp --dport 22 -j RETURN"; fi
  echo "-p udp --dport 5353 -j RETURN"
  echo "-p udp --sport 67 --dport 68 -j RETURN"
  echo "-p icmp -j RETURN"
  target_fw_rules
  # WEB_UI="off": afterpartyd ohne Weboberfläche (kein Port), ihre Ports bleiben zu
  if [ "$(cfg WEB_UI)" != off ]; then
    echo "-p tcp --dport $(cfg WEB_PORT | grep -E '^[0-9]+$' || echo 80) -j RETURN"
    case "$(cfg WEB_TLS)" in on|acme) echo "-p tcp --dport $(cfg WEB_TLS_PORT | grep -E '^[0-9]+$' || echo 443) -j RETURN" ;; esac
  fi
  for s in $D/services/*.sh; do
    [ -x "$s" ] && svc_on "$s" && svc_ready "$s" || continue
    while [ -n "$h_ports" ]; do   # "tcp 8009, udp 1900"
      # shellcheck disable=SC2086
      set -- ${h_ports%%,*}; proto=${1:-}; port=${2:-}
      case $proto in tcp|udp) echo "-p $proto --dport $port -j RETURN" ;; esac
      case $h_ports in *,*) h_ports=${h_ports#*,} ;; *) h_ports='' ;; esac
    done
  done
  fw_ports ok | while read -r proto port; do echo "-p $proto --dport $port -j RETURN"; done
}

# fw_ports ok|bad: the lines of ports.local and ports.afterpartyd that open a port ("tcp 8080", "udp 7000:7010 note"), or
# those that start like one but are not valid. One bad line must not keep iptables from taking all the others: after a
# restart there is no older chain, and the speaker would stand without a firewall. Line ends of Windows editors are fine.
fw_ports(){
  for f in $D/ports.local $D/ports.afterpartyd; do
    [ -f $f ] && awk -v want="$1" '{ sub(/\r$/, "") }
      $1 == "tcp" || $1 == "udp" {
        n = split($2, p, ":"); from = p[1] + 0; to = p[n] == "" ? 65535 : p[n] + 0   # "7000:" and ":1024" are ranges too
        ok = $2 ~ /^([0-9]+(:[0-9]*)?|:[0-9]+)$/ && from <= to && to <= 65535
        port = from; if (n > 1) port = from ":" to   # numbers: iptables reads 08080 as octal. The awk on the speaker takes "from (" for a function
        if (ok && want == "ok") print $1, port
        if (!ok && want == "bad") print
      }' $f
  done
}

# fw_report: names the skipped lines once, and again when they change
fw_report(){
  own_dir $RL 700 || return 0
  bad=$(fw_ports bad)
  [ "$bad" != "$(cat $RL/fw-skipped 2>/dev/null)" ] || return 0
  echo "$bad" > $RL/fw-skipped
  [ -z "$bad" ] || log "ERROR: firewall: line without a valid port skipped: $(echo "$bad" | cut -c1-80 | tr '\n' ';')"
}

# ---- Firewall: Quellen je Port (FIREWALL_FROM) ----
# FIREWALL_FROM="22,80,443=10.0.0.0/24 6053=192.168.1.10": diese Ports nur von diesen Adressen (sonst für alle).
# Eine neue oder geänderte Angabe gilt erst 5 Minuten auf Probe: bestätigt sie niemand über eine NEUE SSH-Sitzung
# ("sh /data/afterparty/hook.sh --confirm-firewall"), nimmt der Hook sie zurück. Schutz vor dem Aussperren.
FW_TRIAL=${AFTERPARTY_FW_TRIAL:-300}
FW_OK=$D/firewall-from.confirmed
FW_TRY=$R/afterparty/fw-trial   # in $RL (nur root): in /run selbst könnte ihn jeder vorab anlegen

# fw_from_spec: gültige Angaben, eine je Zeile "<port> <adresse>"; Ungültiges fällt weg
fw_from_spec(){
  for e in $(cfg FIREWALL_FROM); do
    ports=${e%%=*}; srcs=${e#*=}
    [ "$ports" != "$e" ] || continue
    IFS=,   # this function always runs in a subshell of its own
    for p in $ports; do
      case $p in ''|*[!0-9]*) continue ;; esac
      for a in $srcs; do echo "$p $a"; done
    done
  done | grep -E '^[0-9]+ [0-9]{1,3}(\.[0-9]{1,3}){3}(/[0-9]{1,2})?$'
}

# fw_from_active: Angaben, die gerade gelten (bestätigt oder in der Probezeit); nach der Probezeit nichts
fw_from_active(){
  spec=$(fw_from_spec)
  [ -n "$spec" ] || { rm -f $FW_TRY; return 0; }
  if [ "$spec" = "$(cat $FW_OK 2>/dev/null)" ]; then rm -f $FW_TRY; echo "$spec"; return 0; fi

  now=$(uptime_s)
  own_dir $RL 700 || return 0
  if [ "$(sed 1d $FW_TRY 2>/dev/null)" != "$spec" ]; then
    printf '%s\n%s\n' "$now" "$spec" > $FW_TRY
    log "Firewall: source limits on trial for $FW_TRIAL s – confirm over a NEW SSH session: sh $D/hook.sh --confirm-firewall"
  fi
  t=$(head -n 1 $FW_TRY)
  [ "$t" = reverted ] && return 0
  if [ "$t" -gt "$now" ]; then t=$now; printf '%s\n%s\n' "$t" "$spec" > $FW_TRY; fi   # Uhrzeit aus einer älteren Fassung
  if [ $((now - t)) -lt "$FW_TRIAL" ]; then echo "$spec"; return 0; fi

  { echo reverted; echo "$spec"; } > $FW_TRY
  log "Firewall: source limits not confirmed within $FW_TRIAL s – reverted (open to all addresses again)"
}

# fw_restrict: Regeln "-p <proto> --dport <port> -j RETURN" der begrenzten Ports je Adresse mit "-s" ausgeben
fw_restrict(){
  spec=$(fw_from_active)
  while read -r r; do
    case $r in
      "-p tcp --dport "*" -j RETURN"|"-p udp --dport "*" -j RETURN") ;;
      *) echo "$r"; continue ;;
    esac
    n=${r#-p * --dport }; n=${n%% *}; pr=${r#-p }; pr=${pr%% *}
    # shellcheck disable=SC2086 # pairs "<port> <address>"
    set -- $spec; any=0
    while [ $# -ge 2 ]; do
      [ "$1" -eq "$n" ] 2>/dev/null && { any=1; echo "-p $pr -s $2 --dport $n -j RETURN"; }
      shift 2
    done
    [ $any = 1 ] || echo "$r"
  done
}

# fw_confirm (--confirm-firewall): Angaben in der Probezeit dauerhaft machen
fw_confirm(){
  spec=$(fw_from_spec)
  [ -n "$spec" ] || { echo "FIREWALL_FROM is empty: nothing to confirm"; return 1; }
  [ "$spec" = "$(cat $FW_OK 2>/dev/null)" ] && { echo "already confirmed"; return 0; }
  t=$(head -n 1 $FW_TRY 2>/dev/null)
  if [ -z "$t" ] || [ "$t" = reverted ] || [ "$(sed 1d $FW_TRY)" != "$spec" ]; then
    echo "no trial of this FIREWALL_FROM running (reverted or not started yet; restart: rm $FW_TRY)"; return 1
  fi
  echo "$spec" > $FW_OK || return 1
  log "Firewall: source limits confirmed"; echo confirmed
}

fw_on(){
  v=$(cfg FIREWALL); [ -n "$v" ] || v=$TARGET_FIREWALL
  [ "$v" = on ] && command -v iptables >/dev/null 2>&1
}

firewall(){
  if ! fw_on; then
    # ausgeschaltet: eine früher gesetzte Kette wieder entfernen
    [ -f $R/afterparty-fw.rules ] || return 0
    while iptables -D INPUT -j AFTERPARTY 2>/dev/null; do :; done
    iptables -F AFTERPARTY 2>/dev/null; iptables -X AFTERPARTY 2>/dev/null
    rm -f $R/afterparty-fw.rules; log "Firewall off"
    return 0
  fi
  fw_report
  want=$(fw_rules | fw_restrict | awk '!seen[$0]++')
  if iptables -C INPUT -j AFTERPARTY 2>/dev/null && [ "$want" = "$(cat $R/afterparty-fw.rules 2>/dev/null)" ]; then return 0; fi
  # neue Kette vollständig aufbauen, dann umhängen: es gibt keinen Moment ohne DROP am Ende
  iptables -N AFTERPARTY_NEW 2>/dev/null || iptables -F AFTERPARTY_NEW
  # eine unvollständige Kette (etwa ohne SSH, aber mit DROP am Ende) nie einhängen: alte Kette bleibt, neuer Versuch
  # im nächsten Durchlauf
  bad=
  while read -r r; do
    [ -n "$r" ] || continue
    # shellcheck disable=SC2086
    iptables -A AFTERPARTY_NEW $r 2>/dev/null || { bad=$r; break; }
  done <<EOF
$want
EOF
  if [ -n "$bad" ]; then
    iptables -F AFTERPARTY_NEW 2>/dev/null; iptables -X AFTERPARTY_NEW 2>/dev/null
    log "ERROR: firewall rule failed ($bad) – chain left as it was, retrying on the next pass"
    return 1
  fi
  if ! iptables -I INPUT 1 -j AFTERPARTY_NEW; then   # the old chain stays until the new one is really in place
    iptables -F AFTERPARTY_NEW 2>/dev/null; iptables -X AFTERPARTY_NEW 2>/dev/null
    log "ERROR: firewall chain could not be put in place – left as it was, retrying on the next pass"
    return 1
  fi
  while iptables -D INPUT -j AFTERPARTY 2>/dev/null; do :; done
  iptables -F AFTERPARTY 2>/dev/null; iptables -X AFTERPARTY 2>/dev/null
  iptables -E AFTERPARTY_NEW AFTERPARTY
  # Ketten der Versionen vor den Umbenennungen (Oktober und Dezember 2026) entfernen
  for c in INVOKE LEUCHTFEUER; do
    while iptables -D INPUT -j $c 2>/dev/null; do :; done
    iptables -F $c 2>/dev/null; iptables -X $c 2>/dev/null
  done
  echo "$want" > $R/afterparty-fw.rules
  log "Firewall set ($(echo "$want" | grep -c dport) ports)"
}

# ---- Startkette und Laufzeit-Dateien schützen (immer, unabhängig von HARDEN_SYSCTL) ----
# Die Hersteller-Firmware des Invoke setzt /data bei jedem Start auf 0777 (ohne Sticky-Bit): jeder Benutzer könnte dann
# dnsmasq.conf, $D oder die DNS-Kopien umbenennen und ersetzen, über die root den Hook startet. Deshalb in boot.sh und in
# jedem Durchlauf 1777 (dhcpcd legt als Benutzer dhcp weiter seine Dateien dort an) und Verweise in Sticky-Verzeichnissen
# nur für ihren Besitzer (protected_symlinks). Ziel-Angaben: TARGET_DATA_ROOT, TARGET_DATA_DIRS, TARGET_BOOT_CHAIN.
# Rechte nie über einen Pfad ändern, den ein anderer zwischen Prüfung und chmod austauschen könnte: erst hineinwechseln
# (cd -P), dann prüfen, wo man ist und wem es gehört, dann "chmod ." (wirkt auf genau das geprüfte Verzeichnis).
ME=$(id -u)
RL=$R/afterparty   # nur für root: Dateien, deren Inhalt der Hook vertraut (Sperre, Ersatzschlüssel, Meldungen)

# real_dir <pfad> <modus>: ist <pfad> ein echtes Verzeichnis (kein Verweis irgendwo im letzten Glied) des Hook-Benutzers,
# in einem Verzeichnis des Hook-Benutzers? Dann Modus setzen. Sonst 1, nichts geändert.
real_dir(){
  [ -L "$1" ] && return 1
  (
    cd -P "$(dirname "$1")" 2>/dev/null || exit 1
    name=${1%/}; name=${name##*/}; want=${PWD%/}/$name
    cd -P "./$name" 2>/dev/null && [ "$PWD" = "$want" ] || exit 1; mode=$2
    # shellcheck disable=SC2046
    set -- $(stat -c '%u %a' . ..)   # owner and mode, then the same of the parent
    [ $# = 4 ] && [ "$1" = "$ME" ] && [ "$3" = "$ME" ] || exit 1
    [ "$2" = "$mode" ] || chmod "$mode" .
  )
}

# quarantine <pfad>: Fremdes in ein neues, nur für root offenes Verzeichnis daneben legen (gleiches Dateisystem: nur
# umbenannt, nichts kopiert oder gefolgt)
quarantine(){
  q=$(mktemp -d "$(dirname "$1")/.afterparty-refused.XXXXXX") || return 1
  mv "$1" "$q/" && log "ERROR: $1 was not ours (symlink, file or foreign owner) – moved to $q"
}

# own_dir <pfad> <modus>: ein echtes Verzeichnis des Hook-Benutzers; Fremdes beiseite, dann neu
own_dir(){
  real_dir "$1" "$2" && return 0
  if [ -e "$1" ] || [ -L "$1" ]; then quarantine "$1" || return 1; fi
  mkdir -m "$2" "$1"
}

# run_guard: any program may write to $R. What another user puts there under our names (a lock, a folder, a pipe that never
# ends) goes aside before anything reads or writes it. The players' own folders are in afterparty-players (chain-copy), made
# here before any of them starts, so that none can take the name.
run_guard(){
  for f in "$R"/afterparty-*; do
    if [ -L "$f" ] || { [ -e "$f" ] && [ ! -O "$f" ]; }; then quarantine "$f"; fi
  done
  [ -d "$R/afterparty-players" ] || mkdir -m 711 "$R/afterparty-players"   # never moved away while players use it
}

# own_tree <verzeichnis> (echter Pfad unter $DR): Einträge, die nicht root gehören oder für andere schreibbar sind,
# werden nie übernommen. Eine Datei mit dem Inhalt aus der Prüfsummenliste des Pakets (lib/afterparty-manifest.sha256)
# wird durch eine eigene Kopie ersetzt (erst kopiert und geprüft, dann per mv an ihren Platz: nichts wird über den
# Pfad geändert, kein Verweis verfolgt); alles andere legt quarantine beiseite. Gearbeitet wird nur in Verzeichnissen,
# die cd -P als echt bestätigt und die root gehören; Rechte des Verzeichnisses selbst nur über "." nach cd -P.
# Ausgelassen: .prev (Rückfall), Stufen und schon Beiseitegelegtes.
MEG=$(id -g)
own_tree(){
  (
    cd -P "$1" 2>/dev/null && [ "$(pwd -P)" = "$1" ] || exit 0
    [ "$(stat -c %u .)" = "$ME" ] || exit 0
    case $(stat -c %A .) in ????????w?) exit 0 ;; ?????w????) chmod go-w . ;; esac
    for e in * .[!.]* ..?*; do
      [ -L "$e" ] && continue
      [ -e "$e" ] || continue
      case $e in .prev|.stage|.stage-web|.afterparty-refused.*|.lf-own.*) continue ;; esac
      own_entry "$1" "$e"
    done
  )
}

# own_entry <verzeichnis> <name> (im Verzeichnis, aus own_tree)
own_entry(){
  st=$(stat -c '%u %g %A %a %i' -- "$2") || return 0
  set -- "$1" "$2" $st
  if [ "$3" = "$ME" ] && [ "$4" = "$MEG" ]; then
    case $5 in ????????w?) ;; ?????w????) [ -d "$2" ] && { own_tree "$1/$2"; return 0; }; own_copy "$@"; return 0 ;; *)
      [ -d "$2" ] && own_tree "$1/$2"; return 0 ;; esac
  elif [ "$3" = "$ME" ]; then
    case $5 in ????????w?|?????w????) ;; *) [ -d "$2" ] && own_tree "$1/$2"; return 0 ;; esac
  fi
  # what an install over adb brings and no list names: kept, as an own copy
  case $3:$1/$2 in "$ME:$DR/config"|"$ME:$DR/ports.local"|"$ME:$DR/authorized_keys"|"$ME:$DR/dnsmasq.conf.orig") [ ! -f "$2" ] || { own_copy "$@"; return 0; } ;;
    "$ME:$DR/log") (cd -P "$1/$2" && [ "$(pwd -P)" = "$1/$2" ] && chmod 700 .); return 0 ;; esac
  # fremd oder für andere schreibbar: nur eine Datei mit dem Inhalt des Pakets wird ersetzt
  [ -f "$2" ] && own_copy "$@" manifest && return 0
  quarantine "$1/$2"
}

# manifest_entry <./pfad>: "<sha256> <modus>" aus der Prüfsummenliste des Pakets. Nur eine Liste, die root gehört und
# für niemanden sonst schreibbar ist, in einem per cd -P bestätigten lib/ von root; sonst gilt sie als nicht da.
manifest_entry(){
  (
    cd -P "$DR/lib" 2>/dev/null && [ "$(pwd -P)" = "$DR/lib" ] || exit 1
    f=afterparty-manifest.sha256
    for x in . $f; do
      [ ! -L $x ] && [ "$(stat -c %u $x)" = "$ME" ] || exit 1
      case $(stat -c %A $x) in ?????w????|????????w?) exit 1 ;; esac
    done
    [ -f $f ] && awk -v p="$1" '$3 == p { print $1, $2; exit }' $f
  )
}

# safe_mode <modus>: nur rwx für root, r-x für andere; nie setuid, setgid oder sticky
safe_mode(){ printf '%o' $(( 0$1 & 0755 )); }

# own_copy <verzeichnis> <name> <uid> <gid> <rechte> <modus> <inode> [manifest]: eigene Kopie an die Stelle der Datei;
# mit manifest nur, wenn die Kopie die Prüfsumme des Pakets hat, und mit den Rechten aus der Liste. Rechte nie mit
# setuid/setgid und nie für andere schreibbar. Scheitert (1), wenn etwas nicht passt.
own_copy(){
  want=""; mode=$6
  if [ "${8:-}" = manifest ]; then
    e=$(manifest_entry ".${1#"$DR"}/$2") && [ -n "$e" ] || return 1
    want=${e%% *}; mode=${e#* }
  fi
  t=.lf-own.$$
  rm -f "$t"
  (umask 077; cat -- "$2" > "$t") || { rm -f "$t"; return 1; }
  if [ -n "$want" ] && [ "$(sha256sum "$t" | cut -d' ' -f1)" != "$want" ]; then rm -f "$t"; return 1; fi
  chmod "$(safe_mode "$mode")" "$t" || { rm -f "$t"; return 1; }
  # zuletzt: noch dieselbe Datei (kein Verweis, gleiche Inode)? Dann per mv ersetzen
  if [ ! -L "$2" ] && [ "$(stat -c %i -- "$2" 2>/dev/null)" = "$7" ] && mv -f "$t" "$2"; then
    log "NOTE: $1/$2 (uid $3, $5) replaced by a copy owned by root, mode $(safe_mode "$mode")"
    return 0
  fi
  rm -f "$t"; return 1
}

# once <schlüssel> <meldung>: nur einmal je Gerätestart protokollieren
once(){
  own_dir $RL 700 || return 0
  grep -qxF "$1" $RL/logged 2>/dev/null && return 0
  echo "$1" >> $RL/logged; log "$2"
}

# data_sticky: zuerst die Wurzel (/data: ein Verweis des Herstellers, sein Ordner / gehört root), dann jedes
# Unterverzeichnis in der angegebenen Reihenfolge (Eltern vor Kindern); Fremdes kommt beiseite und wird neu angelegt
data_sticky(){
  [ -n "$TARGET_DATA_ROOT" ] || return 0
  top=$(cd -P "$TARGET_DATA_ROOT" 2>/dev/null && [ "$(stat -c %u .)" = "$ME" ] &&
    { [ "$(stat -c %a .)" = 1777 ] || chmod 1777 .; } && pwd -P) || return 0
  for d in $TARGET_DATA_DIRS; do
    p=$top/$d
    [ -e "$p" ] || [ -L "$p" ] || continue
    real_dir "$p" 1777 && continue
    quarantine "$p" && mkdir -m 1777 "$p"
  done
}

data_guard(){
  for k in "fs/protected_symlinks 1" "fs/protected_hardlinks 1" "kernel/kptr_restrict 2" "kernel/dmesg_restrict 1" "kernel/sysrq 0"; do
    f=$SYSCTL/${k% *}
    rdv v $f; [ -e $f ] && [ "$v" != "${k#* }" ] && echo "${k#* }" > $f 2>/dev/null
  done
  data_sticky
  own_dir $RL 700
  for f in $TARGET_BOOT_CHAIN; do
    if [ -L "$f" ]; then once "chain-link $f" "ERROR: boot chain: $f is a symlink"
    elif [ -e "$f" ] && [ "$(stat -c %u "$f")" != "$ME" ]; then once "chain-owner $f" "ERROR: boot chain: $f is not owned by root"
    fi
  done
  # $D gehört root und ist für niemanden sonst schreibbar (ältere install.sh entpackten mit der Nummer des
  # Installationsrechners): einmal je Start, außer während eines Updates
  # Only root gets into $D at all: an install over adb (umask 0) leaves it open to everybody.
  DR=$(cd -P $D 2>/dev/null && [ "$(stat -c %u .)" = "$ME" ] && { [ "$(stat -c %a .)" = 700 ] || chmod 700 .; } && pwd -P) || DR=
  if [ -n "$DR" ] && [ ! -e $RL/owners-checked ] && ! update_busy; then
    own_tree "$DR"
    : > $RL/owners-checked
  fi
  # liegengebliebene Kopien (etwa der config samt Passwort-Hash): melden, löschen entscheidet ein Mensch
  for f in $D/*.bak; do
    [ -e "$f" ] && once "bak $f" "NOTE: leftover copy $f (may hold secrets) – delete it if it is not needed"
  done
  return 0
}

# ---- Kernel-Einstellungen härten (HARDEN_SYSCTL="on"); Originale je Gerätestart in $R, "aus" stellt sie wieder her ----
SYSCTL=${AFTERPARTY_SYSCTL:-/proc/sys}
SYSCTL_ORIG=$RL/sysctl.orig   # nur root: der Hook schreibt die Werte daraus zurück

# sysctl_want: "<schlüssel> <wert>" je Zeile; nur was der Kernel hat, wird gesetzt
sysctl_want(){
  # keine ICMP-Umleitungen: gilt je Schnittstelle (ohne Weiterleitung reicht eine 1 in all ODER der Schnittstelle)
  for c in $SYSCTL/net/ipv4/conf/*; do
    for k in accept_redirects secure_redirects send_redirects; do echo "net/ipv4/conf/${c##*/}/$k 0"; done
  done
  printf '%s\n' "net/ipv4/icmp_echo_ignore_broadcasts 1" "net/ipv4/icmp_ignore_bogus_error_responses 1"
  # Kernel ohne die TCP-Korrekturen: Abhilfen aus den Meldungen (CVE-2016-5696: Grenze 100, CVE-2019-11477/78: SACK aus)
  rdv v $SYSCTL/net/ipv4/tcp_challenge_ack_limit; [ "$v" = 100 ] && echo "net/ipv4/tcp_challenge_ack_limit 999999999"
  [ -e $SYSCTL/net/ipv4/tcp_sack ] && [ ! -e $SYSCTL/net/ipv4/tcp_min_snd_mss ] && echo "net/ipv4/tcp_sack 0"
  return 0
}

harden(){
  own_dir $RL 700 || return 0
  if [ "$(cfg HARDEN_SYSCTL)" != on ]; then
    [ -f $SYSCTL_ORIG ] || return 0
    # what data_guard sets stays, whatever an older version noted here; only names below /proc/sys
    while read -r k v; do
      case $k in fs/*|kernel/*|*..*|/*|"") continue ;; esac
      echo "$v" > "$SYSCTL/$k" 2>/dev/null
    done < $SYSCTL_ORIG
    rm -f $SYSCTL_ORIG; log "Kernel settings restored"
    return 0
  fi
  sysctl_want | while read -r k v; do
    cur=""; [ -r "$SYSCTL/$k" ] || continue; rdv cur "$SYSCTL/$k"
    [ "$cur" = "$v" ] && continue
    grep -q "^$k " $SYSCTL_ORIG 2>/dev/null || echo "$k $cur" >> $SYSCTL_ORIG
    echo "$v" > "$SYSCTL/$k" 2>/dev/null && log "Kernel setting $k: $cur -> $v"
  done
}

# Uhr per NTP stellen (einmalig, im Hintergrund, höchstens 30 s); nicht, wenn das Gerät selbst einen Zeitdienst hat
time_sync(){
  # eigener Zeitdienst des Geräts (sntpd: Harman-Firmware des Invoke)
  pidof ntpd chronyd systemd-timesyncd sntpd >/dev/null 2>&1 && return 0
  busybox ntpd --help >/dev/null 2>&1 || { [ -e $R/afterparty-ntp.none ] || { log "no busybox ntpd: clock is not set"; touch $R/afterparty-ntp.none; }; return 0; }
  s=$(cfg NTP_SERVER); s=${s:-pool.ntp.org}
  (
    busybox ntpd -n -q -p "$s" >/dev/null 2>&1 & p=$!
    i=0; while kill -0 $p 2>/dev/null && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
    if kill -0 $p 2>/dev/null; then kill $p; log "NTP $s: no answer"
    elif wait $p; then date +%s > $R/afterparty-ntp.ok; log "Clock set by NTP ($s)"
    else log "NTP $s: error"; fi
  ) &
}

# ---- Protokolle kürzen (copytruncate: laufende Dienste schreiben mit O_APPEND einfach weiter) ----
logsize(){ ls -ln "$1" 2>/dev/null | awk '{print $5}'; }
rotate_logs(){
  for f in $D/log/*.log $D/hook.log; do
    [ -f "$f" ] || continue
    [ "$(logsize "$f")" -gt 1048576 ] 2>/dev/null || continue
    tail -c 262144 "$f" > "$f.1" && : > "$f"
    echo "$(date '+%Y-%m-%d %H:%M:%S') Log truncated, rest in $(basename "$f").1" >> "$f"
  done
}

# mend: everything back to how it should be: firewall, protected folders, SSH and Bluetooth as set, Harman's own ways in off,
# kernel settings, replaced sounds, watchdog, logs. At the start, then whenever keeper sees a change (src/keeper/watch.go: a
# step that looks at something new needs it added there). Fails if a retry is due soon.
mend(){
  [ -f $D/output.conf ] || : > $D/output.conf   # von asound-music.conf eingebunden (Ausgabe), darf nie fehlen
  run_guard
  phase data_guard; phase target_tick; phase harden
  phase firewall; fwrc=$?
  phase sounds_mount; phase watchdog_ctl; phase rotate_logs
  target_settled && [ $fwrc = 0 ]
}

# net: as soon as there is an address, then every 6 hours (keeper): name in the router, clock
net(){ phase target_net && phase time_sync; }

# ---- Services: started and watched by a program of their own that stays running (src/keeper) ----
# It ends with this script and leaves the services running. Its failures count like a service's, so update_watch goes back to
# the previous version. It ends by itself when it hangs.
kf=0   # ends in a row, each within 5 minutes of the start
keeper_start(){
  # removed first, so root never writes into something another program put there meanwhile
  rm -f $R/afterparty-svc-keeper.state $R/afterparty-keeper.pid
  echo "$kf 0 0 0" > $R/afterparty-svc-keeper.state; kstart=$(uptime_s)
  $D/bin/keeper </dev/null >>$D/hook.log 2>&1 &
  kpid=$!; echo $kpid > $R/afterparty-keeper.pid
}

sign_of_life(){ own_dir $RL 700 && uptime_s > $RL/hook.alive.new && run_guard && mv -f $RL/hook.alive.new $R/afterparty-hook.alive; }
# silent: no sign of life for over 2 minutes. Only a file of our own counts: in /run another program could claim one.
silent(){
  f=$R/afterparty-hook.alive; a=
  [ -f $f ] && [ ! -L $f ] && [ -O $f ] && rdv a $f
  case $a in ''|*[!0-9]*) a=$kstart ;; esac
  [ $(($(uptime_s) - a)) -gt 120 ]
}

# keeper_wait: until it ends. Nothing runs here meanwhile, except in the 10 minutes after an update: then this script, not
# keeper, judges the new version every 30 s, keeper included.
keeper_wait(){
  hung=
  while kill -0 $kpid 2>/dev/null; do
    if [ -f $D/update-pending ]; then
      [ $kf = 0 ] || [ $(($(uptime_s) - kstart)) -lt 300 ] || { kf=0; echo "0 0 0 0" > $R/afterparty-svc-keeper.state; }
      run_guard
      if silent; then
        hung=1; log "keeper: no sign of life for over 2 minutes - stopping it"; kill -9 $kpid; break   # no wait: stuck in the kernel it would never end
      fi
      phase update_watch
      hook_sleep 30
    else wait $kpid 2>/dev/null; fi   # a signal (SIGUSR1) ends the wait too
  done
  [ -n "$hung" ] || [ $(($(uptime_s) - kstart)) -lt 300 ] || kf=0
  kf=$((kf + 1)); echo "$kf 0 0 0" > $R/afterparty-svc-keeper.state
  [ -e $D/disable-hook ] || log "keeper ended ($kf x), starting it again"
}

# update_busy: läuft gerade ein Update oder Rückfall (Sperre von apply-update.sh mit lebendem Prozess)?
update_busy(){
  l=$R/afterparty-update.lock; [ ! -L $l ] && [ -O $l ] || return 1   # another user's: no update
  rdv p $l/pid
  [ -n "$p" ] && kill -0 "$p" 2>/dev/null
}

# update_interrupted (beim Start): ein Ersetzen, das ein Stromausfall unterbrach, hinterließ update-applying und einen
# Mischstand aus alt und neu: den vorigen Stand zurücklegen
update_interrupted(){
  [ -f $D/update-applying ] && ! update_busy || return 0
  log "Update: replacing files was interrupted – restoring the previous version"
  [ -f $D/apply-update.sh ] && setsid sh $D/apply-update.sh rollback interrupted </dev/null >>$D/hook.log 2>&1 &
  return 0
}

# erase_resume (beim Start, vor den Diensten): ein unterbrochenes Löschen aller Einstellungen zu Ende bringen. Kehrt
# meist nicht zurück (Neustart); nach dem letzten Schritt räumt es nur den Merker weg. Protokoll in $R (hook.log
# wird dabei gelöscht).
erase_resume(){
  [ -f $D/erase-pending ] && [ -x $D/bin/afterpartyd ] || return 0
  $D/bin/afterpartyd -erase-resume </dev/null >>$R/afterparty-erase.log 2>&1
  return 0
}

# ---- Update beobachten: wiederholt ausfallende Dienste innerhalb von 10 Minuten -> vorigen Stand zurück ----
# Dieser Durchlauf beweist, dass der Hook seine Schleife erreicht: der Zähler von boot.sh beginnt von vorn.
update_watch(){
  [ ! -e $D/update-starts ] || rm -f $D/update-starts
  [ -f $D/update-pending ] || return 0
  update_busy && return 0
  # Beginn in Laufzeit seit dem Einschalten, je Update und Start neu: weder die Zeit ohne Strom noch ein Sprung der Uhr
  # zählen als "10 Minuten ohne Ausfall"
  id=$(head -n 1 $D/update-pending 2>/dev/null | tr -cd 0-9); id=${id:-0}; now=$(uptime_s); seen=; t=
  if own_dir $RL 700; then   # nur root: in /run selbst könnte jeder den Beginn vorgeben
    { read -r seen t < $RL/update.seen; } 2>/dev/null
    case $t in ''|*[!0-9]*) t=; seen= ;; esac
    if [ "$seen" != "$id" ] || [ "$t" -gt "$now" ]; then t=$now; echo "$id $t" > $RL/update.seen; fi
  else t=$now; fi   # ohne sicheren Ort nie bestätigen; der Rückfall unten geht weiter
  leave=$(sed -n 2p $D/update-pending 2>/dev/null)   # down or off before the update (apply-update.sh): says nothing about it
  for sf in $R/afterparty-svc-*.state; do
    # only our own: in /run any program could claim a failure and so bring back an older version
    [ -f "$sf" ] && [ ! -L "$sf" ] && [ -O "$sf" ] || continue
    read -r fails _ < "$sf"
    n=${sf#$R/afterparty-svc-}; n=${n%.state}; case $leave in *" $n "*) continue ;; esac
    if [ "${fails:-0}" -ge 3 ]; then
      log "Update: service $n keeps failing after the update – restoring the previous version"
      [ -x $D/apply-update.sh ] && setsid sh $D/apply-update.sh rollback "$n" </dev/null >>$D/hook.log 2>&1 &
      return 0
    fi
  done
  if [ $((now - t)) -gt 600 ] && [ $kf = 0 ]; then   # keeper failed lately: wait how that goes on
    rm -f $D/update-pending; log "Update confirmed (10 minutes without failure)"
    : > $R/afterparty-watchdog.renew
    # Die Rücknahme-Kopie (.prev) bleibt: ein Fehler, der erst Tage später auffällt, lässt sich so noch zurücknehmen
    # (apply-update.sh rollback). Braucht das nächste Update den Platz, entfernt afterpartyd sie beim Auspacken.
  fi
}

# ---- Hardware-Watchdog ----
WDDEV=${AFTERPARTY_WATCHDOG_DEV:-/dev/watchdog}
uptime_s(){ rdv _up ${UPTIME_FILE:-/proc/uptime}; _up=${_up%% *}; echo "${_up%%.*}"; }

# ---- Dauer der Schritte: nur langsame (ab HOOK_SLOW_CS Hundertstelsekunden, Vorgabe 5 s) ins Protokoll ----
# Laufzeit aus /proc/uptime mit "read" (kein eigener Prozess je Messung); schnelle Durchläufe schreiben nichts.
UPTIME_FILE=${UPTIME_FILE:-/proc/uptime}
mono_cs(){ read -r _u _ < $UPTIME_FILE; _f=${_u#*.}; mono=$(( ${_u%.*} * 100 + 1$_f - 100 )); }
# ---- Wecken: afterpartyd schickt SIGUSR1 nach einer Änderung (Dienste, Ausgabe) ----
# Kommt das Signal mitten im Durchlauf, merkt sich der Hook das und lässt die nächste Pause aus (sonst ginge es
# verloren und der Abgleich käme erst nach bis zu 30 s); in der Pause beendet es sie.
hook_traps(){ trap 'wake=1' USR1; }
hook_sleep(){
  if [ "${wake:-0}" = 1 ]; then wake=0; return 0; fi
  sleep "${1:-30}" & sp=$!
  wait $sp 2>/dev/null; kill $sp 2>/dev/null
  wake=0
}
phase(){
  mono_cs; _t0=$mono
  "$@"; _rc=$?
  mono_cs; _d=$((mono - _t0))
  [ $_d -ge ${HOOK_SLOW_CS:-500} ] && log "Hook: $1 took $((_d / 100)).$((_d % 100 / 10)) s"
  return $_rc
}
watchdog_ctl(){
  pf=$R/afterparty-watchdog.pid
  rdv p $pf; running=0
  [ -n "$p" ] && kill -0 "$p" 2>/dev/null && running=1
  if [ "$(cfg WATCHDOG)" != on ] || [ ! -e "$WDDEV" ]; then
    if [ $running = 1 ]; then kill "$p"; log "Watchdog off"; fi
    rm -f $pf; return 0
  fi
  if [ $running = 1 ]; then
    # 30 Minuten stabil: Zähler der unruhigen Starts zurücksetzen
    rdv n $D/watchdog-unstable
    if [ "$(uptime_s)" -gt 1800 ] && [ "${n:-0}" != 0 ]; then echo 0 > $D/watchdog-unstable; n=0; fi
    # An update leaves the feeder alone (it guards the update too), so it still runs the old program. Once the update is
    # confirmed: close it properly and start the new one below. Not while the count of short starts is at its limit: it
    # would stay off then.
    [ -e $R/afterparty-watchdog.renew ] && [ "${n:-0}" -lt 3 ] 2>/dev/null || return 0
    rm -f $R/afterparty-watchdog.renew; kill "$p"; log "Watchdog: changing to the updated version"
    sleep 1; ! kill -0 "$p" 2>/dev/null || sleep 1
    ! kill -0 "$p" 2>/dev/null || return 0 # still busy: the next pass starts the new one
  fi
  rdv n $D/watchdog-unstable; n=${n:-0}
  case $n in ''|*[!0-9]*) n=0 ;; esac
  # Blocked, but running for 30 minutes by now (three short starts can also be someone unplugging it): arm again
  if [ "$n" -ge 3 ] && [ "$(uptime_s)" -gt 1800 ]; then
    n=0; rm -f $R/afterparty-watchdog.blocked $R/afterparty-watchdog.boot
    log "Watchdog: stable for 30 minutes, on again"
  fi
  if [ "$n" -ge 3 ]; then
    [ -e $R/afterparty-watchdog.blocked ] || { log "Watchdog: 3 starts without stable uptime - off until it has run for 30 minutes"; touch $R/afterparty-watchdog.blocked; }
    return 0
  fi
  [ -x $D/bin/afterpartyd ] || return 0
  # einmal je Gerätestart zählen (ein Neustart des Hooks oder ein Update zählt nicht)
  [ -e $R/afterparty-watchdog.boot ] || { echo $((n + 1)) > $D/watchdog-unstable; touch $R/afterparty-watchdog.boot; }
  mkdir -p $D/log
  setsid $D/bin/afterpartyd -watchdog "$R/afterparty-hook.alive" -watchdog-dev "$WDDEV" >>$D/log/watchdog.log 2>&1 </dev/null &
  echo $! > $pf
  log "Watchdog armed (pid $!)"
}

# ---- ersetzte Klänge der Hersteller-Software ----
sounds_mount(){
  m=$D/sounds/vendor.map
  [ -f "$m" ] || return 0
  tab=$(printf '\t')
  while IFS="$tab" read -r orig file; do
    [ -n "$orig" ] && [ -f "$D/sounds/$file" ] && [ -f "$orig" ] || continue
    pm=${PROC_MOUNTS:-/proc/mounts}
    grep -q " $orig " "$pm" && continue
    # ausgetauschte Ersatzdatei: eingehängt ist noch die alte (gelöschte), also abhängen und die neue einhängen
    if grep -qF " $orig\\040(deleted) " "$pm"; then umount "$orig" || { log "ERROR: sound $orig not unmounted"; continue; }; fi
    mount --bind "$D/sounds/$file" "$orig" && log "Sound $orig replaced" || log "ERROR: sound $orig not mounted"
  done < "$m"
}

# Leiser Start: Merker $D/quiet-boot (der Watchdog schreibt ihn, bevor er das Gerät neu starten lässt) -> Startklang
# und -animation 10 Minuten stumm (Zielgerät: target_quiet_on), Merker weg, damit der Start danach normal klingt
quiet_boot(){
  [ -e $D/quiet-boot ] || return 0
  rm -f $D/quiet-boot
  target_quiet_on 600 boot
  log "Quiet start (restart by the firmware): start sound and animation off for 10 minutes"
}

# ---- Zielgerät ----
TARGET_ID='' TARGET_NAME=Afterparty TARGET_FIREWALL=off TARGET_IFACE='' TARGET_DBUS=''
target_init(){ :; }
target_early(){ :; }
target_tick(){ :; }
target_settled(){ :; }
target_quiet_on(){ :; }
target_quiet_off(){ :; }
target_fw_rules(){ :; }
target_net(){ :; }
# shellcheck disable=SC1091
[ -f $D/target.sh ] && . $D/target.sh

# Umgebung der Dienste (und von afterpartyd)
iface=$(cfg WIFI_IFACE); [ -n "$iface" ] || iface=$TARGET_IFACE
[ -n "$iface" ] || iface=$(ip route 2>/dev/null | awk '/^default/{for(i=1;i<NF;i++) if($i=="dev"){print $(i+1); exit}}')
export AFTERPARTY_DIR=$D AFTERPARTY_RUN=$R AFTERPARTY_TARGET=$TARGET_ID AFTERPARTY_NAME="$TARGET_NAME" \
  WIFI_IFACE="${iface:-wlan0}" ALSA_CONFIG=$D/asound-music.conf PATH="$D/bin:$PATH"
[ -n "$TARGET_DBUS" ] && export DBUS_SYSTEM_BUS_ADDRESS="$TARGET_DBUS"

[ $MODE = confirm ] && { fw_confirm; exit $?; }
[ $MODE = mend ] && { [ -e $D/disable-hook ] || mend; exit $?; }
[ $MODE = net ] && { [ -e $D/disable-hook ] || net; exit $?; }
[ $MODE = firewall ] && { [ -e $D/disable-hook ] || { target_early; firewall; }; exit 0; }

# Nur beim Laden als Bibliothek (Tests: HOOK_LIB=1) hier aufhören
[ -n "${HOOK_LIB:-}" ] && return 0 2>/dev/null

run_guard
data_guard
update_interrupted
erase_resume
quiet_boot
sounds_mount
target_init
rm -f $R/afterparty-svc-keeper.state   # failures from before do not count against this version
hook_traps
while :; do
  [ -e $D/disable-hook ] && { watchdog_stop; log "disable-hook set – exiting"; exit 0; }
  mend
  sign_of_life   # from here on keeper writes it
  phase update_watch
  if [ -x $D/bin/keeper ]; then keeper_start; keeper_wait
  else once keeper-missing "ERROR: bin/keeper is missing, no services"; kf=3; echo "3 0 0 0" > $R/afterparty-svc-keeper.state; net; hook_sleep 30; fi
  [ $kf -lt 2 ] || hook_sleep 30   # it keeps ending: not in a tight circle
done
