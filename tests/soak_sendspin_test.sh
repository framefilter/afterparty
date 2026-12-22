#!/bin/sh
# Auswertung von tools/soak-sendspin.sh (Kriterien P1-P6) an erfundenen Messreihen, ohne Lautsprecher:
#   sh tests/soak_sendspin_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
# series <dir> [rss_ende]: 4 h Messungen jede Minute, Wiedergabe läuft, ein Neustart bei 3600 s (neue PID)
series() {
  mkdir -p "$1"; : > "$1/log.txt"
  awk -v e="${2:-3800}" 'BEGIN { for (t = 0; t <= 14400; t += 60) {
    pid = t < 3600 ? 100 : 200; pcm = (t >= 3600 && t < 3700) ? 0 : 1; rss = t < 7200 ? 3700 : e
    print 1000000 + t, pid, rss, pcm } }' > "$1/metrics.tsv"
  echo "1003600 1 12 30" > "$1/restarts.tsv"
  echo "1000100 I sendspin.client: Stream Started" >> "$1/log.txt"
}
ev() { SOAK_EVALUATE_ONLY=1 bash "$ROOT/tools/soak-sendspin.sh" --restarts 1 --out "$1" x > "$1/out" 2>&1; }

series "$T/ok"
check "saubere Reihe besteht" 'ev "$T/ok" && grep -q "SOAK PASSED" "$T/ok/out"'
series "$T/sync"; echo "1007000 W sendspin.sync: Lost sync" >> "$T/sync/log.txt"
check "Lost sync außerhalb des Neustartfensters: P1" '! ev "$T/sync" && grep -q "^FAIL  P1" "$T/sync/out"'
series "$T/win"; echo "1003660 W sendspin.sync: Lost sync" >> "$T/win/log.txt"
check "Lost sync im Neustartfenster zählt nicht" 'ev "$T/win"'
series "$T/slow"; echo "1003600 1 75 200" > "$T/slow/restarts.tsv"
check "langsamer Neustart: P2" '! ev "$T/slow" && grep -q "^FAIL  P2" "$T/slow/out"'
series "$T/own"; awk '$1 == 1010020 {$2 = 300} {print}' "$T/own/metrics.tsv" > "$T/x" && mv "$T/x" "$T/own/metrics.tsv"
check "eigener Neustart: P3" '! ev "$T/own" && grep -q "^FAIL  P3" "$T/own/out"'
series "$T/ssh"; echo "1012000 ssh-fail" >> "$T/ssh/metrics.tsv"
check "SSH-Ausfall: P4" '! ev "$T/ssh" && grep -q "^FAIL  P4" "$T/ssh/out"'
series "$T/pause"; awk '$1 > 1010000 && $1 < 1010400 {$4 = 0} {print}' "$T/pause/metrics.tsv" > "$T/x" && mv "$T/x" "$T/pause/metrics.tsv"
check "Wiedergabe steht: P5" '! ev "$T/pause" && grep -q "^FAIL  P5" "$T/pause/out"'
series "$T/leak" 6000
check "Speicher wächst: P6" '! ev "$T/leak" && grep -q "^FAIL  P6" "$T/leak/out"'
# Abfrage über eine ssh-Attrappe (führt den Befehl hier aus, /data und /run liegen in $T): die erste Abfrage beginnt
# am Ende des vorhandenen Protokolls (alte Zeilen gehören nicht zum Lauf), und während eines Neustarts geht der
# Offset weiter (jede Zeile genau einmal in log.txt).
mkdir -p "$T/bin" "$T/data/afterparty/log" "$T/run" "$T/p"
cat > "$T/bin/ssh" <<'SSH'
#!/bin/sh
for c; do :; done
r(){ sed -e "s|/data/afterparty|$SOAKT/data/afterparty|g" -e "s|/run/|$SOAKT/run/|g"; }
c=$(printf '%s' "$c" | r)
case "$c" in "sh -s"*) r | sh -c "$c" ;; *) sh -c "$c" < /dev/null ;; esac
SSH
chmod +x "$T/bin/ssh"; echo 4242 > "$T/run/afterparty-svc-sendspin.pid"
L="$T/data/afterparty/log/sendspin.log"
printf 'W sendspin.sync_task: Lost sync (alt, vor dem Lauf)\n' > "$L"
# Das Werkzeug ist bash: in bash laden; sleep 5 (Warten im Neustart) schreibt beim ersten Mal eine neue Zeile
SOAKT=$T PATH=$T/bin:$PATH SOAK_LIB=1 L=$L bash -c '. "$1" --out "$2" x
  sleep() { [ "$1" = 5 ] && [ -z "${once:-}" ] && { once=1; echo "W neu im Neustart" >> "$L"; }; return 0; }
  start_offset; probe >/dev/null; restart 1 >/dev/null; probe >/dev/null' _ "$ROOT/tools/soak-sendspin.sh" "$T/p" 2>"$T/p.err"
check "erste Abfrage: altes Protokoll nicht übernommen" '[ -f "$T/p/log.txt" ] && ! grep -q "alt, vor dem Lauf" "$T/p/log.txt"'
check "Neustart: neue Zeile genau einmal" '[ "$(grep -c "neu im Neustart" "$T/p/log.txt")" = 1 ]'
exit $fail
