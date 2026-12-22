#!/usr/bin/env bash
# Dauerlauf (Soak) von sendspin-cli auf einem echten Invoke, Schritt der Release-Checkliste (FORK_NOTES.md,
# Abschnitt sendspin-cpp-cli). Läuft auf dem eigenen Rechner und fragt den Lautsprecher jede Minute über SSH ab.
#   tools/soak-sendspin.sh [--hours 4] [--restarts 4] [--out DIR] <ssh-ziel> [ssh-optionen ...]
#   z. B. tools/soak-sendspin.sh root@invoke.local -i ~/.ssh/invoke_key
# Vorher: das neue Release auf dem Lautsprecher, Wiedergabe einer langen Playlist über Sendspin gestartet und am
# Server stumm oder leise gestellt. Das Skript startet sendspin-cli --restarts-mal neu (gleichmäßig verteilt, wie der
# Dienstverwalter es tut) und prüft am Ende die Kriterien P1-P6 (Ausgabe: DIR/result.txt; Exit 0 nur, wenn alle
# bestehen). Zeilen mit Pairing-Token oder PSK aus dem Protokoll werden nicht übernommen.
set -euo pipefail
HOURS=4 RESTARTS=4 OUT=""
while [ $# -gt 0 ]; do
  case $1 in
    --hours) HOURS=${2:?}; shift 2 ;;
    --restarts) RESTARTS=${2:?}; shift 2 ;;
    --out) OUT=${2:?}; shift 2 ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;;
    *) break ;;
  esac
done
[ $# -ge 1 ] || { sed -n '2,9p' "$0" >&2; exit 2; }
SSH=(ssh -o BatchMode=yes -o ConnectTimeout=10 "${@:2}" "$1")
OUT=${OUT:-soak-$(date +%Y%m%d-%H%M%S)}
mkdir -p "$OUT"

# Auf dem Lautsprecher: eine Messung und die neuen Zeilen des sendspin-Protokolls ab Offset $1
PROBE='L=/data/afterparty/log/sendspin.log; o=$1
p=$(pidof sendspin-cli | cut -d" " -f1)
rss=$(awk "/^VmRSS/{print \$2}" /proc/$p/status 2>/dev/null)
pcm=0; cat /proc/asound/card*/pcm*p/sub*/status 2>/dev/null | grep -q "state: RUNNING" && pcm=1
echo "M pid=${p:-none} rss=${rss:-0} pcm=$pcm"
s=$(wc -c < $L)
if [ "$s" -lt "$o" ]; then tail -c +$((o+1)) $L.1 2>/dev/null | sed "s|^|L |"; o=0; fi
tail -c +$((o+1)) $L | head -c $((s-o)) | grep -v -i "psk\|pairing token\|pair-token" | sed "s|^|L |"
echo "O $s"'

off=0
# start_offset: Abfragen beginnen am Ende des vorhandenen Protokolls; Zeilen von vor dem Lauf zählen nicht
start_offset() {
  off=$("${SSH[@]}" 'wc -c < /data/afterparty/log/sendspin.log' 2>/dev/null || echo 0)
  off=${off//[!0-9]/}; off=${off:-0}
}
# probe: eine Messung -> metrics.tsv (Epoche pid rss pcm), Protokollzeilen -> log.txt (Epoche Zeile)
probe() {
  local t r
  t=$(date +%s)
  if ! r=$("${SSH[@]}" "sh -s $off" <<<"$PROBE" 2>&1); then echo "$t ssh-fail" >> "$OUT/metrics.tsv"; return 1; fi
  echo "$r" | awk -v t="$t" '$1=="M" {split($2,a,"=");split($3,b,"=");split($4,c,"="); print t, a[2], b[2], c[2]}' \
    >> "$OUT/metrics.tsv"
  echo "$r" | sed -n "s|^L |$t |p" >> "$OUT/log.txt"
  off=$(echo "$r" | awk '$1=="O" {print $2}')
  off=${off:-0}
  echo "$r" | awk '$1=="M"'
}

# restart <n>: sendspin-cli neu starten wie der Dienstverwalter, dann Sekunden bis zum neuen Prozess und bis die
# Wiedergabe wieder läuft (höchstens 180 s) -> restarts.tsv
restart() {
  local t0 m p0 back=- play=- i
  t0=$(date +%s)
  p0=$("${SSH[@]}" 'p=$(cat /run/afterparty-svc-sendspin.pid); touch /run/afterparty-svc-sendspin.expected; kill $p; echo $p')
  for i in $(seq 1 36); do
    sleep 5
    # nicht in $(...): probe muss den Offset im eigenen Prozess weiterzählen
    probe > "$OUT/.probe" || continue
    m=$(cat "$OUT/.probe")
    [ "$back" = - ] && ! echo "$m" | grep -q "pid=none\|pid=$p0 " && back=$(( $(date +%s) - t0 ))
    [ "$back" != - ] && echo "$m" | grep -q "pcm=1" && { play=$(( $(date +%s) - t0 )); break; }
  done
  echo "$t0 $1 $back $play" >> "$OUT/restarts.tsv"
  echo "restart $1: client back after ${back}s, playback after ${play}s"
}

run_soak() {
  local start end next k=1 step
  start=$(date +%s); end=$(( start + HOURS * 3600 )); step=$(( HOURS * 3600 / (RESTARTS + 1) ))
  next=$(( start + step ))
  : > "$OUT/metrics.tsv"; : > "$OUT/log.txt"; : > "$OUT/restarts.tsv"
  start_offset
  probe > /dev/null || true
  echo "soak: $HOURS h, $RESTARTS restarts, results in $OUT"
  while [ "$(date +%s)" -lt "$end" ]; do
    if [ "$k" -le "$RESTARTS" ] && [ "$(date +%s)" -ge "$next" ]; then
      restart "$k"; k=$((k+1)); next=$(( start + k * step ))
    fi
    probe > /dev/null || true
    sleep 60
  done
}

# evaluate: Kriterien P1-P6 aus metrics.tsv, log.txt, restarts.tsv. In einem Fenster von 150 s nach jedem
# erzwungenen Neustart zählen Takt-Fehler, Pausen und der neue Prozess nicht.
evaluate() {
  awk -v rf="$OUT/restarts.tsv" -v lf="$OUT/log.txt" -v n="$RESTARTS" '
    function inwin(t,  i) { for (i = 1; i <= nr; i++) if (t >= rt[i] && t <= rt[i] + 150) return 1; return 0 }
    BEGIN {
      while ((getline l < rf) > 0) { split(l, a, " "); nr++; rt[nr] = a[1]; back[nr] = a[3]; play[nr] = a[4] }
      while ((getline l < lf) > 0) { split(l, a, " ")
        if (l ~ /Lost sync|underrun/ && !inwin(a[1])) { glitch++; if (glitch <= 5) gl = gl "\n    " substr(l, 1, 160) } }
    }
    $2 == "ssh-fail" { sshf++; next }
    { s++; if (!inwin($1)) { w++; if ($4 == 1) run++; if (pid != "" && $2 != pid) own++ }
      pid = $2; if (first == "") first = $1
      if ($1 - first <= 1800) rss0 = $3; rss1 = $3 }
    END {
      ok = 1; slow = 0
      for (i = 1; i <= nr; i++) if (back[i] == "-" || back[i] > 60 || play[i] == "-" || play[i] > 180) slow++
      r(glitch == 0, sprintf("P1 no Lost sync or underrun outside restart windows: %d%s", glitch, gl))
      r(nr == n && slow == 0, sprintf("P2 %d/%d forced restarts: client back <= 60 s and playback <= 180 s (failed: %d)", nr, n, slow))
      r(own == 0, sprintf("P3 no restart of sendspin-cli on its own: %d", own))
      r(sshf == 0, sprintf("P4 speaker reachable over SSH at every sample: %d failures", sshf))
      r(w > 0 && run >= 0.99 * w, sprintf("P5 playback running in >= 99%% of samples outside restart windows: %d/%d", run, w))
      r(rss1 <= rss0 + 1024, sprintf("P6 no memory growth: RSS %d KiB after 30 min, %d KiB at end (limit +1024)", rss0, rss1))
      print (ok ? "SOAK PASSED" : "SOAK FAILED"); exit !ok
    }
    function r(c, msg) { print (c ? "pass  " : "FAIL  ") msg; if (!c) ok = 0 }
  ' "$OUT/metrics.tsv"
}

# SOAK_LIB=1: nur die Funktionen laden (Test)
if [ "${SOAK_LIB:-}" = 1 ]; then : > "$OUT/metrics.tsv"; : > "$OUT/log.txt"; : > "$OUT/restarts.tsv"; return 0; fi
if [ "${SOAK_EVALUATE_ONLY:-}" = 1 ]; then evaluate | tee "$OUT/result.txt"; exit "${PIPESTATUS[0]}"; fi
"${SSH[@]}" 'pidof sendspin-cli >/dev/null && cat /data/afterparty/VERSION' > "$OUT/version.txt" \
  || { echo "sendspin-cli is not running on $1 (SENDSPIN_SERVER set? release installed?)" >&2; exit 1; }
echo "version on the speaker: $(cat "$OUT/version.txt")"
run_soak
evaluate | tee "$OUT/result.txt"; exit "${PIPESTATUS[0]}"
