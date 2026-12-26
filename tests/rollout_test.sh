#!/bin/sh
# scripts/rollout.sh mit nachgebildeten Lautsprechern (ssh und afterpartyd sind Attrappen): nacheinander, nur mit dem
# Update-Schlüssel des Lautsprechers, Halt beim ersten Rückfall; dahinter bleibt alles unberührt. Schlüssel nur für diesen
# Test, im Temp-Verzeichnis.
#   sh tests/rollout_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
relsign(){ (cd "$ROOT/src/relsign" && go run . "$@"); }

pub=$(relsign keygen "$T/k") || { echo "FEHLER keygen"; exit 1; }
other=$(relsign keygen "$T/k2") || { echo "FEHLER keygen"; exit 1; }
mkdir -p "$T/pkg" "$T/bin"
printf 'v1.2.0\n' > "$T/pkg/VERSION"
tar -C "$T/pkg" -czf "$T/afterparty-v1.2.0-invoke.tar.gz" .
ssh-keygen -q -t ed25519 -N '' -f "$T/id" >/dev/null
# Lautsprecher: $T/<ip>/data/afterparty mit VERSION, config und einem afterpartyd, das nur das Verhalten nachbildet
speaker(){ # IP SCHLÜSSEL VERHALTEN (confirm | rollback)
  d=$T/$1/data/afterparty; mkdir -p "$d/bin" "$T/$1/tmp"
  printf 'v1.1.0\n' > "$d/VERSION"; printf 'UPDATE_PUBKEY="%s"\n' "$2" > "$d/config"
  cat > "$d/bin/afterpartyd" <<S
#!/bin/sh
[ "\$1" = -update-file ] || exit 2
echo "\$2" >> "$T/$1/installed"
if [ $3 = confirm ]; then tar -xzOf "\$2" ./VERSION > "$d/VERSION"; else touch "$d/update-rolledback"; fi
exit 0
S
  chmod +x "$d/bin/afterpartyd"
}
speaker 10.0.0.1 "$pub" confirm
speaker 10.0.0.2 "$pub" rollback
speaker 10.0.0.3 "$pub" confirm
speaker 10.0.0.4 "$other" confirm
# ssh-Attrappe: der Befehl läuft lokal, /REMOTE wird zum Verzeichnis des Lautsprechers (und in der Ausgabe zurück);
# jeder Befehl wird mitgeschrieben
cat > "$T/bin/fakessh" <<S
#!/bin/sh
for a; do case \$a in root@*) ip=\${a#root@} ;; esac; last=\$a; done
printf '%s\\n' "\$last" >> "$T/cmds"
cmd=\$(printf '%s' "\$last" | sed "s|/REMOTE|$T/\$ip|g")
out=\$(sh -c "\$cmd"); rc=\$?
[ -z "\$out" ] || printf '%s\\n' "\$out" | sed "s|$T/\$ip|/REMOTE|g"
exit \$rc
S
chmod +x "$T/bin/fakessh"
ro(){ ROLLOUT_SSH="$T/bin/fakessh" ROLLOUT_ROOT=/REMOTE ROLLOUT_POLL=1 AFTERPARTY_LANG=en \
  "$ROOT/scripts/rollout.sh" --package "$T/afterparty-v1.2.0-invoke.tar.gz" --key "$T/id.pub" --wait 5 "$@"; }

out=$(ro --sign-key "$T/k" 10.0.0.1 10.0.0.3 2>&1)
check "signiert, beide bestätigt" '[ -f "$T/afterparty-v1.2.0-invoke.tar.gz.sig" ] && printf "%s" "$out" | grep -q "all 2 speakers run v1.2.0"'
check "Paket über ein neues privates Verzeichnis, danach aufgeräumt" 'grep -Eq "/tmp/afterparty-rollout\.[A-Za-z0-9]{6}/afterparty-v1.2.0-invoke.tar.gz" "$T/10.0.0.1/installed" && [ -z "$(ls "$T/10.0.0.1/tmp")" ]'
# nie ein fester Pfad: jedes Schreiben geht in ein Verzeichnis mit Zufallsteil; ein vorbereiteter Link bleibt unberührt
check "Schreiben nur in Verzeichnisse mit Zufallsteil" '! grep "cat >" "$T/cmds" | grep -Evq "cat > /REMOTE/tmp/afterparty-rollout\.[A-Za-z0-9]{6}/"'
check "je Lautsprecher ein eigenes Verzeichnis" '[ "$(grep -Eo "rollout\.[A-Za-z0-9]{6}" "$T/cmds" | grep -v XXXXXX | sort -u | wc -l)" = 2 ]'

check "schon aktuell: übersprungen" 'ro 10.0.0.1 2>&1 | grep -q "already v1.2.0" && [ "$(wc -l < "$T/10.0.0.1/installed")" = 1 ]'
speaker 10.0.0.1 "$pub" confirm; speaker 10.0.0.3 "$pub" confirm; rm -f "$T"/10.0.0.*/installed
mkdir -p "$T/victim"; ln -s "$T/victim" "$T/10.0.0.1/tmp/afterparty-rollout"; ln -s "$T/victim" "$T/10.0.0.1/tmp/afterparty-rollout.XXXXXX"
out=$(ro 10.0.0.1 10.0.0.2 10.0.0.3 2>&1); rc=$?
check "Rückfall: Halt mit Fehler" '[ $rc != 0 ] && printf "%s" "$out" | grep -q "rolled the update back" && printf "%s" "$out" | grep -q "not updated: 10.0.0.3"'
check "vorbereitete Links nicht benutzt" '[ -z "$(ls "$T/victim")" ]'
check "erster aktualisiert, dritter unberührt" '[ -f "$T/10.0.0.1/installed" ] && [ ! -e "$T/10.0.0.3/installed" ] && grep -qx v1.1.0 "$T/10.0.0.3/data/afterparty/VERSION"'
check "fremder Schlüssel: nicht kopiert" '! ro 10.0.0.4 >/dev/null 2>&1 && [ ! -e "$T/10.0.0.4/installed" ] && [ -z "$(ls "$T/10.0.0.4/tmp")" ]'
# ohne Python lässt sich keine Signatur prüfen: sagen, was fehlt, bevor ein Lautsprecher angesprochen wird
mkdir "$T/nopy"; ln -s /usr/bin/* "$T/nopy/"; rm -f "$T/nopy"/python3* "$T/nopy/go"; : > "$T/cmds"
out=$(PATH="$T/bin:$T/nopy" ro 10.0.0.1 2>&1)
check "ohne Python: Grund genannt, kein Lautsprecher angesprochen" 'printf "%s" "$out" | grep -q "python3 is needed" && [ ! -s "$T/cmds" ]'
# --without-rollback: von Hand auch ohne Platz für die Rücknahme-Kopie (afterpartyd -update-file … -without-rollback);
# ohne die Option nie
speaker 10.0.0.3 "$pub" confirm; : > "$T/cmds"
ro 10.0.0.3 >/dev/null 2>&1
check "ohne Option: mit Rücknahme-Kopie" 'grep -q -- "-update-file" "$T/cmds" && ! grep -q -- "-without-rollback" "$T/cmds"'
speaker 10.0.0.3 "$pub" confirm; : > "$T/cmds"
ro --without-rollback 10.0.0.3 >/dev/null 2>&1
check "--without-rollback an afterpartyd weitergegeben" 'grep -Eq -- "-update-file [^;]*invoke.tar.gz -without-rollback" "$T/cmds"'
# Lautsprecher mit der Anordnung von vor der Umbenennung (Dezember 2026): abgelehnt, erst das Release davor
speaker 10.0.0.5 "$pub" confirm
mv "$T/10.0.0.5/data/afterparty" "$T/10.0.0.5/data/leucht""feuer"
out=$(ro 10.0.0.5 2>&1)
check "alte Anordnung: abgelehnt, nichts installiert" 'printf "%s" "$out" | grep -q "installed before the rename" && [ ! -f "$T/10.0.0.5/installed" ]'
exit $fail
