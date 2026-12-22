#!/bin/sh
# Ende-zu-Ende-Test des Zielgeräts "generic" auf diesem Rechner (ohne root, ohne Soundkarte): Paket bauen
# (tools/build-generic.sh, scripts/assemble.sh --target generic), Hook starten wie die systemd-Unit, dann prüfen:
# afterpartyd läuft als generic ohne Erweiterungen, Dienste ohne Programm sind "missing", der lokale Bus
# (Lautstärke, die afterpartyd hier selbst führt) und die Weboberfläche antworten.
#   sh tests/generic_e2e.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d)
D=$T/lf R=$T/run PORT=${LF_TEST_PORT:-18431}
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
cleanup(){
  [ -n "${hp:-}" ] && kill "$hp" 2>/dev/null
  for pf in "$R"/afterparty-svc-*.pid; do [ -f "$pf" ] && kill "$(cat "$pf")" 2>/dev/null; done
  sleep 0.3; [ -n "${KEEP:-}" ] && echo "behalten: $T" && return; rm -rf "$T"
}
trap cleanup EXIT
arch=$(case $(uname -m) in x86_64) echo amd64 ;; aarch64) echo arm64 ;; *) echo armv7 ;; esac)
"$ROOT/tools/build-generic.sh" "$arch" >/dev/null || { echo "FEHLER Bau"; exit 1; }
"$ROOT/scripts/assemble.sh" "$D" --target generic --arch "$arch" --no-wake || { echo "FEHLER assemble"; exit 1; }
mkdir -p "$R"
sed -e "s|^WEB_PORT=.*|WEB_PORT=\"$PORT\"|" -e 's|^SERVICE_CAST=.*|SERVICE_CAST="off"|' -e 's|^DEVICE_NAME=.*|DEVICE_NAME="Testraum"|' \
  "$D/config.example" > "$D/config"
printf 'geheim123\n' | AFTERPARTY_DIR=$D "$D/bin/afterpartyd" -set-password -config "$D/config" >/dev/null
check "Passwort gesetzt (nur Hash)" 'grep -q "^WEB_PASSWORD_HASH=\"pbkdf2" "$D/config" && ! grep -q geheim123 "$D/config"'

AFTERPARTY_DIR=$D AFTERPARTY_RUN=$R setsid sh "$D/hook.sh" </dev/null >/dev/null 2>&1 &
hp=$!
web="http://127.0.0.1:$PORT"
i=0; while [ $i -lt 60 ] && ! curl -fs -o /dev/null "$web/login.html" 2>/dev/null; do sleep 0.5; i=$((i + 1)); done
check "Hook startet afterpartyd (Weboberfläche)" 'curl -fs -o /dev/null "$web/login.html"'
curl -fs -c "$T/jar" -H 'Content-Type: application/json' -d '{"password":"geheim123"}' "$web/api/login" >/dev/null
st=$(curl -fs -b "$T/jar" "$web/api/status")
j(){ printf '%s' "$st" | python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
check "Zielgerät generic, keine Erweiterungen" '[ "$(j "d[\"device\"][\"id\"], d[\"device\"][\"capabilities\"]")" = "generic []" ]'
check "Name aus der Konfiguration" '[ "$(j "d[\"name\"]")" = Testraum ]'
check "Hook gibt Umgebung weiter (Prozess unter $D)" 'grep -q "Bus on $R/afterparty-bus.sock" "$D/log/afterpartyd.log"'
check "Dienst ohne Programm: missing" '[ "$(cat "$R/afterparty-svc-librespot.mode" 2>/dev/null)" = missing ] && grep -q "librespot: program missing" "$D/hook.log"'
check "ausgeschaltete Dienste: off" '[ "$(cat "$R/afterparty-svc-castrecv.mode" 2>/dev/null)" = off ] && [ "$(cat "$R/afterparty-svc-bluetooth-2-agent.mode" 2>/dev/null)" = off ]'
bus(){ curl -fs --unix-socket "$R/afterparty-bus.sock" "$@"; }
check "Bus: Lautstärke bekannt" 'bus http://bus/state | grep -q "\"known\":true"'
bus -H 'Content-Type: application/json' -d '{"volume":55}' http://bus/volume >/dev/null
check "Bus: Lautstärke setzen" 'bus http://bus/state | grep -q "\"volume\":55"'
check "eigene Lautstärke gespeichert" 'grep -q "55" "$D/volume.json"'
check "Firewall standardmäßig aus" '[ ! -e "$R/afterparty-fw.rules" ]'
check "Tonkette hinter alsa.conf (ALSA_CONFIG_PATH)" '[ ! -f /usr/share/alsa/alsa.conf ] || tr "\0" "\n" < /proc/$(cat "$R/afterparty-svc-afterpartyd.pid")/environ | grep -q "^ALSA_CONFIG_PATH=/usr/share/alsa/alsa.conf:$D/asound-music.conf$"'
# Ausgabe: output.conf liegt da (leer), die API kennt die Wahl; die Tonkette folgt der Datei (echte alsa-lib, ohne Soundkarte:
# der Standard-Ausgang scheitert, eine Überschreibung mit "type null" in output.conf öffnet sich)
check "output.conf vom Hook angelegt (leer)" '[ -f "$D/output.conf" ] && ! grep -q "pcm.!" "$D/output.conf"'
api(){ curl -fs -b "$T/jar" -H 'Content-Type: application/json' "$@"; }
check "API: Ausgaben (Standard gewählt)" 'api "$web/api/outputs" | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if d[\"current\"]==\"default\" and d[\"outputs\"][0][\"id\"]==\"default\" else 1)"'
check "API: unbekannte Soundkarte abgelehnt" '! api -X PUT -d "{\"id\":\"card:42\"}" "$web/api/outputs" >/dev/null'
check "API: Bluetooth ohne Agent abgelehnt" '! api -d "{\"action\":\"scan\"}" "$web/api/outputs/bluetooth" >/dev/null'
if [ -f /usr/share/alsa/alsa.conf ] && python3 -c "import ctypes; ctypes.CDLL('libasound.so.2')" 2>/dev/null; then
  cat > "$T/alsaopen.py" <<'EOF_PY'
import ctypes, sys
a = ctypes.CDLL("libasound.so.2"); p = ctypes.c_void_p()
r = a.snd_pcm_open(ctypes.byref(p), sys.argv[1].encode(), 0, 0)
if r == 0: a.snd_pcm_close(p)
sys.exit(0 if r == 0 else 1)
EOF_PY
  export ALSA_CONFIG_PATH=/usr/share/alsa/alsa.conf:$D/asound-music.conf
  check "Tonkette: Standard-Ausgang ohne Soundkarte nicht offen" '! python3 "$T/alsaopen.py" afterparty_sink 2>/dev/null'
  echo 'pcm.!afterparty_sink { type null }' > "$D/output.conf"
  check "Tonkette: output.conf überschreibt die Ausgabe" 'python3 "$T/alsaopen.py" afterparty_sink 2>/dev/null'
  : > "$D/output.conf"
  unset ALSA_CONFIG_PATH
fi
# Einstellungen aus einer Datei über die API (scripts/configure.sh, install.sh --settings)
printf '%s' '{"timezone": {"timezone": "America/New_York"}, "haLink": {"link": "legacy"},
 "voice": {"enabled": false, "port": 10700, "mic": "default", "mode": "local", "duckDB": 20, "muted": false,
           "allow": "192.168.1.10", "wakeWord": "hey_jarvis"}}' > "$T/settings.json"
check "configure.sh übernimmt Einstellungen" 'AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$PORT" --settings "$T/settings.json" >/dev/null'
check "Einstellungen gespeichert" 'api "$web/api/settings" | python3 -c "import json,sys; d=json.load(sys.stdin)[\"settings\"]; sys.exit(0 if d[\"timezone\"]==\"America/New_York\" and d[\"voice\"][\"allow\"]==\"192.168.1.10\" and d[\"voice\"][\"mode\"]==\"local\" else 1)"'
printf '%s' '{"voice": {"mode": "local", "allow": "homeassistant.local"}}' > "$T/bad.json"
check "configure.sh: ungültiger Wert abgelehnt" '! AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$PORT" --settings "$T/bad.json" >/dev/null 2>&1'
check "configure.sh: falsches Passwort abgelehnt" '! AFTERPARTY_WEB_PASSWORD=falsch99 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$PORT" --settings "$T/settings.json" >/dev/null 2>&1'
# HTTPS (WEB_TLS="on"): eigenes Zertifikat je Gerät, HTTP leitet um, Anmeldung und configure.sh nur mit festgenageltem
# Schlüssel dieses Zertifikats. Zweite Instanz neben der ersten, eigene Ports.
D2=$T/lf2 R2=$T/run2 P1=$((PORT + 1)) P2=$((PORT + 2))
mkdir -p "$D2/log" "$R2"
sed -e "s|^WEB_TLS=.*|WEB_TLS=\"on\"|" -e "s|^DHCP_HOSTNAME=.*|DHCP_HOSTNAME=\"testraum\"|" "$D/config" > "$D2/config"
printf 'WEB_TLS_PORT="%s"\n' "$P2" >> "$D2/config"
AFTERPARTY_DIR=$D2 AFTERPARTY_RUN=$R2 "$D/bin/afterpartyd" -config "$D2/config" -data "$D2/afterpartyd.json" \
  -sessions "$D2/sessions.json" -listen ":$P1" >"$D2/log/afterpartyd.log" 2>&1 &
lp=$!
i=0; while [ $i -lt 60 ] && [ ! -s "$D2/web-tls.crt" ]; do sleep 0.5; i=$((i + 1)); done; sleep 1
check "HTTPS: Zertifikat erzeugt, Schlüssel nur für root" '[ -s "$D2/web-tls.crt" ] && [ "$(stat -c %a "$D2/web-tls.key")" = 600 ]'
check "HTTPS: HTTP-Port leitet auf HTTPS am selben Port um" '[ "$(curl -s -o /dev/null -w "%{redirect_url}" "http://127.0.0.1:$P1/login.html")" = "https://127.0.0.1:$P1/login.html" ]'
check "HTTPS: fremder Host nicht in der Umleitung" '[ "$(curl -s -o /dev/null -w "%{redirect_url}" -H "Host: evil.example" "http://127.0.0.1:$P1/x")" = "https://127.0.0.1:$P1/x" ]'
check "HTTPS am HTTP-Port, Zertifikat des Geräts" '[ "$(curl -s --cacert "$D2/web-tls.crt" -o /dev/null -w "%{http_code}" "https://127.0.0.1:$P1/login.html")" = 200 ]'
check "HTTPS-Port bleibt" '[ "$(curl -s --cacert "$D2/web-tls.crt" -o /dev/null -w "%{http_code}" "https://127.0.0.1:$P2/login.html")" = 200 ]'
check "HTTPS: Anmeldung, Cookie nur über HTTPS" 'curl -sk -D - -o /dev/null -H "Content-Type: application/json" -d "{\"password\":\"geheim123\"}" "https://127.0.0.1:$P2/api/login" | grep -i "^set-cookie" | grep -qi "secure"'
check "HTTPS: configure.sh mit dem Zertifikat des Geräts (HTTP-Port)" 'AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$P1" --cert "$D2/web-tls.crt" --settings "$T/settings.json" >/dev/null'
check "HTTPS: configure.sh, Ausweichport mit demselben Zertifikat" 'AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port 1 --fallback-port "$P2" --cert "$D2/web-tls.crt" --settings "$T/settings.json" >/dev/null'
check "HTTPS: configure.sh ohne Zertifikat sendet nichts über HTTP" '! AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$P1" --settings "$T/settings.json" 2>&1 | grep -v "uses HTTPS" | grep -q . ; ! AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$P1" --settings "$T/settings.json" >/dev/null 2>&1'
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout "$T/other.key" -out "$T/other.crt" -subj /CN=x -days 1 >/dev/null 2>&1
check "HTTPS: fremdes Zertifikat abgelehnt" '! AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/scripts/configure.sh" --ip 127.0.0.1 --port "$P1" --fallback-port "$P2" --cert "$T/other.crt" --settings "$T/settings.json" >/dev/null 2>&1'
kill "$lp" 2>/dev/null
[ "$fail" = 0 ] || { echo "--- hook.log"; cat "$D/hook.log"; echo "--- afterpartyd.log"; tail -n 30 "$D/log/afterpartyd.log"; }
exit $fail
