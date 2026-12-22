#!/bin/sh
# tools/leak-check.sh in einem Wegwerf-Repository, mit erfundenen Werten für jede Regel (keiner aus einem echten
# Haushalt). Die Werte entstehen erst zur Laufzeit aus Teilen: so meldet die Prüfung des Repositorys diese Datei nicht.
# Geprüft: jede Regel schlägt an, ohne den Wert auszugeben; Beispiele und Platzhalter bleiben still; Ausnahmen gelten
# genau für eine Zeile; die Geschichte umfasst Commit-Texte, Identitäten, Zeitzonen, Dateinamen, binäre Inhalte,
# Merges und Tags; eine fehlende private Musterdatei macht die Prüfung unvollständig (Exit 2).
#   sh tests/leak_check_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
ID_NAME=Beispiel ID_MAIL=beispiel@example.org
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=$ID_NAME GIT_AUTHOR_EMAIL=$ID_MAIL GIT_COMMITTER_NAME=$ID_NAME \
  GIT_COMMITTER_EMAIL=$ID_MAIL GIT_AUTHOR_DATE="2026-01-01T12:00:00+0000" GIT_COMMITTER_DATE="2026-01-01T12:00:00+0000"
R=$T/repo; mkdir -p "$R/tools"; cp "$ROOT/tools/leak-check.sh" "$ROOT/tools/leak-check.py" "$R/tools/"
printf '# Ausnahmen\nidentity %s <%s>\n' "$ID_NAME" "$ID_MAIL" > "$R/tools/leak-check.allow"
# Beispiele, die still bleiben: Beispielnetze, Geräte-Pfade, Beispiel-MACs, reservierte Domains, Platzhalter
printf 'server 192.168.1.50\nnas 10.0.0.4\nhost /home/root/.ssh and /home/user/x\nmac aa:bb:cc:dd:ee:01 02:00:00:00:00:01\n' > "$R/ok.txt"
printf 'mail info@example.org and a@b.test\nssid = "<your-ssid>"\nCo-Authored-By: x <noreply@anthropic.com>\n' >> "$R/ok.txt"
git -C "$R" init -q; git -C "$R" add -A; git -C "$R" commit -qm base; git -C "$R" tag base
# lc: Prüfung mit privaten Musterdateien $PAT (":"-Liste, Standard keine)
lc(){ (cd "$R" && LEAK_PATTERNS_FILE=${PAT:-/dev/null} LEAK_ALLOW_FILE=${LEAK_ALLOW_FILE:-/dev/null} bash tools/leak-check.sh "$@") > "$T/out" 2>&1; echo $? > "$T/rc"; }
rc(){ [ "$(cat "$T/rc")" = "$1" ]; }
check "Beispiele und Platzhalter: sauber" 'lc; rc 0'

# Jede allgemeine Regel mit einem erfundenen Wert; gemeldet werden Regel und Ort, nie der Wert
o3(){ printf '%s.%s.%s' "$1" "$2" "$3"; }
IPV="$(o3 192 168 77).5" IP2="$(o3 172 20 1).9" HOMEV="/ho""me/alice/notes" MACV="3c:5f:01:aa:12"":7e"
MAILV="anna.beispiel@""posteo.de" SSIDV="Funkhaus-Zwergstrasse" COORDV="47.37""69, 8.54""17"
JWTV="ey""JhbGciOiJIUzI1NiJ9.ey""JzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlZmFrZQ"
for c in "ip:admin net $IPV/24" "ip:net $IP2" "home:see $HOMEV" "mac:dev $MACV" "email:mail $MAILV" \
         "ssid:ssid = \"$SSIDV\"" "coord:at $COORDV" "coord:lat: 51.06""12" "token:$JWTV" \
         "token:key AKIA""ABCDEFGHIJKLMNOP" "token:-----BEGIN OPENSSH PRI""VATE KEY-----" \
         "token:pairing SP:0ABCDEFGHIJKLMNOPQRSTUVWXYZ2345""67ABCDEFGH"; do
  rule=${c%%:*} text=${c#*:}
  printf '%s\n' "$text" > "$R/a.txt"; git -C "$R" add a.txt
  val=$(printf '%s' "$text" | sed 's/^[a-z :=]*//; s/"//g')
  check "$rule gemeldet ohne Wert ($rule)" 'lc; rc 1 && grep -q "^$rule	a.txt:1$" "$T/out" && ! grep -qF -- "$val" "$T/out"'
done
printf 'mac %s\n' "$MACV" > "$R/a.txt"; git -C "$R" add a.txt
check "Ausnahme genau für diese Zeile" '(cd "$R" && bash tools/leak-check.sh --allow-entry mac a.txt:1) >> "$R/tools/leak-check.allow"; lc; rc 0'
printf 'mac %s\nmac %s\n' "$MACV" "3c:5f:01:aa:12"":7f" > "$R/a.txt"; git -C "$R" add a.txt
check "andere Zeile derselben Datei trotzdem gemeldet" 'lc; rc 1 && grep -q "a.txt:2" "$T/out" && ! grep -q "a.txt:1" "$T/out"'
printf 'x\n' > "$R/a.txt"; mkdir -p "$R/logs"; printf 'x\n' > "$R/logs/$IPV.txt"; git -C "$R" add -A
check "Dateiname gemeldet" 'lc; rc 1 && grep -q "(name)" "$T/out"'
git -C "$R" rm -rq --cached logs; rm -rf "$R/logs"
printf 'bin\000\001 %s \000\n' "$IPV" > "$R/b.bin"; git -C "$R" add b.bin
check "binärer Inhalt gemeldet" 'lc; rc 1 && grep -q "b.bin:1" "$T/out"'
git -C "$R" rm -q --cached b.bin; rm -f "$R/b.bin"
printf 'x %s\n' "$IPV" > "$R/neu.txt"
check "neue, nicht ignorierte Datei gemeldet" 'lc; rc 1 && grep -q "neu.txt:1" "$T/out"'
rm -f "$R/neu.txt"

# Symlinks: veröffentlicht wird ihr Ziel (der Blob), nicht der Inhalt dahinter; ein Ziel außerhalb ist selbst ein Fund
ln -s "$HOMEV" "$R/l1"; ln -s "docs/wolkenstube.txt" "$R/l2"; ln -s "../../etc/passwd" "$R/l3"; ln -s tools "$R/l4"
git -C "$R" add l1 l2 l3 l4
check "Symlink-Ziel mit Home-Pfad gemeldet, nach außen" 'lc; rc 1 && grep -q "^home	l1:1$" "$T/out" && grep -q "^link	l1$" "$T/out"'
check "Symlink-Ziel mit lokalem Muster gemeldet" 'printf "wolkenstube\n" > "$T/p1"; PAT=$T/p1; lc; grep -q "^local	l2:1$" "$T/out" && ! grep -q "^link	l2$" "$T/out"'
check "Symlink aus dem Repository hinaus gemeldet" 'lc; grep -q "^link	l3$" "$T/out" && ! grep -q "l4" "$T/out"'
git -C "$R" commit -qm links; git -C "$R" tag links
check "Geschichte: Symlink nach außen gemeldet" 'lc --history base..links; grep -q "^link	l3@" "$T/out" && grep -q "^home	l1@" "$T/out"'
git -C "$R" rm -q l1 l2 l3 l4; git -C "$R" commit -qm "keine links"
# Veröffentlicht wird der Index: gestagter Inhalt zählt, auch wenn die Arbeitskopie schon sauber ist
printf 'mac %s\n' "3c:5f:01:aa:12"":81" > "$R/a.txt"; git -C "$R" add a.txt; printf 'x\n' > "$R/a.txt"
check "gestagter Inhalt gemeldet trotz sauberer Arbeitskopie" 'lc; rc 1 && grep -q "^mac	a.txt:1$" "$T/out"'
git -C "$R" add a.txt

# Private Muster: erfundene Werte je Kategorie (Raum, Person, Kalender, Ort, Gerät, Domain, Cloud-Kennung)
printf '# erfunden\n\\bwolkenstube\\b\nWolfgang Beispielmann\nSternwarte Mittwochsgruppe\nKleinzwergheim\n' > "$T/pat"
printf 'zwergheim-schule\\.example\\.net\nq7wzzx1nebelfake\n' > "$T/pat2"
for v in "the Wolkenstube Speaker" "Wolfgang Beispielmann" "Sternwarte Mittwochsgruppe" "near Kleinzwergheim" \
         "https://zwergheim-schule.example.net/cal" "q7wzzx1nebelfake.ui.example"; do
  printf '%s\n' "$v" > "$R/a.txt"; git -C "$R" add a.txt
  check "lokales Muster gemeldet ($v)" 'PAT=$T/pat:$T/pat2; lc; rc 1 && grep -q "^local	a.txt:1$" "$T/out" && ! grep -qF "$v" "$T/out"'
done
check "ohne lokale Muster: nicht gemeldet" 'PAT=/dev/null; lc; rc 0'
# Ausnahmen für private Muster stehen privat (LEAK_ALLOW_FILE), nie in der veröffentlichten Datei: dort verriete die
# Zeile, welche öffentliche Zeile auf ein privates Muster passt
cp "$R/tools/leak-check.allow" "$T/allow.pub"
(cd "$R" && bash tools/leak-check.sh --allow-entry local a.txt:1) > "$T/allow.priv"
cat "$T/allow.priv" >> "$R/tools/leak-check.allow"
check "local in der veröffentlichten Ausnahmedatei: nicht beachtet, Warnung" 'PAT=$T/pat:$T/pat2; lc; rc 1 && grep -q "^local	a.txt:1$" "$T/out" && grep -q "local exceptions belong in the private allow file" "$T/out"'
cp "$T/allow.pub" "$R/tools/leak-check.allow"
check "local in der privaten Ausnahmedatei: gilt" 'PAT=$T/pat:$T/pat2; LEAK_ALLOW_FILE=$T/allow.priv; export LEAK_ALLOW_FILE; lc; r=$?; unset LEAK_ALLOW_FILE; [ "$(cat "$T/rc")" = 0 ]'
check "eine Musterdatei fehlt: Warnung, kein Bestehen" 'PAT=$T/pat:$T/fehlt; printf "x\n" > "$R/a.txt"; lc; rc 2 && grep -q "WARNING" "$T/out"'
check "ungültiges Muster: gemeldet mit Zeile, ohne Wert" 'printf "geheim(\n" > "$T/bad"; PAT=$T/bad; lc; grep -q "invalid pattern in .*line 1" "$T/out" && ! grep -q geheim "$T/out"'

# Geschichte: entfernter Fund, Commit-Text, Identität, Zeitzone, Merge, Tag
printf 'room wolkenstube\n' > "$R/a.txt"; git -C "$R" commit -qam leak; printf 'x\n' > "$R/a.txt"; git -C "$R" commit -qam fix
check "Baum sauber nach dem Entfernen" 'PAT=$T/pat; lc; rc 0'
check "Geschichte: alter Fund gemeldet" 'PAT=$T/pat; lc --history base..HEAD; rc 1 && grep -q "^local	a.txt@" "$T/out"'
check "Geschichte nur bis base: sauber" 'PAT=$T/pat; lc --history base; rc 0'
git -C "$R" tag clean
git -C "$R" commit -q --allow-empty -m "fix for $IPV"
check "Commit-Text gemeldet" 'lc --history clean..HEAD; rc 1 && grep -q "message:1" "$T/out"'
git -C "$R" tag msg; GIT_AUTHOR_NAME=Jemand GIT_AUTHOR_EMAIL=jemand@example.org git -C "$R" commit -q --allow-empty -m x
check "fremde Identität gemeldet" 'lc --history msg..HEAD; rc 1 && grep -q "^identity	commit .* author$" "$T/out"'
git -C "$R" tag who; GIT_COMMITTER_DATE="2026-01-01T07:00:00-0500" git -C "$R" commit -q --allow-empty -m x
check "Zeitzone außer +0000 gemeldet" 'lc --history who..HEAD; rc 1 && grep -q "^date	commit .* committer$" "$T/out"'
git -C "$R" tag zone; git -C "$R" checkout -qb seite; printf 'a\n' > "$R/s.txt"; git -C "$R" add s.txt; git -C "$R" commit -qm s
git -C "$R" checkout -q -; git -C "$R" merge -q --no-ff --no-commit seite; printf 'mac %s\n' "3c:5f:01:aa:12"":80" > "$R/m.txt"
git -C "$R" add m.txt; git -C "$R" commit -qm merge; git -C "$R" rm -q m.txt; git -C "$R" commit -qm weg
check "nur im Merge hinzugefügt: gemeldet" 'lc --history zone..HEAD; rc 1 && grep -q "^mac	m.txt@" "$T/out"'
git -C "$R" tag -a -m "release" rel HEAD
GIT_COMMITTER_DATE="2026-01-01T07:00:00-0500" git -C "$R" tag -a -m "x" spaet HEAD
check "Tag mit Zeitzone außer +0000 gemeldet" 'lc --history --all; rc 1 && grep -q "^date	tag .* tagger$" "$T/out"'
# name: der frühere Projektname (ohne Groß-/Kleinschreibung) nur mit Ausnahme (Dank, Geschichte, Übergang)
OLDN="Leucht""feuer"
git -C "$R" checkout -q -B names; printf 'by %s\n' "$OLDN" > "$R/n.txt"; git -C "$R" add n.txt
check "früherer Name gemeldet" 'lc; rc 1 && grep -q "^name	n.txt:1$" "$T/out"'
printf 'see /data/%s/x\n' "$(printf %s "$OLDN" | tr A-Z a-z)" > "$R/n.txt"; git -C "$R" add n.txt
check "auch klein geschrieben" 'lc; rc 1 && grep -q "^name	n.txt:1$" "$T/out"'
check "Ausnahme für die Zeile" '(cd "$R" && bash tools/leak-check.sh --allow-entry name n.txt:1) >> "$R/tools/leak-check.allow"; lc; rc 0'
printf 'x\n' > "$R/$OLDN.txt"; git -C "$R" add -A
check "im Dateinamen gemeldet" 'lc; rc 1 && grep -q "^name	$OLDN.txt (name)$" "$T/out"'
exit $fail
