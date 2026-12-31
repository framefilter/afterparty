# Zielgerät Harman Kardon Invoke (Marvell BG2CD, Android-init, Harman-Software "podium"). Vom Hook geladen
# (device/afterparty/hook.sh, Schnittstelle dort und in docs/TARGETS.md).
#  - eigenes dropbear (ed25519, nur Schlüssel, eigener Host-Schlüssel) statt des Original-sshd (dropbear 2016.72,
#    Host-Schlüssel auf allen Geräten gleich, -B: root OHNE Passwort); authorized_keys aus $D nach /home/root/.ssh (tmpfs
#    über dem ro-SquashFS). Der Original-sshd startet nie wieder: boot.sh hält ihn sofort an, sein Programm wird durch
#    eine Sperre ersetzt; startet das eigene nicht, versucht der Hook es mit einem frischen Host-Schlüssel.
#  - Bluetooth-Funk per rfkill gesperrt, solange SERVICE_BLUETOOTH="off" (sonst bliebe der Controller verbindbar)
#  - dnsmasq ohne root (DNSMASQ_USER, Vorgabe "shell"), ab seinem nächsten Start
#  - adbd (Port 5555, root ohne Anmeldung) aus, sobald $D/disable-adb existiert: schon in boot.sh, dann zuerst in
#    target_init und in jedem Durchlauf; nie wieder an, auch nicht, wenn das eigene dropbear ausfällt (Rettung dann
#    über ein Update aus der Weboberfläche, docs/INVOKE.md)
#  - IPv6 aus (Kernel ohne ip6tables)
#  - Firewall: zusätzlich die Einrichtungs-Ports am Setup-AP (p2p0)
#  - DHCP-Name aus DHCP_HOSTNAME (z. B. "invoke" -> invoke.lan im Router): das Libre-dhcpcd meldet "LibreSync-<nr>",
#    das der Router nicht einträgt. Deshalb nach dem Start und alle 6 h eine zusätzliche DHCP-Anfrage mit busybox
#    udhcpc (-s /bin/true: ändert nichts an der Schnittstelle, fragt nur dieselbe Adresse mit dem Namen an).
#  - Harman-Dienste kürzen: $D/podium.conf per Bind-Mount über /etc/podium/podium.conf, dann init-Dienst
#    "podium" (system-manager) einmal neu starten (ohne Cortana, Harman-Spotify, OTA, Absturzbericht-Upload)
#  - aktueller CA-Bestand per Bind-Mount
#  - Geräteschlüssel des Herstellers nur für root (0600-Kopie per Bind-Mount darüber)
#  - Harmans Zurücksetzen (/usr/sbin/factory-reset) gesperrt: es löschte ganz /data samt Afterparty (vendor_reset_off)
#  - init-Dienst "serviceport" aus (Schleife, die jede Sekunde ifconfig für einen Werks-Service-Port an eth0 startet,
#    den der Invoke im Betrieb nicht hat); SERVICEPORT="on" in der config lässt ihn an. Zurück bis zum Neustart:
#    "start serviceport"
# shellcheck shell=sh disable=SC2034
TARGET_ID=invoke
TARGET_NAME="HK Invoke"
TARGET_FIREWALL=on
# Players that read media from the network run as these users, not as root, unless the settings say otherwise (bin/player-user).
# Numbers nobody uses on the Invoke, one each, so that one player cannot touch another.
export AFTERPARTY_CAST_PLAYER_UID=10954 AFTERPARTY_MEDIA_UID=10951 AFTERPARTY_SENDSPIN_UID=10952 AFTERPARTY_UPNP_UID=10953
export AFTERPARTY_SPOTIFY_UID=10955 AFTERPARTY_AIRPLAY_UID=10956 AFTERPARTY_SNAPCAST_UID=10957
TARGET_IFACE=wlan0
# Dienste des Herstellers (adbd, LUCI, bonefish/WAMP): auch Verbindungen aus der Zeit vor der Kette beim Start trennen
TARGET_FW_CLOSE="5555 7777 9998 9999"
# System-Bus des Geräts: das ALSA-Plugin "bluealsa" (Ausgabe an Bluetooth-Lautsprecher) in den Audiodiensten findet bluealsa dort
TARGET_DBUS=unix:path=/run/dbus/system_bus_socket
PIDF=$R/afterparty-dropbear.pid
# /data: der Hersteller setzt diese Verzeichnisse bei jedem Start auf 0777; der Hook (und boot.sh) macht 1777 daraus.
# TARGET_DATA_DIRS liegen unter TARGET_DATA_ROOT, Eltern vor Kindern.
# Startkette: dnsmasq (als root) liest dnsmasq.conf und startet boot.sh aus $D; die Einträge müssen root gehören.
TARGET_DATA_ROOT=${AFTERPARTY_DATA_ROOT-/data}
TARGET_DATA_DIRS=${AFTERPARTY_DATA_DIRS-misc crash misc/bluedroid}
TARGET_BOOT_CHAIN=${AFTERPARTY_BOOT_CHAIN-/data/dnsmasq.conf /data/afterparty /data/afterparty-dns /data/misc/dns}

setup_home(){
  grep -q ' /home/root tmpfs ' /proc/mounts || mount -t tmpfs -o mode=700,size=1m tmpfs /home/root
  mkdir -p /home/root/.ssh && chmod 700 /home/root/.ssh
  cmp -s $D/authorized_keys /home/root/.ssh/authorized_keys || {
    cp $D/authorized_keys /home/root/.ssh/authorized_keys; chmod 600 /home/root/.ssh/authorized_keys
    log "authorized_keys updated"; }
}

# rdv <Variable> <Datei>: erste Zeile mit "read", ohne Unterprozess (wie in hook.sh; auch apply-update.sh lädt dieses Skript)
rdv(){ eval "$1="; { read -r "$1" < "$2"; } 2>/dev/null || :; }
ours_up(){ rdv p $PIDF; [ -n "$p" ] && kill -0 "$p" 2>/dev/null; }

ssh_up(){
  ours_up && return 0
  stop sshd; sleep 1
  $D/dropbearmulti dropbear -p 22 -r $D/host_ed25519 -r $D/host_ecdsa -P $PIDF 2>>$D/hook.log
  sleep 2
  if ours_up; then log "own dropbear running (pid $p)"; return 0; fi
  # Rückfall: dasselbe dropbear mit neuem Host-Schlüssel (der Client warnt dann), nie der Original-sshd
  k=$RL/fallback-ed25519
  [ -s $k ] || $D/dropbearmulti dropbearkey -t ed25519 -f $k >/dev/null 2>&1
  $D/dropbearmulti dropbear -p 22 -r $k -P $PIDF 2>>$D/hook.log
  sleep 2
  if ours_up; then log "ERROR: own dropbear did not start with its host keys – running with a new key $k"; return 1; fi
  log "ERROR: own dropbear does not start – no SSH, adbd stays off (retry on the next run)"
  return 1
}

# ssh_down (SSH="off"): jeden Prozess beenden, der als eigenes dropbear gestartet wurde (Dienst und offene Sitzungen, auch
# die eines früheren Dienstes). Nicht nach der PID-Datei: Sie kann veraltet sein und einen fremden Prozess nennen.
ssh_down(){
  stop sshd
  c=$(grep -l "^$D/dropbearmulti" /proc/[0-9]*/cmdline 2>/dev/null | cut -d/ -f3)
  # shellcheck disable=SC2086
  [ -z "$c" ] || { kill $c 2>/dev/null; log "SSH switched off"; }
  rm -f $PIDF
}

# Programm des Original-sshd durch eine Sperre ersetzen (Bind-Mount, bis zum Neustart): der init-Dienst startet nichts mehr
VENDOR_SSHD=${AFTERPARTY_VENDOR_SSHD:-/usr/sbin/dropbearmulti /usr/bin/dropbearmulti /system/usr/bin/dropbearmulti}
vendor_sshd_off(){
  own_dir $RL 700 || return 1
  stub=$RL/no-sshd
  [ -x $stub ] || { printf '#!/bin/sh\necho "vendor dropbear disabled by Afterparty" >&2\nexit 1\n' > $stub; chmod 755 $stub; }
  for b in $VENDOR_SSHD; do
    [ -f "$b" ] || continue
    grep -q " $b " /proc/mounts && continue
    mount --bind $stub "$b" && log "Vendor dropbear $b disabled"
  done
}

# Harmans Zurücksetzen abfangen. mcu-interface ruft /usr/sbin/factory-reset bei jedem kurzen Druck der Reset-Taste
# (nach dem Klang S_309), init als Dienst factory_reset; es löschte ganz /data (auch Afterparty und seinen Autostart)
# und startete in ein offenes StockRoot. Darüber liegt bis zum Neustart eine Sperre, die den kurzen Druck als Taste
# "reset" an afterpartyd gibt, und über dem Klang eine kurze Stille. Alle Einstellungen löscht nur afterpartyd
# (Reset-Taste lange halten oder Weboberfläche, src/afterpartyd/erase_*.go); bis der Hook läuft, gilt Harmans Weg.
VENDOR_RESET=${AFTERPARTY_VENDOR_RESET:-/usr/sbin/factory-reset}
VENDOR_RESET_SOUND=${AFTERPARTY_VENDOR_RESET_SOUND:-/usr/share/sounds/cortana/S_309_d_pinreset.wav}
vendor_reset_off(){
  own_dir $RL 700 || return 1
  stub=$RL/no-factory-reset
  # Fünfmal kurz in 10 s: zurück zur vorigen Version, auch wenn afterpartyd nicht mehr läuft
  body=$(printf '#!/bin/sh\n# Afterparty: replaces the vendor reset, which deleted Afterparty; a short press goes to afterpartyd,\n# five within 10 s go back to the previous version\n%s\n%s\n%s\nexit 0' \
    '[ "$1" = now ] && exit 0' \
    "$D/bin/afterpartyd -source-event button reset short </dev/null >/dev/null 2>&1 &" \
    "$D/bin/reset-press </dev/null >/dev/null 2>&1 &")
  if [ ! -x $stub ] || [ "$(cat $stub)" != "$body" ]; then
    printf '%s\n' "$body" > $stub.tmp && chmod 755 $stub.tmp && mv -f $stub.tmp $stub || return 1
  fi
  # 2: eingehängt ist noch eine ältere Fassung (Update ohne Neustart)
  bound "$VENDOR_RESET"
  case $? in
    2) rebind $stub "$VENDOR_RESET" ;;
    1) [ ! -f "$VENDOR_RESET" ] || { mount --bind $stub "$VENDOR_RESET" && log "Vendor reset $VENDOR_RESET replaced: a short press of the reset button goes to afterpartyd"; } ;;
  esac
  q=$RL/pinreset-quiet.wav
  [ -f "$VENDOR_RESET_SOUND" ] && ! bound "$VENDOR_RESET_SOUND" || return 0
  [ -s $q ] || { head -c 44 "$VENDOR_RESET_SOUND" > $q.tmp && head -c 4800 /dev/zero >> $q.tmp && mv -f $q.tmp $q; } || return 1
  mount --bind $q "$VENDOR_RESET_SOUND" && log "Vendor reset sound $VENDOR_RESET_SOUND silenced"
}

# Bluetooth-Funk (siehe oben): nur entsperren, was der Hook selbst gesperrt hat
RFKILL=${AFTERPARTY_RFKILL:-/sys/class/rfkill}
bt_radio(){
  want=0; [ "$(cfg SERVICE_BLUETOOTH)" = off ] && want=1
  for r in $RFKILL/rfkill*; do
    rdv v $r/type; [ "$v" = bluetooth ] || continue
    rdv v $r/soft; [ "$v" = $want ] && continue
    if [ $want = 1 ]; then
      echo 1 > $r/soft && touch $R/afterparty-bt-blocked && log "Bluetooth radio off (rfkill)"
    elif [ -e $R/afterparty-bt-blocked ]; then
      echo 0 > $r/soft && rm -f $R/afterparty-bt-blocked && log "Bluetooth radio on (rfkill)"
    fi
  done
}

ipv6_off(){
  for f in /proc/sys/net/ipv6/conf/*/disable_ipv6; do
    rdv v $f; [ "$v" = 1 ] || echo 1 > $f
  done
}

# mic_private: only root may record. The stock software opens every sound device to everybody, so a player that was taken
# over could listen, also while the microphone is muted. Playing needs only the other nodes. Who shares a running recording
# (dsnoop) opens the device once more, so this closes that way as well.
mic_private(){
  for f in ${AFTERPARTY_SND:-/dev/snd}/pcmC*D*c; do
    [ -c "$f" ] || [ -n "${AFTERPARTY_SND:-}" ] || continue
    [ "$(stat -c '%u %a' "$f" 2>/dev/null)" = "$(id -u) 600" ] || { chown "$(id -u):$(id -g)" "$f" && chmod 600 "$f"; } 2>/dev/null || log "ERROR: $f stays open to every program"
  done
}

# target_early: what cannot wait for the first round (boot.sh, right after the start)
target_early(){ ipv6_off; mic_private; }

adb_off(){
  [ -e $D/disable-adb ] || return 0
  # getprop braucht ANDROID_PROPERTY_WORKSPACE (fehlt hier), stop geht über den init-Socket
  pidof adbd >/dev/null 2>&1 && { stop adbd; sleep 1; log "adbd stopped"; }
}

dhcp_name(){
  n=$(cfg DHCP_HOSTNAME)
  [ -n "$n" ] || rdv n $D/hostname
  [ -n "$n" ] || return 0
  ip=$(ip -4 addr show wlan0 2>/dev/null | awk '/inet /{sub(/\/.*/,"",$2); print $2; exit}')
  [ -n "$ip" ] || return 1
  # -C: ohne Client-ID, wie das dhcpcd des Herstellers. Mit ihr (busybox: die MAC) hält mancher Router beide für zwei
  # Geräte, und der Lautsprecher bekommt nach dem nächsten Start eine andere Adresse.
  if busybox udhcpc -C -i wlan0 -f -q -n -t 4 -T 3 -r "$ip" -x hostname:"$n" -F "$n" -s /bin/true >/dev/null 2>&1; then
    log "DHCP name $n registered for $ip"; return 0
  fi
  log "DHCP name $n: no answer"; return 1
}

# bound <ziel>: per Bind-Mount eingehängt? 0 ja, 1 nein; 2: ja, aber die Quelle wurde seither ersetzt (in /proc/mounts
# "\040(deleted)"; der Hook legt fremde Dateien als eigene Kopie neu an). Dann neu einhängen: gleicher Inhalt, also
# ohne Neustart von podium.
MOUNTS=${AFTERPARTY_MOUNTS:-/proc/mounts}
bound(){
  grep -qF " $1 " $MOUNTS && return 0
  grep -qF " $1\\040(deleted) " $MOUNTS && return 2
  return 1
}
rebind(){ # <quelle> <ziel>
  if umount "$2" && mount --bind "$1" "$2"; then log "$2 mounted again (its source $1 was replaced)"
  else log "ERROR: $2 not mounted again (source replaced)"; fi
}

podium_trim(){
  [ -s $D/podium.conf ] || return 0
  bound /etc/podium/podium.conf; case $? in 0) return 0 ;; 2) rebind $D/podium.conf /etc/podium/podium.conf; return 0 ;; esac
  mount --bind $D/podium.conf /etc/podium/podium.conf || { log "ERROR: bind mount podium.conf"; return 1; }
  stop podium; sleep 3; start podium
  log "Harman services restarted with trimmed podium.conf"
}

# Aktueller CA-Bestand (der eingebaute ist von 2018 und kennt Let's Encrypt nicht): Musikdienste
# wie gmrender laden sonst https-Adressen (Navidrome u. a.) nicht. Quelle: tools/update-ca-bundle.sh
ca_bundle(){
  [ -s $D/ca-certificates.crt ] || return 0
  bound /etc/ssl/certs/ca-certificates.crt
  case $? in 0) return 0 ;; 2) rebind $D/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt; return 0 ;; esac
  mount --bind $D/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt || { log "ERROR: bind mount CA bundle"; return 1; }
  log "CA bundle from $D mounted"
}

# Geräteschlüssel des Herstellers (TLS der Geräte-Cloud): startup.sh setzt ihn bei jedem Start auf 0644, lesbar auch für
# Dienste ohne root (Medien, sendspin-cli, dnsmasq). Eine Kopie mit 0600 aus $RL (tmpfs, nur root) wird darübergelegt;
# der Flash bleibt unberührt. Seine Leser (startup.sh, certgen) laufen als root. Zurück bis zum Neustart: umount.
DEVICE_KEY=${AFTERPARTY_DEVICE_KEY-/factory_setting/lsc-device.key}
device_key_private(){
  [ -f "$DEVICE_KEY" ] && [ ! -L "$DEVICE_KEY" ] || return 0
  grep -q " $DEVICE_KEY " /proc/mounts && return 0
  own_dir $RL 700 || return 0
  k=$RL/device.key
  if (umask 077; cat "$DEVICE_KEY" > $k.tmp) && chmod 600 $k.tmp && mv -f $k.tmp $k && mount --bind $k "$DEVICE_KEY"; then
    log "Vendor device key readable by root only (0600 copy mounted over it)"
  else rm -f $k.tmp; log "ERROR: vendor device key not protected"; fi
}

target_fw_rules(){
  # Erstinstallation: install.sh legt vor dem ersten Neustart adb-install an und löscht es, sobald SSH geprüft läuft. Nur
  # so lange bleibt adb offen (wie bei StockRoot), nur im Heimnetz: kommt SSH nicht hoch, gäbe es sonst keinen Weg mehr
  # hinein. Ohne die Datei ist der Port zu.
  if [ -e $D/adb-install ] && [ ! -e $D/disable-adb ]; then
    echo "-i p2p0 -p tcp --dport 5555 -j DROP"
    echo "-i $TARGET_IFACE -p tcp --dport 5555 -j RETURN"
  fi
  echo "-i p2p0 -p tcp --dport 6053 -j DROP"  # Home Assistant: nie über den offenen Einrichtungs-Zugangspunkt
  for p in 443 12345 53; do echo "-i p2p0 -p tcp --dport $p -j RETURN"; done
  for p in 67 53 48301; do echo "-i p2p0 -p udp --dport $p -j RETURN"; done
  # die eigene Weboberfläche nie über den offenen Einrichtungs-Zugangspunkt (dort ist jeder in Reichweite); 443
  # braucht die Einrichtung des Herstellers selbst
  # die vom Hersteller selbst gebrauchten bleiben offen; afterpartyd weist dort jede Anfrage aus diesem Netz ab
  wp=$(cfg WEB_PORT | grep -E '^[0-9]+$' || echo 80)
  case "$(cfg WEB_TLS)" in on|acme) wp="$wp $(cfg WEB_TLS_PORT | grep -E '^[0-9]+$' || echo 443)" ;; esac
  for p in $wp; do
    case $p in 443|12345|53) ;; *) echo "-i p2p0 -p tcp --dport $p -j DROP" ;; esac
  done
}

# dnsmasq des Herstellers fragt den Router und 8.8.8.8. Für lokale Namen (z. B. nas.lan) antwortet 8.8.8.8 mit
# NXDOMAIN, und dnsmasq nimmt mitunter diese Antwort: der Name ist dann nur per IPv6 (oder gar nicht) auflösbar und
# Sendspin, UPnP-Server usw. sind unerreichbar. strict-order fragt die Server der Reihe nach (Router zuerst); gilt ab
# dem nächsten Start von dnsmasq. Die Deinstallation stellt dnsmasq.conf.orig wieder her.
dns_strict(){
  f=${AFTERPARTY_DNSMASQ:-/data/dnsmasq.conf}
  [ -f "$f" ] && ! grep -q '^strict-order' "$f" || return 0
  printf '\n# Afterparty: Nameserver der Reihe nach (Router zuerst), damit lokale Namen aufgelöst werden\nstrict-order\n' >> "$f" &&
    log "dnsmasq: strict-order added (takes effect at the next start)"
}

# dnsmasq ohne root (DNSMASQ_USER, Vorgabe "shell"; "root" = wie vom Hersteller): der DNS-Teil, der Antworten aus dem Netz auswertet, läuft dann als dieser Benutzer.
# Der Autostart-Haken (dhcp-script) bleibt root: dnsmasq startet ihn aus einem Hilfsprozess mit root-Rechten
# (dhcp-scriptuser, Vorgabe root). Die Nameserver- und Hosts-Datei des Herstellers sind nur für ihren Besitzer lesbar:
# der Hook hält lesbare Kopien in DNSQ_DIR aktuell. Nicht in $D: das ist nur für root zugänglich, und dnsmasq liest
# die Dateien nach dem Wechsel des Benutzers neu (Nameserver bei jeder Änderung, Hosts bei SIGHUP). Inhalt: Adressen
# der Nameserver und ein Hosts-Eintrag, nichts Geheimes.
DNSQ_SRC=${AFTERPARTY_DNSMASQ_SRC:-/data}
DNSQ_DIR=${AFTERPARTY_DNSMASQ_DIR:-/data/afterparty-dns}
DNSQ_OWNERS=${AFTERPARTY_DNS_OWNERS:-0 1013}   # root und dhcp (dhcpcd schreibt dnsmasq-resolv.conf)
dns_user(){
  f=${AFTERPARTY_DNSMASQ:-/data/dnsmasq.conf}
  [ -f "$f" ] || return 0
  u=$(cfg DNSMASQ_USER); u=${u:-shell}
  if [ "$u" = root ]; then
    grep -q "^resolv-file=$DNSQ_DIR/" "$f" || return 0
    o=$D/dnsmasq.conf.orig
    dns_set "$f" "$(dns_orig $o user root)" "$(dns_orig $o group root)" "$(dns_orig $o resolv-file /etc/dnsmasq-resolv.conf)" \
      "$(dns_orig $o addn-hosts /etc/dnsmasq-hosts)"
    return 0
  fi
  own_dir $DNSQ_DIR 755 || return 0
  for n in dnsmasq-resolv.conf dnsmasq-hosts; do
    [ -f $DNSQ_SRC/$n ] || continue
    dns_copy $n 3< $DNSQ_SRC/$n 2>/dev/null ||
      once "dns-src $n" "ERROR: dnsmasq: $DNSQ_SRC/$n refused (symlink, hard link or foreign owner)"
  done
  grep -qx "user=$u" "$f" && return 0
  dns_probe "$u" || return 0
  dns_set "$f" "$u" "$u" $DNSQ_DIR/dnsmasq-resolv.conf $DNSQ_DIR/dnsmasq-hosts
}

# dns_copy <name> (Quelle offen auf fd 3): nur eine echte Datei von root oder dhcp kopieren; ein Verweis (etwa auf einen
# Schlüssel in $D) würde sonst lesbar. Geprüft wird die tatsächlich geöffnete Datei, nicht der Pfad: sie muss dieselbe
# sein, die der Pfad selbst (ohne Verweis) nennt, mit nur einem Namen und einem erlaubten Besitzer.
dns_copy(){
  # shellcheck disable=SC2046
  set -- "$1" $(stat -L -c '%u %h %d:%i' /proc/self/fd/3) || return 1
  case " $DNSQ_OWNERS " in *" $2 "*) ;; *) return 1 ;; esac
  [ "$3" = 1 ] && [ "$4" = "$(stat -c %d:%i $DNSQ_SRC/$1)" ] || return 1
  cmp -s /proc/self/fd/3 $DNSQ_DIR/$1 && return 0
  cat <&3 > $DNSQ_DIR/$1.new && chmod 644 $DNSQ_DIR/$1.new && mv $DNSQ_DIR/$1.new $DNSQ_DIR/$1
}

# dns_probe <name>: kennt dnsmasq Benutzer und Gruppe? Die Namen kommen auf dem Invoke aus einer Android-Tabelle
# (z. B. "shell" = 2000), nicht aus /etc/passwd ("nobody" steht dort, ist aber unbekannt). Ein unbekannter Name hielte
# dnsmasq beim Start an und damit den Autostart: deshalb vorher ein kurzer Probelauf ohne DNS und DHCP.
dns_probe(){
  own_dir $RL 700 || return 1
  rdv v $RL/dns-probe.ok; [ "$v" = "$1" ] && return 0
  rdv v $RL/dns-probe.bad; [ "$v" = "$1" ] && return 1
  ${AFTERPARTY_DNSMASQ_BIN:-/usr/bin/dnsmasq} -k -C /dev/null --port=0 --user="$1" --group="$1" \
    --pid-file=$RL/dns-probe.pid >/dev/null 2>&1 &
  p=$!; sleep 1
  if kill -0 $p 2>/dev/null; then kill $p; echo "$1" > $RL/dns-probe.ok; return 0; fi
  log "ERROR: dnsmasq does not know user/group $1 – stays root"; echo "$1" > $RL/dns-probe.bad
  return 1
}

# dns_orig <orig-datei> <schlüssel> <vorgabe>: Wert aus der Original-Konfiguration des Herstellers
dns_orig(){ v=$(sed -n "s|^$2=||p" "$1" 2>/dev/null | head -n 1); echo "${v:-$3}"; }

# dns_set <datei> <user> <group> <resolv-file> <addn-hosts>: Zeilen ersetzen (nur vorhandene); wirkt ab dem nächsten Start
dns_set(){
  new=$(sed -e "s|^user=.*|user=$2|" -e "s|^group=.*|group=$3|" -e "s|^resolv-file=.*|resolv-file=$4|" \
    -e "s|^addn-hosts=.*|addn-hosts=$5|" "$1")
  [ "$new" = "$(cat "$1")" ] && return 0
  # Zwischendatei mit zufälligem Namen: eine feste neben dnsmasq.conf könnte vorher jemand anders angelegt haben
  t=$(mktemp "$1.XXXXXX") || return 1
  printf '%s\n' "$new" > "$t" && chmod 644 "$t" && mv "$t" "$1" && log "dnsmasq: runs as $2 from its next start"
}

# serviceport_off: Werks-Schleife des Herstellers anhalten (siehe oben)
serviceport_off(){
  [ "$(cfg SERVICEPORT)" = on ] && return 0
  stop serviceport && log "Vendor service port loop (serviceport) stopped"
}

target_init(){
  vendor_reset_off
  adb_off
  serviceport_off
  podium_trim
  ca_bundle
  device_key_private
  dns_strict
}

# ---- Leiser Start: Startklang und Startanimation der Hersteller-Software (audio-ui, "system booting") stumm ----
# Nach einem Neustart, den die Firmware selbst auslöst (Watchdog: Merker $D/quiet-boot, siehe hook.sh quiet_boot),
# und um einen Neustart von podium (Update) herum. Ein echtes Einschalten klingt wie immer. Klang: Stille gleicher Länge
# (der 44-Byte-Kopf bleibt), Animation: dunkle Bilder gleicher Länge (13 x RGB je Bild); in $R (tmpfs) erzeugt und
# per Bind-Mount darübergelegt, nach der Frist wieder ausgehängt.
QUIET_FILES=${QUIET_FILES:-/usr/share/sounds/podium/S_311_d_pluggedin.wav /usr/share/lights/L_311_d_pluggedin.bin}
QUIET_DIR=$R/afterparty-quiet
quiet_copy(){ # <Original> <Ziel>
  s=$(wc -c < "$1")
  case $1 in
    *.wav) [ "$(dd if="$1" bs=1 skip=36 count=4 2>/dev/null)" = data ] || return 1
           { head -c 44 "$1"; head -c $((s - 44)) /dev/zero; } > "$2" ;;
    *) head -c "$s" /dev/zero > "$2" ;;
  esac
}
# quiet_ours: a real folder of our own? In $R any program could have made it first, and root would write into it.
quiet_ours(){ [ -d $QUIET_DIR ] && [ ! -L $QUIET_DIR ] && [ -O $QUIET_DIR ]; }
target_quiet_on(){ # <Sekunden> [boot]
  if ! quiet_ours; then
    if [ -e $QUIET_DIR ] || [ -L $QUIET_DIR ]; then
      q=$(mktemp -d $R/.afterparty-refused.XXXXXX) && mv $QUIET_DIR "$q/" || return 1
    fi
    mkdir -m 755 $QUIET_DIR || return 1
  fi
  # Frist vor dem Einhängen: was danach scheitert, bleibt nicht ohne Frist eingehängt
  read -r u _ < "${UPTIME_FILE:-/proc/uptime}" || return 1
  echo $(( ${u%.*} + $1 )) > $QUIET_DIR/until || return 1
  # Für target_quiet_check: Startklänge, die logcat schon kennt (nach Reihenfolge, die Uhr läuft beim Start noch nicht);
  # boot: logcat zeigt nur diesen Start
  [ -f $QUIET_DIR/before ] || quiet_sounds > $QUIET_DIR/before
  [ "${2:-}" = boot ] && : > $QUIET_DIR/boot
  for f in $QUIET_FILES; do
    q=$QUIET_DIR/$(basename "$f")
    # $q.on: von hier eingehängt (in /proc/mounts steht nur der Einhängepunkt, ein eigener Klang kann darunter liegen)
    [ -f "$f" ] && [ ! -e "$q.on" ] || continue
    { [ -f "$q" ] || quiet_copy "$f" "$q"; } && mount --bind "$q" "$f" && : > "$q.on" || rm -f "$q"
  done
}
target_quiet_off(){
  for f in $QUIET_FILES; do
    q=$QUIET_DIR/$(basename "$f")
    [ -e "$q.on" ] && umount "$f" && rm -f "$q.on"
  done
  rm -f $QUIET_DIR/until $QUIET_DIR/before $QUIET_DIR/since $QUIET_DIR/boot $QUIET_DIR/checked
}
# Kontrolle aus logcat (audio-ui: "MSU, SOUND: S_311..."), einmal je leisem Start: neu seit dem Einhängen = still;
# beim Gerätestart schon vorher gespielt = verpasst (hörbar), steht dann im Protokoll
# Ohne Treffer kein Fehler: nach Stunden Laufzeit hält der logcat-Puffer oft keinen Startklang mehr (unter set -e in
# apply-update.sh hätte grep sonst den Neustart nach einem Update abgebrochen)
quiet_sounds(){ logcat -d -v time -s audio-ui 2>/dev/null | grep "MSU, SOUND: S_311" || :; }
target_quiet_check(){
  [ -f $QUIET_DIR/before ] && [ ! -e $QUIET_DIR/checked ] || return 0
  miss=""; [ -e $QUIET_DIR/boot ] && miss=$(head -n 1 $QUIET_DIR/before | cut -c1-14)
  # busybox grep: leere Musterdatei passt auf alles, daher ohne Muster alle Zeilen
  if [ -s $QUIET_DIR/before ]; then ok=$(quiet_sounds | grep -vxF -f $QUIET_DIR/before | head -n 1 | cut -c1-14)
  else ok=$(quiet_sounds | head -n 1 | cut -c1-14); fi
  [ -n "$miss" ] || [ -n "$ok" ] || return 0
  if [ -n "$miss" ]; then log "Quiet start missed: start sound played before the overlay ($miss)"
  else log "Quiet start: start sound played silenced ($ok)"; fi
  : > $QUIET_DIR/checked
}
target_quiet_tick(){
  quiet_ours || return 0
  [ -f $QUIET_DIR/until ] || return 0
  target_quiet_check
  read -r u _ < "${UPTIME_FILE:-/proc/uptime}"; read -r t < $QUIET_DIR/until
  [ "${u%.*}" -gt "${t:-0}" ] 2>/dev/null || return 0
  target_quiet_off; log "Quiet start over: start sound and animation back"
}

target_tick(){
  target_quiet_tick
  setup_home
  mic_private
  adb_off
  vendor_sshd_off
  vendor_reset_off
  # ohne ssh_on (älteres hook.sh nach einem Stromausfall mitten im Rückfall): es gilt die Einstellung
  if if command -v ssh_on >/dev/null; then ssh_on; else [ "$(cfg SSH)" != off ]; fi; then ssh_up; else ssh_down; fi
  ipv6_off
  bt_radio
  dns_user
}

# target_settled: is everything that closes a way in really in place, and SSH as set? If a step failed, nothing may change
# afterwards, so keeper would not notice: false makes it try again in 30 s.
target_settled(){
  if ssh_on; then ours_up || return 1
  else ! grep -q "^$D/dropbearmulti" /proc/[0-9]*/cmdline 2>/dev/null || return 1; fi
  [ ! -e $D/disable-adb ] || ! pidof adbd >/dev/null 2>&1 || return 1
  for b in $VENDOR_SSHD $VENDOR_RESET; do [ ! -f "$b" ] || bound "$b" || return 1; done
}

target_net(){ dhcp_name; }

# Update: podium.conf geändert (oder Rückfall)? Dann nach dem Neustart der Dienste "podium" neu starten.
# Aufruf von apply-update.sh; bei apply im Verzeichnis der Stufe.
PODIUM_FLAG=$R/afterparty-podium-changed

target_update_note(){
  c=0
  [ -f podium.conf ] && ! cmp -s podium.conf $D/podium.conf 2>/dev/null && c=1
  rm -f $PODIUM_FLAG   # never write into something another program put there
  echo $c > $PODIUM_FLAG
}

target_update_restart(){
  if grep -q ' /etc/podium/podium.conf ' "${PROC_MOUNTS:-/proc/mounts}" && rdv v $PODIUM_FLAG && [ "$v" = 1 ]; then
    # podium startet hörbar (Startklang, Ring): um den Neustart herum leise. Scheitert ein Schritt, geht es weiter
    # (schlimmstenfalls hörbar): danach startet apply-update.sh Hook und Dienste
    target_quiet_on 600 || log "Quiet restart failed: the stock software may be heard starting"
    stop podium || log "Stopping podium failed"
    sleep 3
    start podium || log "Starting podium failed"
  fi
  rm -f $PODIUM_FLAG
}
