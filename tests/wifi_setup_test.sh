#!/bin/sh
# scripts/wifi-setup.sh ohne Gerät (curl nachgebildet): "continue" ist Erfolg (0); "reconnect" (der Einrichtungs-
# Zugangspunkt wechselt den Kanal, der Rechner muss sich neu verbinden und noch einmal senden) ist 3; alles andere 1.
# Nur beim Erfolg steht "continue" in der Ausgabe, und die Passphrase nie auf einer Befehlszeile.
#   sh tests/wifi_setup_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir "$T/bin"
cat > "$T/bin/curl" <<S
#!/bin/sh
echo "\$*" > "$T/args"; cat > "$T/body"
[ -e "$T/dead" ] && exit 28
cat "$T/answer"
S
chmod +x "$T/bin/curl"
printf 'geheim &+ wort\n' > "$T/pass"
w(){ printf '%s' "$1" > "$T/answer"; PATH="$T/bin:$PATH" AFTERPARTY_LANG=${2:-en} "$ROOT/scripts/wifi-setup.sh" "Mein Netz" --pass-file "$T/pass" > "$T/out" 2>&1 </dev/null; rc=$?; }
w continue
check "continue: Erfolg" '[ $rc = 0 ] && grep -q "joins your Wi-Fi" "$T/out"'
check "Passphrase nur über stdin, kodiert" '[ "$(cat "$T/body")" = "Passphrase=geheim%20%26%2B%20wort" ] && ! grep -q geheim "$T/args"'
w reconnect
check "reconnect: 3, neu verbinden und wiederholen" '[ $rc = 3 ] && grep -q "HK Invoke" "$T/out" && grep -q "again" "$T/out" && ! grep -q continue "$T/out"'
w reconnect de
check "reconnect auf Deutsch" '[ $rc = 3 ] && grep -q "noch einmal" "$T/out" && ! grep -q continue "$T/out"'
w ""
check "leere Antwort: Fehler" '[ $rc = 1 ] && ! grep -q continue "$T/out"'
w "<html>error</html>"
check "unbekannte Antwort: Fehler, Antwort gezeigt" '[ $rc = 1 ] && grep -q "html" "$T/out" && ! grep -q continue "$T/out"'
touch "$T/dead"; w continue
check "keine Verbindung: Fehler mit Hinweis" '[ $rc = 1 ] && grep -q "HK Invoke" "$T/out"'
exit $fail
