#!/bin/sh
# install.sh: mit Home Assistant (--ha) oder ohne (--solo), Probelauf ohne Gerät: Menü, Flags, was in der config steht,
# welche Fragen kommen und was am Ende steht.
#   sh tests/install_choice_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
# --menu-child: der Installer im Terminal, gestartet von menu() unten
if [ "${1:-}" = --menu-child ]; then exec sh -c "$MENU_CMD"; fi
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p "$T/bin" "$T/pkg"
# ssh: Erstinstallation (kein Zugang), außer $T/remote liegt da: dann ist das die config auf dem Lautsprecher
cat > "$T/bin/ssh" <<S
#!/bin/sh
[ -f "$T/remote" ] || exit 255
for a; do last=\$a; case \$a in UserKnownHostsFile=*) kh=\${a#*=} ;; StrictHostKeyChecking=*) st=\${a#*=} ;; esac; done
kh=\${kh#\"}; kh=\${kh%\"}   # ssh takes the quotes off itself
if [ -n "\${HK_FILE:-}" ]; then
  k=\$(cut -d" " -f1,2 "\$HK_FILE")
  if grep -q "^192.168.43.1 " "\$kh" 2>/dev/null; then grep -qF "192.168.43.1 \$k" "\$kh" || exit 255
  elif [ "\$st" = yes ]; then exit 255; else echo "192.168.43.1 \$k" >> "\$kh"; fi
fi
case \$last in *"cat /data/afterparty/config"*) cat "$T/remote" ;; *"cat /data/afterparty/VERSION"*) cat "$T/version" ;; esac
exit 0
S
printf '#!/bin/sh\nexit 0\n' > "$T/bin/ping"; cp "$T/bin/ping" "$T/bin/adb"
chmod +x "$T/bin/"*
echo v1.1.0 > "$T/pkg/VERSION"; tar -C "$T/pkg" -czf "$T/p.tar.gz" .
pub=$(cd "$ROOT/src/relsign" && go run . keygen "$T/k" && go run . sign "$T/k" "$T/p.tar.gz" v1.1.0 invoke >&2) || { echo "FEHLER Schlüssel"; exit 1; }
printf '%s\n' "$pub" | head -n 1 > "$T/upd.pub"
ssh-keygen -q -t ed25519 -N '' -f "$T/id" >/dev/null
inst(){ rm -rf "$T/stage"; mkdir "$T/stage"
  PATH="$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_KEEP_STAGE=$T/stage "$ROOT/install.sh" --dry-run --no-reboot \
  --ip 192.168.1.50 --key "$T/id.pub" --package "$T/p.tar.gz" --update-key "$T/upd.pub" --no-tidal "$@" > "$T/out" 2>&1; }
# menu ANTWORTEN: im Terminal (nur dort fragt install.sh), Antworten eine je Zeile
menu(){ rm -rf "$T/stage"; ANSWERS=$1 python3 -I - "$0" <<'P'
import os, pty, sys
pid, fd = pty.fork()
if pid == 0:
    os.execvp('sh', ['sh', sys.argv[1], '--menu-child'])
answers = os.environ['ANSWERS'].split('\n')
out = b''
while True:
    try: d = os.read(fd, 65536)
    except OSError: break
    if not d: break
    out += d
    # antworten, wenn eine Frage dasteht: vorab Geschriebenes läse sonst ein anderes Programm (ssh, go)
    if out.endswith((b': ', b'] ')):
        os.write(fd, answers.pop(0).encode() + b'\n' if answers else b'\x04')
open(os.environ['MENU_OUT'], 'wb').write(out.replace(b'\r\n', b'\n'))
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
P
}
auto(){ inst --non-interactive "$@"; }
val(){ grep "^$1=" "$T/stage/data/config" | tail -n 1; }
has(){ grep -qi -- "$1" "$T/out"; }

auto; rc=$?
check "ohne Wahl: Erstinstallation hält an und nennt beide" '[ $rc != 0 ] && has "--ha" && has "--solo" && ! has "Step 5"'
auto --ha --solo; rc=$?
check "beide zusammen: Fehler" '[ $rc = 2 ]'

auto --ha; rc=$?
check "--ha: Weboberfläche aus, Home Assistant an" '[ $rc = 0 ] && [ "$(val WEB_UI)" = "WEB_UI=\"off\"" ] && [ "$(val HOME_ASSISTANT)" = "HOME_ASSISTANT=\"on\"" ]'
check "--ha: jeder Wert genau einmal in der config" '[ "$(grep -c "^WEB_UI=" "$T/stage/data/config")" = 1 ] && [ "$(grep -c "^HOME_ASSISTANT=" "$T/stage/data/config")" = 1 ]'
check "--ha: kein Web-Passwort erzeugt, keine Adresse der Seite" '! has "write it down" && ! has "http://192.168.1.50"'
check "--ha: am Ende steht Hinzufügen in Home Assistant" 'sed -n "/^== Done/,\$p" "$T/out" | grep -q "click Add"'
printf '{"timezone": {"tz": "Europe/Berlin"}}' > "$T/settings.json"
auto --ha --settings "$T/settings.json"; rc=$?
check "--ha mit --settings: gleich gesagt, dass die Seite fehlt" '[ $rc != 0 ] && has "web page" && ! has "Step 5"'

auto --solo; rc=$?
check "--solo: Home Assistant aus, Weboberfläche an, Sendspin aus" '[ $rc = 0 ] && [ "$(val HOME_ASSISTANT)" = "HOME_ASSISTANT=\"off\"" ] && [ "$(val WEB_UI)" = "WEB_UI=\"on\"" ] && [ "$(val SERVICE_SENDSPIN)" = "SERVICE_SENDSPIN=\"off\"" ]'
check "--solo: Seite und Apps am Ende, nichts von Home Assistant" 'sed -n "/^== Done/,\$p" "$T/out" > "$T/end"; grep -q "http://192.168.1.50/" "$T/end" && grep -q AirPlay "$T/end" && ! grep -q "Spotify\|AirPlay, AirPlay" "$T/end" && ! grep -qi "home assistant\|esphome" "$T/end"'
printf 'DEVICE_NAME="Testraum"\nSENDSPIN_SERVER="192.168.1.10:8927"\nSERVICE_SENDSPIN="on"\n' > "$T/config"
auto --solo --config "$T/config"
check "--solo mit Music-Assistant-Adresse in der Datei: Sendspin bleibt an" '[ "$(val SERVICE_SENDSPIN)" = "SERVICE_SENDSPIN=\"on\"" ]'

# Menü: Eingabe, die nichts sagt, fragt noch einmal; keine Vorauswahl
export MENU_OUT=$T/out
MENU_CMD="mkdir -p $T/stage; PATH=$T/bin:\$PATH AFTERPARTY_LANG=en AFTERPARTY_KEEP_STAGE=$T/stage exec $ROOT/install.sh --dry-run --no-reboot --ip 192.168.1.50 --key $T/id.pub --package $T/p.tar.gz --update-key $T/upd.pub --no-tidal"
export MENU_CMD
menu '
1
y
Testraum





'; rc=$?
check "Menü: leere Eingabe zählt nicht, 1 = mit Home Assistant" '[ $rc = 0 ] && [ "$(val WEB_UI)" = "WEB_UI=\"off\"" ] && [ "$(val DEVICE_NAME)" = "DEVICE_NAME=\"Testraum\"" ]'
check "Menü: keine Frage nach dem Web-Passwort" '! has "protected by a login page"'
menu '2
y
Testraum





'; rc=$?
check "Menü: 2 = ohne, keine Frage nach Music Assistant" '[ $rc = 0 ] && [ "$(val HOME_ASSISTANT)" = "HOME_ASSISTANT=\"off\"" ] && ! has "Music Assistant (Sendspin) address"'
menu ''; rc=$?
check "Menü ohne Eingabe: endet, statt endlos zu fragen" '[ $rc != 0 ]'

# Update: die Wahl des Lautsprechers bleibt, auch mit einer neuen Einstellungsdatei
printf 'DEVICE_NAME="Testraum"\nWEB_UI="off"\nHOME_ASSISTANT="on"\nWEB_PASSWORD_HASH="pbkdf2$x"\n' > "$T/remote"
auto; rc=$?
check "Update ohne Flag: läuft, keine neue config" '[ $rc = 0 ] && [ ! -e "$T/stage/data/config" ]'
check "Update, Seite aus: am Ende keine Adresse der Seite" '! grep -q "http://192.168.1.50" "$T/out"'
printf 'DEVICE_NAME="Neu"\n' > "$T/config"
auto --config "$T/config"
check "Update mit neuer Datei: Wahl übernommen" '[ "$(val WEB_UI)" = "WEB_UI=\"off\"" ] && [ "$(val HOME_ASSISTANT)" = "HOME_ASSISTANT=\"on\"" ]'
auto --solo --config "$T/config"
check "Update mit Flag: das Flag gilt" '[ "$(val HOME_ASSISTANT)" = "HOME_ASSISTANT=\"off\"" ] && [ "$(val WEB_UI)" = "WEB_UI=\"on\"" ]'
# letzte Zeile ohne Zeilenende: die Wahl darf nicht an ihr kleben bleiben
rm -f "$T/remote"; printf 'DEVICE_NAME="Testraum"\nSSH="off"' > "$T/config"
auto --solo --config "$T/config"
check "Datei ohne Zeilenende: Wahl und SSH stehen da" '[ "$(val HOME_ASSISTANT)" = "HOME_ASSISTANT=\"off\"" ] && [ "$(val SSH)" = "SSH=\"on\"" ] && [ "$(val DEVICE_NAME)" = "DEVICE_NAME=\"Testraum\"" ]'
# Ohne eigene Programme (kein build/): das veröffentlichte Paket, ohne Go und Docker; gibt es keines, wird gebaut
mkdir -p "$T/clone" "$T/rel" "$T/nogo"; rm -f "$T/remote"
for f in "$ROOT"/*; do [ "${f##*/}" = build ] || ln -s "$f" "$T/clone/"; done
cp "$T/p.tar.gz" "$T/rel/afterparty-v1.1.0-invoke.tar.gz"; cp "$T/p.tar.gz.sig" "$T/rel/afterparty-v1.1.0-invoke.tar.gz.sig"
(cd "$T/rel" && sha256sum afterparty-v1.1.0-invoke.tar.gz > afterparty-v1.1.0-invoke.tar.gz.sha256)
printf '{"tag_name": "v1.1.0", "assets": [{"name": "afterparty-v1.1.0-invoke.tar.gz", "browser_download_url": "file://%s"}]}' \
  "$T/rel/afterparty-v1.1.0-invoke.tar.gz" > "$T/rel/latest"
for c in go docker podman; do printf '#!/bin/sh\necho "$0 used" >> "%s/used"\nexit 1\n' "$T" > "$T/nogo/$c"; done; chmod +x "$T/nogo/"*
fresh(){ rm -rf "$T/stage" "$T/used"; mkdir "$T/stage"
  PATH="$T/nogo:$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_KEEP_STAGE=$T/stage AFTERPARTY_RELEASES="file://$T/$1" "$T/clone/install.sh" --ha --dry-run \
  --non-interactive --ip 192.168.1.50 --key "$T/id.pub" --update-key "$T/upd.pub" $2 > "$T/out" 2>&1; }
fresh rel --no-tidal; rc=$?
check "ohne build/: Paket vom Release, weder Go noch Docker" '[ $rc = 0 ] && has "signature (v1.1.0)" && [ "$(cat "$T/stage/data/VERSION")" = v1.1.0 ] && [ ! -e "$T/used" ] && ! has "build.sh"'
fresh norel --no-tidal; rc=$?
check "ohne build/ und ohne Release: bauen" 'has "dry-run\] ./build.sh"'
fresh rel --tidal
check "mit Tidal: bauen (im Paket ist es nie)" 'has "dry-run\] ./build.sh" && ! has "signature (v1.1.0)"'
# Update: das von selbst gewählte Release setzt keinen Lautsprecher zurück; ausdrücklich verlangt (--prebuilt) schon
cp "$T/config" "$T/remote"
for v in v1.2.0 v1.1.0-3-gabc1234 v1.1.0-dirty; do
  echo $v > "$T/version"; fresh rel --no-tidal; rc=$?
  check "Lautsprecher mit $v: nicht auf v1.1.0 zurück" '[ $rc != 0 ] && has "speaker runs $v" && ! has "Summary"'
done
fresh rel "--no-tidal --prebuilt"; rc=$?
check "--prebuilt: auch älter" '[ $rc = 0 ]'
for v in v1.0.9 v1.1.0; do
  echo $v > "$T/version"; fresh rel --no-tidal; rc=$?
  check "Lautsprecher mit $v: Update auf v1.1.0" '[ $rc = 0 ]'
done
rm "$T/remote"; sed -i 's/"tag_name": "v1.1.0"/"tag_name": "v1.3.0"/' "$T/rel/latest"
fresh rel --no-tidal; rc=$?
check "Paket einer anderen Version als das Release: abgelehnt" '[ $rc != 0 ] && has "v1.3.0"'
sed -i 's/"tag_name": "v1.3.0"/"tag_name": "v1.1.0"/' "$T/rel/latest"
printf 'x' >> "$T/rel/afterparty-v1.1.0-invoke.tar.gz"; (cd "$T/rel" && sha256sum afterparty-v1.1.0-invoke.tar.gz > afterparty-v1.1.0-invoke.tar.gz.sha256)
fresh rel --no-tidal; rc=$?
check "verändertes Paket: abgelehnt, nicht ersatzweise gebaut" '[ $rc != 0 ] && has "signature not valid" && ! has "build.sh"'
# über das eigene Einrichtungsnetz des Lautsprechers, ohne WLAN: der Schluss nennt Bluetooth; dort gibt es kein Internet
auto --ha --ip 192.168.43.1; rc=$?
check "Einrichtungsnetz: WLAN über Bluetooth in Home Assistant" '[ $rc = 0 ] && has "over Bluetooth" && has "Wi-Fi password" && ! has "192.168.43.1 by hand"'
# Update dort: nur ein Lautsprecher, dessen Host-Schlüssel dieser Rechner schon kennt (sonst könnte ein nachgemachter
# Lautsprecher in der Nähe die Einstellungen samt Passwörtern bekommen)
cp "$T/config" "$T/remote"; mkdir -p "$T/home/.ssh"; echo v1.0.0 > "$T/version"; ssh-keygen -q -t ed25519 -N '' -f "$T/hk" >/dev/null
export HK_FILE=$T/hk.pub; HOME_OLD=$HOME; export HOME=$T/home
: > "$HOME/.ssh/known_hosts"; auto --ha --ip 192.168.43.1; rc=$?
check "Einrichtungsnetz, unbekannter Lautsprecher: hält an, nennt den Fingerabdruck" '[ $rc != 0 ] && has "SHA256:" && ! has "Step 5"'
echo "192.168.1.77 $(cut -d" " -f1,2 "$T/hk.pub")" > "$HOME/.ssh/known_hosts"; auto --ip 192.168.43.1; rc=$?
check "Einrichtungsnetz, im Heimnetz schon bekannt: weiter" '[ $rc = 0 ] && has "this will be an update"'
export HOME=$HOME_OLD; unset HK_FILE; rm "$T/remote"
fresh norel "--no-tidal --ip 192.168.43.1"; rc=$?
check "Einrichtungsnetz ohne Paket: sagt, was vorher zu tun ist" '[ $rc != 0 ] && has "no internet" && has "--package"'
[ "$fail" = 0 ] || tail -n 40 "$T/out"
exit $fail
