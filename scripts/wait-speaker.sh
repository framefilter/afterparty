#!/usr/bin/env bash
# Auf den Lautsprecher nach einem Neustart warten (per "source" geladen von install.sh, nach lib.sh). Der Router kann ihm
# dabei eine neue Adresse geben: dann wird er am Host-Schlüssel wiedergefunden, der vorher geprüft wurde.
# Benutzt und setzt IP; braucht sshd, SSH_ID, KNOWN und STAGE aus install.sh.

# known_key <Adresse>: gemerkte Host-Schlüssel dieser Adresse, je Zeile "<Art> <Schlüssel>"
known_key(){ ssh-keygen -F "$1" -f "$KNOWN" 2>/dev/null | awk '!/^#/ && NF>=3 {print $2" "$3}'; }

# Im eigenen Einrichtungsnetz hat jeder Lautsprecher dieselbe Adresse. Dort zählt deshalb jeder Host-Schlüssel, den
# dieser Rechner schon kennt (gleich unter welcher Adresse), und kein anderer: Das Netz ist offen, und ein nachgemachter
# Lautsprecher bekäme sonst die Einstellungen samt Passwörtern. Datei nur für diesen Lauf.
setup_known(){
  KNOWN=$STAGE/known_hosts; STRICT=yes
  awk -v ip="$IP" '!/^[#@]/ && NF>=3 {print ip" "$2" "$3}' "$KNOWN_USER" 2>/dev/null | sort -u > "$KNOWN" || true
}
# remember_key <Art Schlüssel>: für das nächste Mal, ohne Adresse
remember_key(){ mkdir -p "$(dirname "$KNOWN_USER")"; grep -qsF " $1" "$KNOWN_USER" || echo "afterparty-speaker $1" >> "$KNOWN_USER"; }
# setup_unknown: Zugang ginge, aber der Host-Schlüssel ist neu: nachfragen (ohne Terminal: Halt). 1: kein Zugang
setup_unknown(){
  local before=$KNOWN fp
  KNOWN=$STAGE/known.new; STRICT=accept-new; : > "$KNOWN"
  if ! sshd true 2>/dev/null; then KNOWN=$before; STRICT=yes; return 1; fi
  STRICT=yes; fp=$(ssh-keygen -lf "$KNOWN" | awk 'NR==1 {print $2}')
  warn "this computer does not know this speaker yet (host key $fp)" "dieser Rechner kennt diesen Lautsprecher noch nicht (Host-Schlüssel $fp)"
  ask_yn "Is it your speaker, and did you install it from another computer?" \
         "Ist es dein Lautsprecher, und hast du ihn von einem anderen Rechner aus installiert?" n \
    || die "stopped: unknown speaker, nothing was sent" "angehalten: unbekannter Lautsprecher, nichts gesendet"
  remember_key "$(awk 'NR==1 {print $2" "$3}' "$KNOWN")"
  export AFTERPARTY_KNOWN_HOSTS=$KNOWN
}

# ssh_hosts <Adresse>: Adressen im selben /24, an denen Port 22 offen ist
ssh_hosts(){
  local base=${1%.*} i
  for i in $(seq 1 254); do
    { timeout 1 bash -c "exec 3<>/dev/tcp/$base.$i/22" && echo "$base.$i"; } 2>/dev/null &
    [ $((i % 64)) = 0 ] && wait
  done
  wait
}

# find_moved: den Lautsprecher an einer anderen Adresse suchen. Es zählt nur der bekannte Host-Schlüssel (strikt, eigene
# Datei); bei jedem anderen Gerät bricht ssh vor der Anmeldung ab. Gefunden: IP gesetzt, neue Adresse in $KNOWN.
find_moved(){
  local keys ip k=$STAGE/known.speaker
  keys=$(known_key "$IP"); [ -n "$keys" ] || return 1
  printf '%s\n' "$keys" | sed 's/^/speaker /' > "$k"
  for ip in $(ssh_hosts "$IP"); do
    [ "$ip" != "$IP" ] || continue
    ssh -o BatchMode=yes -o ConnectTimeout=6 -o UserKnownHostsFile="\"$k\"" -o GlobalKnownHostsFile=/dev/null \
      -o HostKeyAlias=speaker -o StrictHostKeyChecking=yes "${SSH_ID[@]}" root@"$ip" true </dev/null >/dev/null 2>&1 || continue
    ssh-keygen -R "$ip" -f "$KNOWN" >/dev/null 2>&1 || true
    printf '%s\n' "$keys" | sed "s/^/$ip /" >> "$KNOWN"
    wait_line ""
    warn "the router gave the speaker a new address: $ip (before: $IP)" \
         "der Router hat dem Lautsprecher eine neue Adresse gegeben: $ip (vorher: $IP)"
    IP=$ip
    return 0
  done
  return 1
}

# wait_line <Text>: am Terminal eine Zeile, die sich erneuert; sonst (Protokoll) höchstens alle 30 s eine neue
WAIT_SHOWN=-30
wait_line(){
  if [ -t 1 ]; then printf '\r\033[K%s' "$1"
  elif [ -n "$1" ] && [ $((SECONDS - WAIT_SHOWN)) -ge 30 ]; then printf '%s\n' "$1"; WAIT_SHOWN=$SECONDS; fi
}
mmss(){ printf '%d:%02d' $(($1 / 60)) $(($1 % 60)); }

# wait_speaker <Grenze in s>: 0, sobald SSH antwortet (notfalls an einer neuen Adresse), 1 nach der Grenze
wait_speaker(){
  local limit=${AFTERPARTY_WAIT_LIMIT:-$1} t0=$SECONDS scan=${AFTERPARTY_SCAN_AFTER:-30} el
  WAIT_SHOWN=$((SECONDS - 30))
  [ "${SETUPNET:-0}" = 0 ] || info "Join the speaker's Wi-Fi \"HK Invoke_...\" again once it is back; your computer may have left it." \
    "Tritt dem WLAN „HK Invoke_...“ des Lautsprechers wieder bei, sobald es da ist; dein Rechner hat es vielleicht verlassen."
  while :; do
    el=$((SECONDS - t0))
    wait_line "$(t "  waiting for the speaker: $(mmss $el), at most $(mmss "$limit")" \
                   "  warte auf den Lautsprecher: $(mmss $el), höchstens $(mmss "$limit")")"
    if sshd true </dev/null 2>/dev/null; then wait_line ""; return 0; fi
    if [ "$el" -ge "$scan" ]; then find_moved && return 0; scan=$((SECONDS - t0 + 30)); fi
    [ $((SECONDS - t0)) -lt "$limit" ] || { wait_line ""; return 1; }
    sleep 5
  done
}
