#!/bin/sh
# Erstinstallation mit install.sh, ohne Gerät: adb, ssh und curl sind nachgebildet und arbeiten auf einem
# Verzeichnisbaum als "Lautsprecher". Geprüft wird der ganze Ablauf (adb-Einstieg, SSH-Host-Schlüssel, Dateien,
# apply-update.sh, Web-Passwort, adb aus) und dass Einstellungen bei HTTPS nie über HTTP gehen.
# Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/first_install_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }
mkdir -p "$T/bin" "$T/pkg/bin"

# Paket: echtes boot.sh/hook.sh/apply-update.sh, nachgebildetes dropbear und afterpartyd
cp "$ROOT/targets/invoke/boot.sh" "$ROOT/targets/invoke/target.sh" "$ROOT/device/afterparty/hook.sh" \
   "$ROOT/device/afterparty/apply-update.sh" "$T/pkg/"
cat > "$T/pkg/dropbearmulti" <<'S'
#!/bin/sh
# dropbearkey -t T -f F legt F an; dropbearkey -y -f F zeigt den öffentlichen Schlüssel
case "$*" in
  "dropbearkey -y -f "*) echo "Public key portion is:"; echo "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestHostKey root@x" ;;
  "dropbearkey -t "*) eval "f=\${$#}"; echo geheim > "$f" ;;
esac
S
# afterpartyd: -web-tls vom echten Programm (derselbe config-Leser wie auf dem Gerät), der Rest nachgebildet
(cd "$ROOT/src/afterpartyd" && go build -o "$T/lfd-real" .) || { echo "FEHLER Bau"; exit 1; }
cat > "$T/pkg/bin/afterpartyd" <<S
#!/bin/sh
[ "\$1" = -web-tls ] && exec "$T/lfd-real" -web-tls
[ "\$1" = -set-password ] && { cat > /dev/null; echo set-password >> "\$LF_CALLS"; }
exit 0
S
chmod +x "$T/pkg/dropbearmulti" "$T/pkg/bin/afterpartyd"
echo v1.1.0 > "$T/pkg/VERSION"
P=$T/afterparty-v1.1.0-invoke.tar.gz
tar -C "$T/pkg" --owner=0 --group=0 -czf "$P" .
pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
relsign sign "$T/k" "$P" v1.1.0 invoke || { echo "FEHLER sign"; exit 1; }
printf '%s\n' "$pub" > "$T/upd.pub"
ssh-keygen -q -t ed25519 -N '' -f "$T/id" >/dev/null

# Lautsprecher: /data, /run, /etc als Verzeichnisse; map übersetzt Pfade in Befehlen
newdev(){
  rm -rf "$T/dev"; mkdir -p "$T/dev/data" "$T/dev/run" "$T/dev/etc"
  printf 'port=0\n' > "$T/dev/data/dnsmasq.conf"
  echo "Barracuda_rooted_libre-11.1842.0" > "$T/dev/etc/distro_version"
  : > "$T/calls"
}
cat > "$T/bin/map" <<S
#!/bin/sh
sed -e "s#\\(^\\|[^A-Za-z0-9_.]\\)/data/#\\1$T/dev/data/#g" -e "s#\\(^\\|[^A-Za-z0-9_.]\\)/run/#\\1$T/dev/run/#g" \\
    -e "s#/etc/distro_version#$T/dev/etc/distro_version#g" \\
    -e "s#sh $T/dev/data/afterparty/boot.sh init#echo boot-init >> $T/calls#g" \\
    -e "s#/bin/reboot#echo reboot >> $T/calls#g"
S
cat > "$T/bin/adb" <<S
#!/bin/sh
echo "adb \$*" >> "$T/calls"
[ "\$1" = connect ] && exit 0
shift 2
case \$1 in
  shell) shift; c=\$(printf '%s' "\$*" | "$T/bin/map")
         case \$c in id) echo "uid=0(root) gid=0(root)" ;; "df "*) echo "/dev/x 400000 100000 300000 25% /data" ;; *) LF_CALLS=$T/calls sh -c "\$c" ;; esac
         # adbd beendet am Ende der Sitzung alle ihre Prozesse, auch mit setsid: ein so gestarteter Hook lebt nicht weiter.
         # Erst ein Neustart (dnsmasq ruft boot.sh) bringt SSH, und nur mit target.sh (ssh_up)
         case \$* in *"/bin/reboot"*) [ -s "$T/dev/data/afterparty/target.sh" ] && touch "$T/dev/ssh-up" ;; esac ;;
  push) cp "\$2" "\$(printf '%s' "\$3" | "$T/bin/map")" ;;
esac
S
# ssh: erst nach dem Neustart über adb erreichbar; mit $T/ssh-flaky scheitert jede Abfrage der HTTPS-Art
cat > "$T/bin/ssh" <<S
#!/bin/sh
for a; do last=\$a; done
[ -e "$T/dev/ssh-up" ] || exit 255
# nach dem Neustart am Ende eine neue Adresse vom Router: an der alten antwortet niemand mehr
if [ -e "$T/dev/moved" ]; then
  case " \$* " in *" root@192.168.1.77 "*) ;; *) exit 255 ;; esac
  case " \$* " in *" HostKeyAlias=speaker "*) echo "probe \$*" >> "$T/calls" ;; esac
fi
case \$last in *-web-tls*) [ -e "$T/ssh-flaky" ] && exit 255 ;; esac
c=\$(printf '%s' "\$last" | "$T/bin/map")
echo "ssh \$c" >> "$T/calls"
# Neustart: der Lautsprecher geht aus, ohne die Verbindung zu schließen; ssh hängt dann minutenlang
case \$last in *"/bin/reboot"*) [ -e "$T/move" ] && touch "$T/dev/moved"; [ -e "$T/lose" ] && rm "$T/dev/ssh-up"; exec /bin/sleep 60 ;; esac
case \$c in "sh -s"*) s=\$("$T/bin/map"); exec env LF_CALLS=$T/calls AFTERPARTY_DIR=$T/dev/data/afterparty AFTERPARTY_RUN=$T/dev/run sh -c "\$c" sh-ssh <<EOS
\$s
EOS
;; esac
# Übertragung der Dateien: den tar-Strom aufheben (Besitzer und Rechte prüft der Test; als Nutzer entpackt er sie nicht)
case \$c in *"tar -xof -"*) cat > "$T/sent.tar"; exec env LF_CALLS=$T/calls AFTERPARTY_DIR=$T/dev/data/afterparty AFTERPARTY_RUN=$T/dev/run sh -c "\$c" < "$T/sent.tar" ;; esac
exec env LF_CALLS=$T/calls AFTERPARTY_DIR=$T/dev/data/afterparty AFTERPARTY_RUN=$T/dev/run sh -c "\$c"
S
# curl: schreibt die Adresse mit und, ob ein Schlüssel festgenagelt ist; antwortet 200
cat > "$T/bin/curl" <<S
#!/bin/sh
url="" pin=no out=""
while [ \$# -gt 0 ]; do case \$1 in
  --pinnedpubkey) pin=\$2; shift ;; -o) out=\$2; shift ;; -w|-c|-b|-H|-X|--data-binary) shift ;; http*) url=\$1 ;; esac; shift; done
echo "curl \$url pin=\$pin" >> "$T/calls"
case \$url in https://*:80/*) [ -e "$T/no80" ] && { printf 000; exit 7; } ;; esac
[ -n "\$out" ] && [ "\$out" != /dev/null ] && echo '{}' > "\$out"
printf 200
S
printf '#!/bin/sh\nexit 0\n' > "$T/bin/ping"
# Wartezeiten des Installers überspringen: die Nachbildungen antworten sofort oder nie
printf '#!/bin/sh\nexit 0\n' > "$T/bin/sleep"
# timeout: Verbindungsversuche der Prüfung (/dev/tcp) gehen nie ins echte Netz, dort antwortet niemand
cat > "$T/bin/timeout" <<'S'
#!/bin/sh
case "$*" in *"/dev/tcp/"*) exit 1 ;; esac
exec /usr/bin/timeout "$@"
S
for c in stop start; do printf '#!/bin/sh\necho "%s $*" >> "%s/calls"\n' $c "$T" > "$T/bin/$c"; done
chmod +x "$T/bin/"*
printf 'DEVICE_NAME="Testraum"\nDHCP_HOSTNAME="testraum"\nWEB_TLS="%s"\n' "" > "$T/config"
printf '{"timezone": {"tz": "Europe/Berlin"}}' > "$T/settings.json"
inst(){ PATH="$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_WEB_PASSWORD=geheim123 AFTERPARTY_KNOWN_HOSTS=$T/known \
  "$ROOT/install.sh" --solo --non-interactive --no-reboot --ip 192.168.1.50 --key "$T/id.pub" --package "$P" \
  --update-key "$T/upd.pub" --config "$T/config" --settings "$T/settings.json" "$@" > "$T/out" 2>&1; }

# 4: installiert, aber die Prüfung am Ende (verify-install.sh) findet auf dem nachgebildeten Gerät keine Dienste
newdev; inst; rc=$?
L=$T/dev/data/afterparty
check "Prüfung mit Fehlern: am Ende deutlich gesagt" 'tail -n 3 "$T/out" | grep -q "the check above found problems" && ! grep -q "^== Done" "$T/out"'
check "Erstinstallation läuft durch" '[ $rc = 4 ]'
check "über adb: Root-Shell, Firmware, Platz geprüft" 'grep -q "shell id" "$T/calls" && grep -q "distro_version" "$T/calls"'
check "Host-Schlüssel auf dem Gerät erzeugt und gemerkt" '[ -s "$L/host_ed25519" ] && grep -q "^192.168.1.50 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestHostKey" "$T/known"'
check "über adb: target.sh übertragen, dann Neustart statt Start des Hooks" 'p=$(grep -n "^adb .* push .*/data/afterparty/target.sh$" "$T/calls" | head -n 1 | cut -d: -f1); b=$(grep -n "^adb .* shell .*/bin/reboot" "$T/calls" | head -n 1 | cut -d: -f1); [ -n "$p" ] && [ -n "$b" ] && [ "$p" -lt "$b" ] && ! grep -q "^adb .*boot.sh init" "$T/calls"'
check "adb offen nur vom Neustart bis SSH geprüft ist, zu vor der Übertragung" 'n(){ grep -n "$1" "$T/calls" | head -n 1 | cut -d: -f1; }; m=$(n "^adb .*touch .*/adb-install"); b=$(n "^adb .*/bin/reboot"); d=$(n "^ssh touch .*/disable-adb"); x=$(n "^ssh .*tar -xof -"); [ "$m" -lt "$b" ] && [ "$b" -lt "$d" ] && [ "$d" -lt "$x" ] && [ ! -e "$L/adb-install" ]'
check "Autostart-Haken in dnsmasq.conf, Original gesichert" 'grep -q "^dhcp-script=.*/afterparty/boot.sh$" "$T/dev/data/dnsmasq.conf" && [ "$(cat "$L/dnsmasq.conf.orig")" = "port=0" ]'
check "eigener Schlüssel und Update-Schlüssel installiert" 'cmp -s "$T/id.pub" "$L/authorized_keys" && [ "$(stat -c %a "$L/authorized_keys")" = 600 ] && grep -qx "UPDATE_PUBKEY=\"$pub\"" "$L/config"'
check "Paket in Kraft, ohne Rückfall-Beobachtung" '[ "$(cat "$L/VERSION")" = v1.1.0 ] && [ -x "$L/bin/afterpartyd" ] && [ ! -e "$L/update-pending" ] && [ ! -e "$L/.stage" ]'
# Die Hook-Reparatur ersetzt fremde oder für andere schreibbare Dateien (oder legt sie beiseite, wenn sie nicht im
# Paket stehen, wie die gerätebezogene BlueZ-Konfiguration): eine frische Installation liefert keine davon
check "übertragene Dateien: root, root-Gruppe, BlueZ-Konfiguration 644" '[ -s "$T/sent.tar" ] && [ -z "$(tar -tvf "$T/sent.tar" --numeric-owner | awk "\$2 != \"0/0\"")" ] && tar -tvf "$T/sent.tar" | grep -q "^-rw-r--r-- .* \./bluez/etc/bluetooth/main.conf$" && grep -q "tar -xof -" "$T/calls"'
check "Web-Passwort gesetzt, adb danach aus" 'grep -qx set-password "$T/calls" && [ -e "$L/disable-adb" ]'
check "HTTPS aus: Einstellungen über HTTP" 'grep -q "^curl http://192.168.1.50:80/api/login pin=no" "$T/calls"'

# HTTPS an: Einstellungen nur mit dem Zertifikat des Geräts
newdev; sed -i 's/^WEB_TLS=.*/WEB_TLS="on"/' "$T/config"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout "$T/tls.key" -out "$T/tls.crt" -subj /CN=t -days 1 >/dev/null 2>&1
pin=$(openssl x509 -in "$T/tls.crt" -pubkey -noout | openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | base64)
mkdir -p "$L"; cp "$T/tls.crt" "$L/web-tls.crt"
inst; rc=$?
check "HTTPS an: Einstellungen über HTTPS am Port 80, Schlüssel des Geräts festgenagelt" '[ $rc = 4 ] && grep -q "^curl https://192.168.1.50:80/api/login pin=sha256//$pin" "$T/calls" && ! grep -q "^curl http:" "$T/calls"'
# Port 80 spricht kein HTTPS (älteres afterpartyd): 443 mit demselben Schlüssel
: > "$T/calls"; touch "$T/no80"; inst; rm -f "$T/no80"
check "HTTPS am Port 80 nicht da: 443, gleicher Schlüssel" 'grep -q "^curl https://192.168.1.50:443/api/login pin=sha256//$pin" "$T/calls" && ! grep -q "^curl https://192.168.1.50:80/api/login" "$T/calls" && ! grep -q "^curl http:" "$T/calls"'

# SSH antwortet bei der Abfrage der HTTPS-Art nicht (HTTPS aus): nicht als "aus" werten, nie HTTP ohne Antwort
newdev; sed -i 's/^WEB_TLS=.*/WEB_TLS=""/' "$T/config"; touch "$T/ssh-flaky"
AFTERPARTY_SETTINGS_TRIES=2 inst; rm -f "$T/ssh-flaky"
check "SSH ohne Antwort: keine Einstellungen über HTTP" '! grep -q "^curl http:" "$T/calls" && grep -q "settings not applied" "$T/out"'

# HTTPS in den Einstellungen gewünscht, auf dem Gerät aus: nie HTTP
newdev; sed -i 's/^WEB_TLS=.*/WEB_TLS=""/' "$T/config"
printf '{"https": {"mode": "on", "port": 443}}' > "$T/settings.json"
inst
check "HTTPS gewünscht, Gerät ohne: keine Einstellungen über HTTP" '! grep -q "^curl http:" "$T/calls" && grep -q "settings not applied" "$T/out"'
# Schreibweisen in der config: der Lautsprecher entscheidet (gleicher Leser wie der Dienst), nie HTTP, wenn
# irgendwo HTTPS steht; der Dienst selbst liest dieselbe Datei
for c in 'WEB_TLS=on' "WEB_TLS='on'" '  WEB_TLS="on"' 'WEB_TLS="on "' 'WEB_TLS=""\nWEB_TLS="on"' 'WEB_TLS="on"\nWEB_TLS=""'; do
  newdev; printf '{"timezone": {"tz": "Europe/Berlin"}}' > "$T/settings.json"
  printf "DEVICE_NAME=\"Testraum\"\nDHCP_HOSTNAME=\"testraum\"\n$c\n" > "$T/config"
  mkdir -p "$L"; cp "$T/tls.crt" "$L/web-tls.crt"
  AFTERPARTY_SETTINGS_TRIES=2 inst
  eff=$("$T/lfd-real" -config "$L/config" -web-tls | cut -d" " -f1); c=$(printf '%s' "$c" | sed 's#\\n# / #g')
  if [ "$eff" = off ]; then
    check "config $c (Dienst: aus): kein HTTP" '! grep -q "^curl http:" "$T/calls" && grep -q "settings not applied" "$T/out"'
  else
    check "config $c (Dienst: $eff): HTTPS festgenagelt" 'grep -q "^curl https://192.168.1.50:80/api/login pin=sha256//$pin" "$T/calls" && ! grep -q "^curl http:" "$T/calls"'
  fi
done
# älteres afterpartyd ohne -web-tls (Fehler): nicht als "aus" werten
newdev; printf 'DEVICE_NAME="Testraum"\nWEB_TLS=""\n' > "$T/config"
sed -i 's/^\[ "\$1" = -web-tls \].*/[ "$1" = -web-tls ] \&\& exit 2/' "$T/pkg/bin/afterpartyd"
tar -C "$T/pkg" --owner=0 --group=0 -czf "$P" . && relsign sign "$T/k" "$P" v1.1.0 invoke
AFTERPARTY_SETTINGS_TRIES=2 inst
check "-web-tls unbekannt: kein HTTP" '! grep -q "^curl http:" "$T/calls" && grep -q "settings not applied" "$T/out"'
# Neustart am Ende: die abgerissene Verbindung hält den Installer nicht auf
mkdir -p "$T/nosleep"
newdev; t0=$(date +%s)
PATH="$T/nosleep:$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_WEB_PASSWORD=geheim123 AFTERPARTY_KNOWN_HOSTS=$T/known \
  timeout 55 "$ROOT/install.sh" --solo --non-interactive --ip 192.168.1.50 --key "$T/id.pub" --package "$P" \
  --update-key "$T/upd.pub" --config "$T/config" > "$T/out" 2>&1; rc=$?
check "Neustart: ssh ohne Antwort hält nicht auf" '[ $rc = 4 ] && [ $(($(date +%s) - t0)) -lt 45 ] && grep -q "Step 13" "$T/out"'
# Neue Adresse nach dem Neustart: am Host-Schlüssel wiedergefunden, danach überall benutzt. timeout nachgebildet: im
# Netz antworten zwei Geräte auf Port 22, nur eines ist der Lautsprecher
cat > "$T/nosleep/timeout" <<S
#!/bin/sh
case "\$*" in *"/dev/tcp/"*) case "\$*" in *"/192.168.1.20/22"*|*"/192.168.1.77/22"*) exit 0 ;; esac; exit 1 ;; esac
[ "\$1" = 15 ] && { shift; exec /usr/bin/timeout 2 "\$@"; }
shift; exec "\$@"
S
chmod +x "$T/nosleep/timeout"
full(){ PATH="$T/nosleep:$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_KNOWN_HOSTS=$T/known AFTERPARTY_SCAN_AFTER=0 AFTERPARTY_WAIT_LIMIT=5 \
  "$ROOT/install.sh" --solo --non-interactive --ip 192.168.1.50 --key "$T/id.pub" --package "$P" --update-key "$T/upd.pub" --config "$T/config" > "$T/out" 2>&1; }
newdev; touch "$T/move"; full; rc=$?; rm -f "$T/move"
check "neue Adresse: gefunden, gemeldet und am Ende genannt" '[ $rc = 4 ] && grep -q "new address: 192.168.1.77" "$T/out" && grep -q "http://192.168.1.77/" "$T/out" && ! grep -q "http://192.168.1.50/" "$T/out"'
check "neue Adresse: nur mit dem geprüften Host-Schlüssel" 'grep "^probe" "$T/calls" | grep -q "StrictHostKeyChecking=yes" && ! grep "^probe" "$T/calls" | grep -qv "StrictHostKeyChecking=yes" && grep -q "^192.168.1.77 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestHostKey" "$T/known"'
check "erzeugtes Web-Passwort steht schon vor dem Neustart da" 'p=$(grep -n "Web interface password" "$T/out" | head -n 1 | cut -d: -f1); r=$(grep -n "Step 12" "$T/out" | cut -d: -f1); [ -n "$p" ] && [ "$p" -lt "$r" ]'
newdev; touch "$T/lose"; full; rc=$?; rm -f "$T/lose"
check "kommt nicht wieder: Grenze genannt, klares Ende, keine Prüfung an der alten Adresse" '[ $rc = 4 ] && grep -q "at most" "$T/out" && grep -q "did not come back" "$T/out" && ! grep -q "Step 13" "$T/out"'
# --ha: kein Web-Passwort, Seite aus. Ein Update mit --solo ändert nur diese Werte in der config auf dem Lautsprecher
quick(){ PATH="$T/nosleep:$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_KNOWN_HOSTS=$T/known "$ROOT/install.sh" --non-interactive --no-reboot \
  --ip 192.168.1.50 --key "$T/id.pub" --package "$P" --update-key "$T/upd.pub" "$@" > "$T/out" 2>&1; }
# SSH bleibt während der Installation an; mit Problemen am Ende auch danach (hier immer: die Nachbildung hat keine Dienste)
newdev; printf 'DEVICE_NAME="Testraum"\nSSH="off"\n' > "$T/config.ssh"; quick --ha --config "$T/config.ssh"
check "Datei mit SSH=off: während der Installation an, mit Problemen am Ende auch danach" 'grep -qx "SSH=\"on\"" "$L/config" && ! grep -q "SSH=\"off\"" "$L/config" && ! grep -q "SSH goes off" "$T/out"'
# Alles in Ordnung (Prüfung nachgebildet): als Letztes SSH aus, außer die eigene Datei sagt "on"
mkdir -p "$T/okroot"; for f in install.sh build.sh scripts device targets docs; do cp -a "$ROOT/$f" "$T/okroot/"; done; printf '#!/bin/sh\nexit 0\n' > "$T/okroot/scripts/verify-install.sh"
okquick(){ PATH="$T/nosleep:$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_KNOWN_HOSTS=$T/known "$T/okroot/install.sh" --non-interactive --no-reboot \
  --ip 192.168.1.50 --key "$T/id.pub" --package "$P" --update-key "$T/upd.pub" "$@" > "$T/out" 2>&1; }
newdev; okquick --ha; rc=$?
check "Erstinstallation in Ordnung: SSH als Letztes aus, und es steht da" '[ $rc = 0 ] && [ "$(grep "^SSH=" "$L/config")" = "SSH=\"off\"" ] && [ "$(stat -c %a "$L/config")" = 600 ] && grep -q "^WEB_UI=" "$L/config" && grep -q "SSH goes off" "$T/out" && ! grep -q "Log in: ssh" "$T/out"'
check "feste Zeile mit der Adresse, auch mit --ha" 'grep -qx "Speaker address: 192.168.1.50" "$T/out"'
check "nach der Erstinstallation keine Rückfall-Kopie, die alles löschte" '[ ! -e "$L/.prev" ] && [ ! -e "$L/first-install" ]'
AFTERPARTY_DIR=$L AFTERPARTY_RUN=$T/dev/run PATH="$T/bin:$PATH" sh "$L/apply-update.sh" rollback "reset button" >/dev/null 2>&1
check "Rückfall danach (Reset-Taste, Weboberfläche): löscht nichts" '[ -x "$L/bin/afterpartyd" ] && [ -s "$L/VERSION" ] && [ -x "$L/hook.sh" ] && [ -x "$L/dropbearmulti" ]'
# Erstinstallation abgebrochen, dann noch einmal (läuft als Update): SSH am Ende trotzdem aus
sed -i 's/^SSH=.*/SSH="on"/' "$L/config"; touch "$L/first-install"; okquick; rc=$?
check "fortgesetzte Erstinstallation: SSH am Ende aus" '[ $rc = 0 ] && [ "$(grep "^SSH=" "$L/config")" = "SSH=\"off\"" ] && [ ! -e "$L/first-install" ]'
printf 'DEVICE_NAME="Testraum"\nSSH="on"\n' > "$T/config.ssh"; touch "$L/first-install"; okquick --ha --config "$T/config.ssh"
check "fortgesetzt mit eigener Datei SSH=on: bleibt an" '[ "$(grep "^SSH=" "$L/config")" = "SSH=\"on\"" ] && [ ! -e "$L/first-install" ]'
sed -i 's/^SSH=.*/SSH="on"/' "$L/config"; okquick
check "gewöhnliches Update: SSH bleibt, wie es war" '[ "$(grep "^SSH=" "$L/config")" = "SSH=\"on\"" ]'
newdev; printf 'DEVICE_NAME="Testraum"\nSSH="on"\n' > "$T/config.ssh"; okquick --ha --config "$T/config.ssh"
check "eigene Datei mit SSH=on: bleibt an" '[ "$(grep "^SSH=" "$L/config")" = "SSH=\"on\"" ] && ! grep -q "SSH goes off" "$T/out" && grep -q "Log in: ssh" "$T/out"'
newdev; quick --ha; rc=$?
check "--ha: Seite aus, kein Web-Passwort gesetzt oder gezeigt" '[ $rc = 4 ] && grep -qx "WEB_UI=\"off\"" "$L/config" && ! grep -q set-password "$T/calls" && ! grep -q "Web interface password" "$T/out"'
check "--ha: die Prüfung hält die Seite nicht für einen Fehler" 'grep -q "web page switched off" "$T/out" && ! grep -q "port 80/tcp" "$T/out"'
sed -i 's/^DEVICE_NAME=.*/DEVICE_NAME="Eigener"/' "$L/config"; : > "$T/calls"
quick --solo; rc=$?
check "Update --solo: Wahl getauscht, der Rest bleibt, Rechte 600" '[ $rc = 4 ] && grep -qx "HOME_ASSISTANT=\"off\"" "$L/config" && grep -qx "WEB_UI=\"on\"" "$L/config" && [ "$(grep -c "^WEB_UI=" "$L/config")" = 1 ] && grep -qx "DEVICE_NAME=\"Eigener\"" "$L/config" && [ "$(stat -c %a "$L/config")" = 600 ]'
check "Update --solo ohne Passwort auf dem Lautsprecher: eines erzeugt und gezeigt" 'grep -qx set-password "$T/calls" && grep -q "Web interface password" "$T/out"'
[ "$fail" = 0 ] || { tail -30 "$T/out"; }
exit $fail
