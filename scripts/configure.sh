#!/usr/bin/env bash
# Applies settings of the web interface from a JSON file, through the speaker's own API (logged in like the browser,
# so every value is checked exactly as in the web interface). Used by install.sh --settings, also on its own.
# Übernimmt Einstellungen der Weboberfläche aus einer JSON-Datei über die API des Lautsprechers (angemeldet wie der
# Browser, jeder Wert wird wie in der Oberfläche geprüft).
#
#   AFTERPARTY_WEB_PASSWORD=secret scripts/configure.sh --ip 192.168.1.50 --settings settings.json
#   scripts/configure.sh --ip 192.168.1.50 --settings settings.json --password-file FILE
#   scripts/configure.sh --ip IP --settings FILE --cert web-tls.crt   over HTTPS, only to the speaker whose
#                                                                     certificate this is (public key pinned): port 80
#                                                                     (or --port), else 443 (or --fallback-port)
#
# settings.json: one entry per section of the web interface, sent as PUT /api/settings/<section>, in file order:
#   {"haLink": {"link": "esphome"},
#    "voice": {"enabled": true, "port": 10700, "mic": "afterparty_mic", "mode": "local", "duckDB": 20,
#              "muted": false, "allow": "192.168.1.10", "wakeWord": "hey_jarvis"},
#    "timezone": {"timezone": "America/New_York"}}
# A section replaces the whole section on the speaker (send all of its fields).
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib.sh
IP=""; FILE=""; PW=${AFTERPARTY_WEB_PASSWORD:-}; PORT=""; CERT=""; FALLBACK=443
while [ $# -gt 0 ]; do
  case $1 in
    --ip) IP=$2; shift 2 ;;
    --settings) FILE=$2; shift 2 ;;
    --password-file) PW=$(head -n 1 "$2"); shift 2 ;;
    --port) PORT=$2; shift 2 ;;
    --cert) CERT=$2; shift 2 ;;
    --fallback-port) FALLBACK=$2; shift 2 ;;
    -h|--help) sed -n '2,19p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
[ -n "$IP" ] && [ -f "$FILE" ] || die "--ip and --settings FILE are required" "--ip und --settings DATEI sind nötig"
[ -n "$PW" ] || die "web password missing (AFTERPARTY_WEB_PASSWORD or --password-file)" \
                    "Web-Passwort fehlt (AFTERPARTY_WEB_PASSWORD oder --password-file)"
command -v curl >/dev/null && command -v python3 >/dev/null || die "curl and python3 are needed" "curl und python3 sind nötig"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
jar=$tmp/cookies
TLS=()
if [ -n "$CERT" ]; then
  # eigenes Zertifikat des Lautsprechers: nicht von einer Zertifizierungsstelle, darum den öffentlichen Schlüssel festnageln
  pin=$(openssl x509 -in "$CERT" -pubkey -noout 2>/dev/null | openssl pkey -pubin -outform der 2>/dev/null | openssl dgst -sha256 -binary | base64)
  [ -n "$pin" ] && [ "$pin" != "47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=" ] || die "cannot read the certificate $CERT" "Zertifikat $CERT nicht lesbar"
  TLS=(-k --pinnedpubkey "sha256//$pin")
  # HTTPS spricht auch der HTTP-Port (geht durch Netze, die nur Port 80 durchlassen); sonst der HTTPS-Port. Beide nur
  # mit dem festgenagelten Schlüssel; das Passwort geht erst an den Port, der so geantwortet hat.
  base=""
  for p in "${PORT:-80}" "$FALLBACK"; do
    c=$(curl -s "${TLS[@]}" --max-time 10 -o /dev/null -w '%{http_code}' "https://$IP:$p/login.html" 2>/dev/null) || c=000
    [ "$c" = 200 ] && { base="https://$IP:$p"; break; }
  done
  [ -n "$base" ] || die "no HTTPS with this certificate at $IP (ports ${PORT:-80} and $FALLBACK)" \
                        "kein HTTPS mit diesem Zertifikat an $IP (Ports ${PORT:-80} und $FALLBACK)"
else
  base="http://$IP:${PORT:-80}"
  # leitet der Lautsprecher auf HTTPS um, geht das Passwort nicht unverschlüsselt hinaus
  case $(curl -s -o /dev/null -w '%{redirect_url}' "$base/login.html" 2>/dev/null) in
    https:*) die "the speaker uses HTTPS: give its certificate with --cert (web-tls.crt from the speaker)" \
                 "der Lautsprecher nutzt HTTPS: sein Zertifikat mit --cert angeben (web-tls.crt vom Lautsprecher)" ;;
  esac
fi
# Anmelden: Passwort über stdin (nicht in der Prozessliste), Sitzung im Cookie-Glas
printf '%s' "$PW" | python3 -I -c 'import json,sys; print(json.dumps({"password": sys.stdin.read()}))' > "$tmp/login"
code=$(curl -s "${TLS[@]}" -o "$tmp/out" -w '%{http_code}' -c "$jar" -H 'Content-Type: application/json' --data-binary @"$tmp/login" "$base/api/login") || code=000
rm -f "$tmp/login"
[ "$code" = 200 ] || die "login at $base failed (HTTP $code)" "Anmeldung an $base gescheitert (HTTP $code)"
# Bereiche einzeln senden, in der Reihenfolge der Datei
python3 -I - "$FILE" "$tmp" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
if not isinstance(d, dict):
    sys.exit("settings file: a JSON object with one entry per section is needed")
with open(sys.argv[2] + "/sections", "w") as out:
    for i, (name, value) in enumerate(d.items()):
        if not name.replace("_", "").isalnum():
            sys.exit("bad section name: %r" % name)
        open("%s/s%d.json" % (sys.argv[2], i), "w").write(json.dumps(value))
        out.write("%d %s\n" % (i, name))
PY
fail=0
while read -r i name; do
  code=$(curl -s "${TLS[@]}" -o "$tmp/out" -w '%{http_code}' -b "$jar" -X PUT -H 'Content-Type: application/json' \
    --data-binary @"$tmp/s$i.json" "$base/api/settings/$name") || code=000
  if [ "$code" = 200 ]; then ok "$name"
  else warn "$name: HTTP $code $(head -c 300 "$tmp/out")" "$name: HTTP $code $(head -c 300 "$tmp/out")"; fail=1; fi
done < "$tmp/sections"
curl -s "${TLS[@]}" -o /dev/null -b "$jar" -X POST "$base/api/logout" || true
[ $fail = 0 ] || die "some settings were not applied" "einige Einstellungen wurden nicht übernommen"
