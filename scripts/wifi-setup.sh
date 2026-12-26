#!/usr/bin/env bash
# Puts a freshly flashed Invoke into your home Wi-Fi. After flashing, the Invoke opens an unencrypted access point
# "HK Invoke_XXXXXX" (address 192.168.43.1). Connect this computer to that Wi-Fi first.
# Bringt einen frisch geflashten Invoke ins Heimnetz (zuerst den Rechner mit dem Zugangspunkt "HK Invoke_XXXXXX" verbinden).
#   scripts/wifi-setup.sh                      interactive
#   scripts/wifi-setup.sh "<SSID>" "<passphrase>"     (WPA2-PSK, 2.4 or 5 GHz)
#   scripts/wifi-setup.sh "<SSID>" --pass-file FILE   passphrase from the first line of FILE (not in the process list)
# Exit: 0 the speaker joins your Wi-Fi; 3 join its setup network again and run this once more; 1 anything else
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib.sh
SSID=${1:-}; PASS=${2:-}
if [ "$PASS" = --pass-file ]; then
  [ -f "${3:-}" ] || die "passphrase file ${3:-} not found" "Passphrase-Datei ${3:-} nicht gefunden"
  PASS=$(head -n 1 "$3")
fi
if [ -z "$SSID" ]; then
  note "Make sure this computer is connected to the Wi-Fi 'HK Invoke_XXXXXX' of the speaker (no password)." \
       "Der Rechner muss mit dem WLAN 'HK Invoke_XXXXXX' des Lautsprechers verbunden sein (ohne Passwort)."
  ask SSID "Name (SSID) of YOUR Wi-Fi" "Name (SSID) DEINES WLANs"
fi
if [ -z "$PASS" ]; then
  [ "$INTERACTIVE" = 1 ] && { read -r -s -p "$(t 'Wi-Fi passphrase (not shown): ' 'WLAN-Passphrase (wird nicht angezeigt): ')" PASS; echo; }
fi
[ -n "$SSID" ] && [ -n "$PASS" ] || die "SSID and passphrase are required" "SSID und Passphrase sind nötig"
# Passphrase über stdin an curl (nicht in der Prozessliste)
r=$(printf 'Passphrase=%s' "$(printf '%s' "$PASS" | python3 -I -c 'import sys,urllib.parse; print(urllib.parse.quote(sys.stdin.read(), safe=""), end="")')" |
    curl -sk -m 20 -X POST https://192.168.43.1/goform/HandleSACConfiguration \
      --data-urlencode "SSID=$SSID" --data "Security=WPA-PSK" --data @-) || r=""
case $r in
  *reconnect*)
    # der Zugangspunkt zieht zuerst auf den Kanal des Heimnetzes um und verliert dabei den Rechner
    info "The speaker has moved its setup network to another channel and is not in your Wi-Fi yet. Join the Wi-Fi
'HK Invoke_XXXXXX' again and run this script again with the same details." \
"Der Lautsprecher hat sein Einrichtungsnetz auf einen anderen Kanal verlegt und ist noch nicht in deinem WLAN. Den Rechner
wieder mit dem WLAN 'HK Invoke_XXXXXX' verbinden und dieses Skript noch einmal mit denselben Angaben starten."
    exit 3 ;;
  *continue*)
    info "Answer: $r. The speaker joins your Wi-Fi now. Put this computer back into your home network; the speaker's IP
address is in your router's device list." \
"Antwort: $r. Der Lautsprecher verbindet sich jetzt mit deinem WLAN. Rechner wieder ins Heimnetz; die IP des
Lautsprechers steht in der Geräteliste des Routers." ;;
  "") die "no answer from the speaker: is this computer in the Wi-Fi 'HK Invoke_XXXXXX'? If so, run this again" \
          "keine Antwort vom Lautsprecher: Ist der Rechner im WLAN 'HK Invoke_XXXXXX'? Wenn ja, noch einmal starten" ;;
  *) die "unexpected answer from the speaker: $r" "unerwartete Antwort vom Lautsprecher: $r" ;;
esac
