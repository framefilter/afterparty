#!/bin/sh
# scripts/verify-install.sh, Teil Bluetooth, ohne Gerät (ssh nachgebildet): mit BLUETOOTH_PAIRING="button" (Standard) ist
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
case \$last in
  *hciconfig*) cat "$T/hci" ;;
  *BLUETOOTH_PAIRING*) sh -c "\$(printf '%s' "\$last" | sed "s#/data/afterparty/config#$T/config#g")" ;;
esac
exit 0
S
printf '#!/bin/sh\nexit 0\n' > "$T/bin/timeout"; chmod +x "$T/bin/"*
v(){ PATH="$T/bin:$PATH" AFTERPARTY_LANG=en "$ROOT/scripts/verify-install.sh" --ip 192.168.1.50 --key "$T/id.pub" > "$T/out" 2>&1 </dev/null; }
hidden='UP RUNNING PSCAN'; open='UP RUNNING PSCAN ISCAN'
echo "$hidden" > "$T/hci"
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
exit $fail
