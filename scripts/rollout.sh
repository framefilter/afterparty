#!/usr/bin/env bash
# Rolls a signed release package out to several speakers, one after another: copy it over SSH, install it with
# "afterpartyd -update-file" (the same checks as the web interface: the speaker's update key, device, newer version,
# space), then wait until the speaker confirms the update (10 minutes without a failing service). Stops at the first
# speaker that refuses, rolls back or does not confirm; the remaining speakers stay untouched.
# Verteilt ein signiertes Release-Paket nacheinander auf mehrere Lautsprecher und wartet je Lautsprecher auf die
# Bestätigung des Updates; hält beim ersten Fehler an.
#
#   scripts/rollout.sh --package dist/afterparty-v1.2.3-invoke.tar.gz --key ~/.ssh/id_ed25519.pub 192.168.1.50 192.168.1.51
#   scripts/rollout.sh --package PKG --sign-key FILE --key KEY IP...   sign PKG first (writes PKG.sig)
#
# Options: --wait SECONDS  how long to wait for each confirmation (default 900)
#          --without-rollback  install even without space for the rollback copy (then no rollback; by hand only)
# Needs afterpartyd with -update-file on the speakers (otherwise update them once with install.sh).
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib.sh
PKG=""; KEY=""; SIGNKEY=""; WAIT=900; IPS=(); NOPREV=""
while [ $# -gt 0 ]; do
  case $1 in
    --package) PKG=$2; shift 2 ;;
    --key) KEY=$2; shift 2 ;;
    --sign-key) SIGNKEY=$2; shift 2 ;;
    --wait) WAIT=$2; shift 2 ;;
    --without-rollback) NOPREV=" -without-rollback"; shift ;;
    -h|--help) sed -n '2,15p' "$0"; exit 0 ;;
    -*) echo "unknown option: $1" >&2; exit 2 ;;
    *) IPS+=("$1"); shift ;;
  esac
done
[ -f "$PKG" ] && [ -n "$KEY" ] && [ ${#IPS[@]} -gt 0 ] || die "--package FILE, --key PUB and at least one speaker address are required" \
  "--package DATEI, --key PUB und mindestens eine Lautsprecher-Adresse sind nötig"
PKG=$(cd "$(dirname "$PKG")" && pwd)/$(basename "$PKG")
command -v go >/dev/null || die "Go is needed to check the package signature (scripts/verify-release.sh)" \
  "Go ist zum Prüfen der Paketsignatur nötig (scripts/verify-release.sh)"
base=$(basename "$PKG"); rest=${base#afterparty-}; rest=${rest%.tar.gz}
TARGET=${rest##*-}; VER=${rest%-"$TARGET"}
# Paketnamen wie make-release.sh: afterparty-<Version>-<Ziel>.tar.gz (generic-<arch> enthält selbst einen Bindestrich)
case $rest in *-generic-*) TARGET=generic-${rest##*-generic-}; VER=${rest%-generic-*} ;; esac
if [ ! -f "$PKG.sig" ]; then
  [ -n "$SIGNKEY" ] || die "$PKG.sig missing (sign with --sign-key FILE)" "$PKG.sig fehlt (signieren mit --sign-key DATEI)"
  (cd src/relsign && go run . sign "$SIGNKEY" "$PKG" "$VER" "$TARGET") || die "signing failed" "Signieren gescheitert"
  ok "signed $base ($VER, $TARGET)" "$base signiert ($VER, $TARGET)"
fi
if [ -f "${KEY%.pub}" ]; then ID=(-i "${KEY%.pub}" -o IdentitiesOnly=yes); else ID=(-i "$KEY" -o IdentitiesOnly=yes); fi
SSH=${ROLLOUT_SSH:-ssh}
DATA=${ROLLOUT_ROOT:-}/data TB=${ROLLOUT_ROOT:-}/tmp POLL=${ROLLOUT_POLL:-20}
case $base in *[!A-Za-z0-9._-]*) die "unusual package name $base" "ungewöhnlicher Paketname $base" ;; esac
S(){ local ip=$1; shift; $SSH -o BatchMode=yes -o ConnectTimeout=10 "${ID[@]}" root@"$ip" "$@"; }

# private_dir IP: neues Verzeichnis nur für root (mktemp -d, 0700) auf dem Lautsprecher; gibt den Pfad aus. Nie ein
# fester Pfad: dort könnte ein anderer Benutzer des Lautsprechers ein Verzeichnis oder einen Link angelegt haben.
private_dir(){
  local d
  d=$(S "$1" "umask 077; d=\$(mktemp -d $TB/afterparty-rollout.XXXXXX) && [ -d \"\$d\" ] && [ ! -L \"\$d\" ] && echo \"\$d\"" 2>/dev/null) || return 1
  case $d in "$TB"/afterparty-rollout.*[!A-Za-z0-9]*|"") return 1 ;; "$TB"/afterparty-rollout.??????*) printf '%s\n' "$d" ;; *) return 1 ;; esac
}

# layout IP: RD (Verzeichnis) und BIN (afterpartyd) des Lautsprechers. Ohne $DATA/afterparty (Installation von vor der
# Umbenennung, Dezember 2026) nimmt nur das Release davor das Update an: es zieht um.
layout(){
  RD=$DATA/afterparty BIN=$DATA/afterparty/bin/afterpartyd
  S "$1" "test -d $RD"
}

# rollout_one IP: installieren und auf die Bestätigung warten; Rückgabe 0 nur bei bestätigtem Update
rollout_one(){
  local ip=$1 cur pub sz free rt
  S "$ip" true || { warn "$ip: no SSH access" "$ip: kein SSH-Zugang"; return 1; }
  layout "$ip" || { warn "$ip: no $RD (installed before the rename): install.sh moves it, the update does not" "$ip: kein $RD (vor der Umbenennung installiert): install.sh zieht um, das Update nicht"; return 1; }
  cur=$(S "$ip" "cat $RD/VERSION" 2>/dev/null || true)
  if [ "$cur" = "$VER" ]; then ok "$ip: already $VER" "$ip: hat schon $VER"; return 0; fi
  if S "$ip" "test -e $RD/update-pending"; then warn "$ip: an earlier update is still being watched" "$ip: ein früheres Update ist noch unter Beobachtung"; return 1; fi
  pub=$(S "$ip" "sed -n 's/^UPDATE_PUBKEY=\"\\(.*\\)\"\$/\\1/p' $RD/config" 2>/dev/null || true)
  scripts/verify-release.sh "$pub" "$PKG" "$PKG.sig" "$TARGET" >/dev/null 2>&1 \
    || { warn "$ip: package not signed with this speaker's update key" "$ip: Paket nicht mit dem Update-Schlüssel dieses Lautsprechers signiert"; return 1; }
  sz=$(( $(stat -c %s "$PKG") / 1024 + 64 ))
  rt=$(private_dir "$ip") || { warn "$ip: cannot create a private directory in /tmp" "$ip: kein privates Verzeichnis in /tmp anlegbar"; return 1; }
  free=$(S "$ip" "df -k $rt | awk 'NR==2{print \$4}'" 2>/dev/null || echo 0)
  if [ "${free:-0}" -lt "$sz" ]; then
    S "$ip" "rm -rf -- $rt" || true
    warn "$ip: not enough room in /tmp (${free} KB free, ${sz} KB needed)" "$ip: zu wenig Platz in /tmp (${free} KB frei, ${sz} KB nötig)"; return 1
  fi
  if ! { S "$ip" "cat > $rt/$base" < "$PKG" && S "$ip" "cat > $rt/$base.sig" < "$PKG.sig" &&
         (cd "$(dirname "$PKG")" && sha256sum "$base" "$base.sig") | S "$ip" "cd $rt && sha256sum -c >/dev/null"; }; then
    S "$ip" "rm -rf -- $rt" || true
    warn "$ip: copying failed or the copy is damaged" "$ip: Kopieren gescheitert oder Kopie beschädigt"; return 1
  fi
  info "$ip: installing $VER (was ${cur:-?})" "$ip: installiere $VER (war ${cur:-?})"
  if ! S "$ip" "$BIN -update-file $rt/$base$NOPREV; rc=\$?; rm -rf -- $rt; exit \$rc"; then
    warn "$ip: update refused (see above)" "$ip: Update abgelehnt (siehe oben)"; return 1
  fi
  wait_confirm "$ip" "$cur"
}

# wait_confirm IP ALT: bis zu WAIT Sekunden, bis update-pending weg ist; dann muss VERSION stimmen und kein Rückfall da sein
wait_confirm(){
  local ip=$1 t=0 st
  info "$ip: waiting for the confirmation (up to $WAIT s)" "$ip: warte auf die Bestätigung (bis zu $WAIT s)"
  while [ "$t" -le "$WAIT" ]; do
    sleep "$POLL"; t=$((t + POLL))
    st=$(S "$ip" "if [ -e $RD/update-pending ]; then echo pending; elif [ -e $RD/update-rolledback ]; then echo rolledback; else cat $RD/VERSION; fi" 2>/dev/null || echo unreachable)
    case $st in
      pending|unreachable) continue ;;
      "$VER") ok "$ip: $VER confirmed" "$ip: $VER bestätigt"; return 0 ;;
      "$2") [ "$t" -lt 120 ] && continue   # apply-update.sh hat noch nicht begonnen
            warn "$ip: the update did not start" "$ip: das Update hat nicht begonnen"; return 1 ;;
      rolledback) warn "$ip: the speaker rolled the update back" "$ip: der Lautsprecher hat das Update zurückgenommen"; return 1 ;;
      *) warn "$ip: unexpected version $st after the update" "$ip: unerwartete Version $st nach dem Update"; return 1 ;;
    esac
  done
  warn "$ip: no confirmation within $WAIT s" "$ip: keine Bestätigung binnen $WAIT s"; return 1
}

n=0
for ip in "${IPS[@]}"; do
  say "$ip" "$ip"
  rollout_one "$ip" || die "stopped at $ip; not updated: ${IPS[*]:$((n + 1))}" "angehalten bei $ip; nicht aktualisiert: ${IPS[*]:$((n + 1))}"
  n=$((n + 1))
done
ok "all $n speakers run $VER" "alle $n Lautsprecher laufen mit $VER"
