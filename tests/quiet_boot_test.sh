#!/bin/sh
# Leiser Start (targets/invoke/target.sh, device/afterparty/hook.sh): nach einem Neustart, den die Firmware selbst
# auslöst, oder um einen Neustart von podium herum Startklang (Stille gleicher Länge, Kopf bleibt) und Startanimation
# (dunkle Bilder) einhängen, nach der Frist wieder aushängen. mount, umount und /proc/mounts sind nachgebildet.
#   sh tests/quiet_boot_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p $T/d $T/r $T/bin $T/sys
export AFTERPARTY_DIR=$T/d AFTERPARTY_RUN=$T/r HOOK_LIB=1 PROC_MOUNTS=$T/mounts UPTIME_FILE=$T/uptime
: > $T/mounts; echo "40.00 10.00" > $T/uptime
cat > $T/bin/mount <<'S'
#!/bin/sh
[ "$1" = --bind ] && echo "tmpfs $3 tmpfs rw 0 0" >> "$PROC_MOUNTS"; echo "mount $*" >> "$PROC_MOUNTS.log"
S
cat > $T/bin/umount <<'S'
#!/bin/sh
awk -v m="$1" '$2 == m && !d {d = 1; next} {print}' "$PROC_MOUNTS" > "$PROC_MOUNTS.n"; mv "$PROC_MOUNTS.n" "$PROC_MOUNTS"; echo "umount $*" >> "$PROC_MOUNTS.log"
S
chmod 755 $T/bin/*; export PATH=$T/bin:$PATH
# Klang: WAV mit Kopf (RIFF ... data) und Daten ungleich null; Animation: Bilder ungleich null
{ printf 'RIFF\044\000\000\000WAVEfmt \020\000\000\000\001\000\001\000\042\126\000\000\104\254\000\000\002\000\020\000data\020\000\000\000'
  printf '\001\002\003\004\005\006\007\010\011\012\013\014\015\016\017\020'; } > $T/sys/S_311.wav
printf '\011\010\007\006\005\004\003\002\001' > $T/sys/L_311.bin
printf 'kein wav' > $T/sys/S_kaputt.wav
. "$ROOT/device/afterparty/hook.sh"
. "$ROOT/targets/invoke/target.sh"
QUIET_FILES="$T/sys/S_311.wav $T/sys/L_311.bin $T/sys/S_kaputt.wav"
q=$T/r/afterparty-quiet
mkdir $T/planted; echo 1 > $T/planted/until; : > $T/planted/before; ln -s $T/planted $q
target_quiet_tick
check "a folder that is not ours: not used, nothing written" '[ -e $T/planted/until ] && [ ! -e $T/planted/checked ]'
target_quiet_on 600
q=$T/r/afterparty-quiet
check "a folder that is not ours: moved aside, own one made" '[ -d $q ] && [ ! -L $q ] && [ "$(cat $T/planted/until)" = 1 ]'
check "Klang: gleiche Länge, Kopf bleibt, Daten still" '[ "$(wc -c < $q/S_311.wav)" = 60 ] && cmp -s -n 44 $q/S_311.wav $T/sys/S_311.wav &&
  [ "$(tail -c 16 $q/S_311.wav | od -A n -t x1 | tr -d " \n")" = 00000000000000000000000000000000 ]'
check "Animation: gleiche Länge, dunkel" '[ "$(wc -c < $q/L_311.bin)" = 9 ] && [ "$(od -A n -t x1 $q/L_311.bin | tr -d " \n")" = 000000000000000000 ]'
check "beide eingehängt, WAV ohne Kopf nicht" 'grep -q " $T/sys/S_311.wav " $T/mounts && grep -q " $T/sys/L_311.bin " $T/mounts && ! grep -q S_kaputt $T/mounts'
check "Frist: Laufzeit + 600" '[ "$(cat $q/until)" = 640 ]'
target_quiet_on 600
check "zweimal: nicht doppelt eingehängt" '[ "$(grep -c " $T/sys/S_311.wav " $T/mounts)" = 1 ]'
echo "500.00 10.00" > $T/uptime; target_quiet_tick
check "vor der Frist: bleibt" 'grep -q " $T/sys/S_311.wav " $T/mounts'
echo "641.00 10.00" > $T/uptime; target_quiet_tick
check "nach der Frist: ausgehängt" '! grep -q "S_311\|L_311" $T/mounts && [ ! -e $q/until ]'
# Hook: Merker auf dem Datenspeicher -> leiser Start, Merker weg (der Start danach ist wieder normal)
: > $T/d/quiet-boot; echo "30.00 1.00" > $T/uptime
quiet_boot
check "Merker: leiser Start, Merker gelöscht" 'grep -q " $T/sys/S_311.wav " $T/mounts && [ ! -e $T/d/quiet-boot ] && grep -q "Quiet start" $T/d/hook.log'
target_quiet_off; : > $T/mounts.log
quiet_boot
check "ohne Merker: nichts" '[ ! -s $T/mounts.log ]'
check "Schleife: Frist geprüft" 'grep -q "target_quiet_tick" "$ROOT/targets/invoke/target.sh" && sed -n "/^target_tick(){/,/^}/p" "$ROOT/targets/invoke/target.sh" | grep -q target_quiet_tick'
check "Hook: quiet_boot vor der Schleife" 'awk "/^quiet_boot\$/{q=NR} /^while :; do/{w=NR} END{exit !(q && q<w)}" "$ROOT/device/afterparty/hook.sh"'
# Kontrolle: hat audio-ui den Startklang vor dem Einhängen gespielt (verpasst) oder danach (still)? Aus logcat, einmal
# je leisem Start. Nach Reihenfolge, nicht nach Uhrzeit: beim Gerätestart läuft die Uhr noch nicht (12-31 19:00).
cat > $T/bin/logcat <<'S'
#!/bin/sh
cat "$LOGCAT_FILE"
S
cat > $T/bin/date <<'S'
#!/bin/sh
echo "12-31 19:00:20"
S
chmod 755 $T/bin/logcat $T/bin/date; export LOGCAT_FILE=$T/logcat.txt; hash -r
A='12-20 12:39:31.100 I/audio-ui(  900): MSU, SOUND: S_311_d_pluggedin'
B='12-20 12:39:57.526 I/audio-ui( 2279): MSU, SOUND: S_311_d_pluggedin'
C='12-20 14:02:10.004 I/audio-ui( 3310): MSU, SOUND: S_311_d_pluggedin'
target_quiet_off; : > $T/d/hook.log; : > $T/logcat.txt; echo "100.00 1.00" > $T/uptime; target_quiet_on 600 boot
target_quiet_check
check "noch kein Klang: nichts gemeldet" '[ ! -s $T/d/hook.log ]'
printf '%s\n' "$B" > $T/logcat.txt
target_quiet_check
check "Klang nach dem Einhängen, Uhr beim Einhängen falsch: still gespielt" 'grep -q "Quiet start: start sound played silenced (12-20 12:39:57)" $T/d/hook.log && ! grep -q missed $T/d/hook.log'
target_quiet_check
check "nur einmal gemeldet" '[ "$(grep -c "Quiet start" $T/d/hook.log)" = 1 ]'
target_quiet_off; : > $T/d/hook.log; printf '%s\n' "$A" > $T/logcat.txt; target_quiet_on 600 boot
printf '%s\n' "$A" "$B" > $T/logcat.txt
target_quiet_check
check "Klang vor dem Einhängen: als verpasst gemeldet" 'grep -q "Quiet start missed: start sound played before the overlay (12-20 12:39:31)" $T/d/hook.log'
target_quiet_off; : > $T/d/hook.log; target_quiet_on 600
target_quiet_check
check "Update-Neustart: ältere Klänge (vom Start) zählen nicht" '[ ! -s $T/d/hook.log ]'
printf '%s\n' "$A" "$B" "$C" > $T/logcat.txt
target_quiet_check
check "Update-Neustart: neuer Klang still gespielt" '! grep -q missed $T/d/hook.log && grep -q "played silenced (12-20 14:02:10)" $T/d/hook.log'
target_quiet_off; : > $T/d/hook.log; printf '%s\n' "$A" "$B" > $T/logcat.txt; target_quiet_on 600
printf '%s\n' "$C" > $T/logcat.txt
target_quiet_check
check "logcat übergelaufen: neuer Klang trotzdem erkannt" 'grep -q "played silenced (12-20 14:02:10)" $T/d/hook.log'
check "Frist prüft auch" 'sed -n "/^target_quiet_tick(){/,/^}/p" "$ROOT/targets/invoke/target.sh" | grep -q target_quiet_check'
rm -f $T/bin/date; hash -r

# Update mit geänderter podium.conf: podium startet neu, vorher leise (Einhängen vor "stop podium")
target_quiet_off; : > $T/mounts.log
printf '#!/bin/sh\necho "$(basename $0) $*" >> "$PROC_MOUNTS.log"\n' > $T/bin/stop; cp $T/bin/stop $T/bin/start; chmod 755 $T/bin/stop $T/bin/start
echo "tmpfs /etc/podium/podium.conf tmpfs rw 0 0" >> $T/mounts; echo 1 > $T/r/afterparty-podium-changed
sleep(){ :; }; target_update_restart; unset -f sleep
check "podium-Neustart: erst leise, dann stop/start" 'awk "/^mount .*S_311/{m=NR} /^stop podium/{s=NR} /^start podium/{t=NR} END{exit !(m && m<s && s<t)}" $T/mounts.log'
exit $fail
