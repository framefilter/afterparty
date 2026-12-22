#!/bin/sh
# install.sh (Probelauf, Update über SSH, ssh/ping nachgebildet): ein Paket aus einer Datei gilt nur mit der Signatur des
# Update-Schlüssels; der Schlüssel landet als UPDATE_PUBKEY in der Konfiguration, der ESPHome-Schlüssel (0600) in der
# Stufe, die Einstellungen der Weboberfläche folgen am Ende. Schlüssel nur für diesen Test, im Temp-Verzeichnis.
#   sh tests/install_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }

mkdir -p "$T/bin" "$T/pkg" "$T/stage"
cat > "$T/bin/ssh" <<'S'
#!/bin/sh
for a; do last=$a; done
case $last in *"cat /data/afterparty/config"*) echo 'WEB_PASSWORD_HASH="pbkdf2$x"' ;; esac
exit 0
S
printf '#!/bin/sh\nexit 0\n' > "$T/bin/ping"
chmod +x "$T/bin/ssh" "$T/bin/ping"
printf 'v1.1.0\n' > "$T/pkg/VERSION"; printf 'x' > "$T/pkg/hook.sh"
tar -C "$T/pkg" -czf "$T/p.tar.gz" .
pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
other=$(relsign keygen "$T/k2") || { echo "FEHLER keygen"; exit 1; }
relsign sign "$T/k" "$T/p.tar.gz" v1.1.0 invoke || { echo "FEHLER sign"; exit 1; }
printf '# Testschlüssel\n%s\n' "$pub" > "$T/upd.pub"
printf '%s\n' "$other" > "$T/other.pub"
head -c 32 /dev/urandom | base64 > "$T/esp.key"
ssh-keygen -q -t ed25519 -N '' -f "$T/id" >/dev/null
printf 'DEVICE_NAME="Testraum"\nUPDATE_PUBKEY="alt"\n' > "$T/config"
printf '{"haLink": {"link": "esphome"}}' > "$T/settings.json"
inst(){ PATH="$T/bin:$PATH" AFTERPARTY_LANG=en AFTERPARTY_WEB_PASSWORD=geheim123 "$ROOT/install.sh" --non-interactive --dry-run --no-reboot \
  --ip 192.168.1.50 --key "$T/id.pub" --package "$T/p.tar.gz" --config "$T/config" "$@"; }

out=$(AFTERPARTY_KEEP_STAGE=$T/stage inst --update-key "$T/upd.pub" --esphome-key "$T/esp.key" --settings "$T/settings.json" 2>&1)
check "Paket mit dem Update-Schlüssel angenommen" 'printf "%s" "$out" | grep -q "v1.1.0"'
check "UPDATE_PUBKEY = Update-Schlüssel" '[ "$(grep -c "^UPDATE_PUBKEY=" "$T/stage/data/config")" = 1 ] && grep -qx "UPDATE_PUBKEY=\"$pub\"" "$T/stage/data/config"'
check "ESPHome-Schlüssel in der Stufe, nur für root" 'cmp -s "$T/esp.key" "$T/stage/data/esphome.key" && [ "$(stat -c %a "$T/stage/data/esphome.key")" = 600 ]'
check "Einstellungen der Weboberfläche am Ende" 'printf "%s" "$out" | grep -q "dry-run\] scripts/configure.sh --ip 192.168.1.50 --settings $T/settings.json"'
check "fremder Schlüssel: Paket abgelehnt" '! inst --update-key "$T/other.pub" >/dev/null 2>&1'
check "ohne Signatur: abgelehnt" 'mv "$T/p.tar.gz.sig" "$T/sig" && ! inst --update-key "$T/upd.pub" >/dev/null 2>&1; mv "$T/sig" "$T/p.tar.gz.sig"'
printf 'kurz' > "$T/bad.key"
check "ESPHome-Schlüssel falscher Länge abgelehnt" '! inst --update-key "$T/upd.pub" --esphome-key "$T/bad.key" >/dev/null 2>&1'
printf 'DEVICE_NAME="Testraum"\nDHCP_HOSTNAME="Studio Speaker"\n' > "$T/badhost"
check "ungültiger DHCP-Hostname abgelehnt" 'inst --update-key "$T/upd.pub" --config "$T/badhost" 2>&1 | grep -q "letters, digits and hyphens"'
printf 'DEVICE_NAME="HK Invoke"\nDHCP_HOSTNAME="invoke-2"\n' > "$T/noname"
check "--require-name: Standardname abgelehnt" 'inst --update-key "$T/upd.pub" --config "$T/noname" --require-name 2>&1 | grep -q "no speaker name of its own"'
printf 'DEVICE_NAME=""\n' > "$T/noname2"
check "--require-name: leerer Name abgelehnt" 'inst --update-key "$T/upd.pub" --config "$T/noname2" --require-name 2>&1 | grep -q "no speaker name of its own"'
check "--require-name: eigener Name angenommen" 'inst --update-key "$T/upd.pub" --require-name >/dev/null 2>&1'
exit $fail
