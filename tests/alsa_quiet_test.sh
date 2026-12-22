#!/bin/sh
# alsa-quiet: führt den Befehl unter derselben PID aus (exec) und lässt aus seiner Fehlerausgabe nur die Zeilen weg,
# die die ALSA-Bibliothek des Invoke bei jedem 101. Mischvorgang des dmix ausgibt (keine Warnung, ~2 Zeilen/s).
# "Difference too close" (fast leerer Puffer) und alles andere bleibt.
# SH="busybox sh" prüft mit der Shell des Geräts.
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
Q=$ROOT/device/afterparty/bin/alsa-quiet
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
cat > "$T/player" <<'P'
#!/bin/sh
echo $$ > "$1"
echo "stdout bleibt"
echo "dmix<afterparty_sink>: Mix 256 at 2048. Slave hw ptr 484947200, appl ptr 484947968. Difference 768. Start-threshold: 512" >&2
echo "dmix<afterparty_sink>: Mix 256 at 0. Slave hw ptr 1, appl ptr 2. Difference too close 128. Start-threshold: 512" >&2
echo "ALSA lib pcm.c: echter Fehler" >&2
echo "I cli: Pairing token: SP:0ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGH ende" >&2
echo "Pairing token: SP:1ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGH auf stdout"
echo "altes Alphabet: SP:09ZX8100ABCDEFGHIJ8899KLMNOPQRSTUVWXYZ01" >&2
printf 'ohne Zeilenende' >&2
P
chmod 755 "$T/player"
${SH:-sh} "$Q" "$T/player" "$T/pid" > "$T/out" 2> "$T/err" &
bg=$!
wait $bg
sleep 0.3   # der Filter schreibt nach dem Ende des Befehls noch zu Ende
fail=0
[ "$(cat "$T/pid")" = "$bg" ] || { echo "FEHLER: andere PID ($(cat "$T/pid") statt $bg), exec fehlt"; fail=1; }
grep -q "stdout bleibt" "$T/out" || { echo "FEHLER: Standardausgabe fehlt"; fail=1; }
grep -q "Difference 768" "$T/err" && { echo "FEHLER: Mischprotokoll nicht entfernt"; fail=1; }
grep -q "Difference too close" "$T/err" || { echo "FEHLER: Warnung \"too close\" verschluckt"; fail=1; }
grep -q "echter Fehler" "$T/err" || { echo "FEHLER: andere Fehlerausgabe verschluckt"; fail=1; }
grep -q "ohne Zeilenende" "$T/err" || { echo "FEHLER: letzte Zeile ohne Zeilenende verloren"; fail=1; }
# Pairing-Token (SP:, Version, base32) nie ins Protokoll, auch nicht über die Standardausgabe (-a)
grep -q "SP:0ABCDEFGH\|SP:09ZX" "$T/err" && { echo "FEHLER: Pairing-Token in der Fehlerausgabe"; fail=1; }
grep -q "pairing token removed" "$T/err" || { echo "FEHLER: Hinweis statt Token fehlt"; fail=1; }
${SH:-sh} "$Q" -a "$T/player" "$T/pid" > "$T/out" 2> "$T/err"
sleep 0.3
grep -q "SP:1ABCDEFGH" "$T/out" "$T/err" && { echo "FEHLER: Pairing-Token über die Standardausgabe (-a)"; fail=1; }
grep -q "stdout bleibt" "$T/err" || { echo "FEHLER: -a: Standardausgabe nicht im Protokoll"; fail=1; }
ls /tmp/alsa-quiet.* >/dev/null 2>&1 && { echo "FEHLER: FIFO liegen geblieben: $(ls /tmp/alsa-quiet.*)"; fail=1; }
# ALSA_QUIET_UID (Befehl gibt Rechte ab und öffnet /proc/self/fd/2 neu): die FIFO wechselt den Besitzer erst, wenn
# sie keinen Pfad mehr hat, über den root sie öffnen könnte (sonst legte der Benutzer dort einen Symlink an)
mkdir -p "$T/tmp" "$T/sbin"
printf '#!/bin/sh\necho "$*" > "%s/chown"; ls -A "%s/tmp" > "%s/tmp-at-chown"\n' "$T" "$T" "$T" > "$T/sbin/chown"
printf '#!/bin/sh\necho neu-geoeffnet > /proc/self/fd/2\n' > "$T/reopen"; chmod 755 "$T/sbin/chown" "$T/reopen"
PATH="$T/sbin:$PATH" TMPDIR="$T/tmp" ALSA_QUIET_UID=10952 ${SH:-sh} "$Q" "$T/reopen" > "$T/out" 2> "$T/err" &
wait $!; sleep 0.3
case $(cat "$T/chown" 2>/dev/null) in "10952 /proc/"*/fd/*) ;; *) echo "FEHLER: chown nicht über den Deskriptor: $(cat "$T/chown" 2>/dev/null)"; fail=1 ;; esac
[ -e "$T/tmp-at-chown" ] && [ ! -s "$T/tmp-at-chown" ] || { echo "FEHLER: beim chown lag noch ein Pfad: $(cat "$T/tmp-at-chown" 2>/dev/null)"; fail=1; }
[ -z "$(ls -A "$T/tmp")" ] || { echo "FEHLER: in TMPDIR liegen geblieben: $(ls -A "$T/tmp")"; fail=1; }
grep -q neu-geoeffnet "$T/err" || { echo "FEHLER: /proc/self/fd/2 neu geöffnet geht nicht durch den Filter"; fail=1; }
# ohne Befehl: Fehler, nicht hängen
if ${SH:-sh} "$Q" >/dev/null 2>&1; then echo "FEHLER: ohne Befehl kein Fehler"; fail=1; fi
[ $fail = 0 ] && echo "alsa-quiet: ok"
exit $fail
