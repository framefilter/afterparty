#!/bin/sh
# scripts/verify-install.sh ohne Gerät (ssh nachgebildet). Bluetooth: mit BLUETOOTH_PAIRING="button" (Standard) ist
# der Lautsprecher erst nach dem Knopfdruck sichtbar, das ist kein Fehler; bei "always" schon. Ausgeschaltet: nichts prüfen.
#   sh tests/verify_install_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p "$T/bin"; : > "$T/id.pub"
cat > "$T/bin/ssh" <<S
#!/bin/sh
for a; do last=\$a; done
[ "\$last" != "ps -e -o args=" ] || echo x >> "$T/asked"
[ ! -e "$T/dead" ] || [ "\$(wc -l < "$T/asked")" -lt 2 ] || exit 255
case \$last in
  *hciconfig*) cat "$T/hci" ;;
  "ps -e -o args=") cat "$T/ps" ;;
  *"iptables -S AFTERPARTY"*) cat "$T/chain" ;;
  *"for s in services"*) sh -c "\$(printf '%s' "\$last" | sed "s#/data/afterparty#$T#g")" ;;
  *BLUETOOTH_PAIRING*|*WEB_PORT*) sh -c "\$(printf '%s' "\$last" | sed "s#/data/afterparty/config#$T/config#g")" ;;
esac
exit 0
S
# timeout prüft nur Ports: 5555 und 8080 sind zu, der Rest offen
printf '#!/bin/sh\ncase "$*" in */5555*|*/8080*) exit 1 ;; esac\nexit 0\n' > "$T/bin/timeout"; : > "$T/ps"; : > "$T/chain"; mkdir "$T/services"; chmod +x "$T/bin/"*
v(){ PATH="$T/bin:$PATH" AFTERPARTY_LANG=en "$ROOT/scripts/verify-install.sh" --ip "${AT:-192.168.1.50}" --key "$T/id.pub" > "$T/out" 2>&1 </dev/null; }
hidden='UP RUNNING PSCAN'; open='UP RUNNING PSCAN ISCAN'
echo "$hidden" > "$T/hci"
: > "$T/config"; v
check "web page: port 80 without a setting" 'grep -q "OK.*port 80/tcp" "$T/out"'
echo 'WEB_PORT="8081"' > "$T/config"; v
check "web page: its own port from the settings" 'grep -q "port 8081/tcp" "$T/out" && ! grep -q "port 80/tcp" "$T/out"'
: > "$T/config"; v
check "Vorgabe: unsichtbar ist in Ordnung" '! grep -q "MISSING.*Bluetooth" "$T/out" && grep -q "Bluetooth button" "$T/out"'
echo 'BLUETOOTH_PAIRING="button"' > "$T/config"; v
check "button: unsichtbar ist in Ordnung" '! grep -q "MISSING.*Bluetooth" "$T/out" && grep -q "Bluetooth button" "$T/out"'
echo 'BLUETOOTH_PAIRING="always"' > "$T/config"; v
check "always: unsichtbar ist ein Fehler" 'grep -q "MISSING.*Bluetooth not visible" "$T/out"'
echo "$open" > "$T/hci"; v
check "always: sichtbar" '! grep -q "MISSING.*Bluetooth" "$T/out" && grep -q "Bluetooth visible" "$T/out"'
echo DOWN > "$T/hci"; echo 'BLUETOOTH_PAIRING="button"' > "$T/config"; v
check "Adapter aus: Fehler" 'grep -q "MISSING.*hci0 is not up" "$T/out"'
echo 'SERVICE_BLUETOOTH="off"' > "$T/config"; v
check "Bluetooth ausgeschaltet: kein Fehler" '! grep -q "MISSING.*Bluetooth" "$T/out" && grep -q "Bluetooth switched off" "$T/out"'
# Dienst mit zwei möglichen Programmen (# requires: a|b): jedes zählt; Ports nur aus RETURN-Regeln für das Heimnetz
printf '#!/bin/sh\n# group: sendspin\n# process: sendspin-cli\n# requires: sendspin-cli|sendspin-alt\n# default: on\n' > "$T/services/sendspin.sh"
chmod +x "$T/services/sendspin.sh"; : > "$T/config"
echo '/data/afterparty/bin/sendspin-alt' > "$T/ps"; v
check "Sendspin: der andere Player zählt auch" '! grep -q "MISSING.*sendspin" "$T/out" && grep -q "OK.*sendspin" "$T/out"'
echo 'afterpartyd -find-sendspin' > "$T/ps"; v
check "Sendspin: still looking for Music Assistant is not an error" '! grep -q "MISSING.*sendspin" "$T/out" && grep -q "once Music Assistant is found" "$T/out"'
printf '#!/bin/sh\n# group: tidal\n# process: tidal_connect_a\n# default: on\n' > "$T/services/tidal.sh"; chmod +x "$T/services/tidal.sh"
echo '/data/afterparty/tidal/bin/tidal_connect_application --x' > "$T/ps"; v; rm "$T/services/tidal.sh"
check "a name cut to 15 letters is found" 'grep -q "OK.*process tidal_connect_a" "$T/out"'
echo '/bin/sh /data/afterparty/bin/alsa-quiet -a sendspin-cli' > "$T/ps"; v
check "Sendspin: only named by another program is not running" 'grep -q "MISSING.*sendspin" "$T/out"'
echo 'sh /data/afterparty/services/sendspin.sh online' > "$T/ps"; v
check "Sendspin: the one-time wait after an update is not an error" '! grep -q "MISSING.*sendspin" "$T/out" && grep -q "4 minutes later" "$T/out"'
: > "$T/ps"; v
check "Sendspin: keiner läuft, Fehler" 'grep -q "MISSING.*sendspin" "$T/out"'
cat > "$T/chain" <<S
-A AFTERPARTY -p tcp -m tcp --dport 5555 -j DROP
-A AFTERPARTY -p tcp -m tcp --dport 22 -j RETURN
-A AFTERPARTY -i p2p0 -p tcp -m tcp --dport 5555 -j RETURN
-A AFTERPARTY -s 10.0.0.5/32 -p tcp -m tcp --dport 5555 -j RETURN
-A AFTERPARTY -p tcp -m tcp --dport 4070 -j RETURN
-A AFTERPARTY -p tcp -m tcp --dport 8080 -j RETURN
S
v
check "gesperrte Ports sind kein Fehler" '! grep -q "5555/tcp" "$T/out" && grep -q "OK.*4070/tcp" "$T/out"'
check "offener Port nicht erreichbar: Fehler" 'grep -q "MISSING.*8080/tcp" "$T/out"'
# im eigenen Einrichtungsnetz, noch ohne WLAN: was erst mit WLAN startet, ist kein Fehler; die Einrichtung über Bluetooth muss laufen
echo "$hidden" > "$T/hci"; echo 'WEB_UI="off"' > "$T/config"; AT=192.168.43.1
printf -- '-A AFTERPARTY -p tcp -m tcp --dport 22 -j RETURN\n-A AFTERPARTY -p tcp -m tcp --dport 8080 -j RETURN\n' > "$T/chain"
echo 'afterpartyd -ble-setup' > "$T/ps"; v
check "ohne WLAN: Dienste und Ports noch nicht verlangt" '! grep -qE "MISSING.*(sendspin|8080)" "$T/out" && grep -q "on the Wi-Fi" "$T/out" && grep -q "OK.*setup over Bluetooth" "$T/out"'
(sleep 1; echo 'afterpartyd -ble-setup' > "$T/ps") & : > "$T/ps"; BLE_PAUSE=1 v; wait
check "no Wi-Fi: setup over Bluetooth that starts late is waited for, and it says so" 'grep -q "OK.*setup over Bluetooth" "$T/out" && grep -q "waiting for the setup over Bluetooth" "$T/out"'
: > "$T/ps"; BLE_TRIES=1 BLE_PAUSE=0 v
check "no Wi-Fi: setup over Bluetooth missing is a note (experimental), not an error" 'grep -q -- "--.*setup over Bluetooth is not running" "$T/out" && ! grep -q "MISSING.*Bluetooth" "$T/out"'
: > "$T/asked"; touch "$T/dead"; BLE_TRIES=50 BLE_PAUSE=0 v; rc=$?; rm "$T/dead"
check "no Wi-Fi: connection lost while waiting: stops and says what to do" '[ $rc = 1 ] && grep -q "MISSING.*does not answer any more" "$T/out"'
AT=
exit $fail
