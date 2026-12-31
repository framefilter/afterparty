#!/usr/bin/env bash
# Removes Afterparty again: autostart hook from /data/dnsmasq.conf, reboot. Afterwards the speaker behaves like
# the plain StockRoot firmware (adbd and the vendor's sshd on again, both let anyone in as root).
# Entfernt Afterparty wieder: Autostart-Haken aus /data/dnsmasq.conf, Neustart.
#   ./uninstall.sh                      interactive (asks what it needs)
#   ./uninstall.sh --non-interactive --ip IP --key ~/.ssh/id_ed25519.pub [--keep]
#   --keep   leaves /data/afterparty there (programs, settings, passwords, pairings, logs); anyone in your network can then read it
set -euo pipefail
cd "$(dirname "$0")"
. scripts/lib.sh
IP=""; KEY=""; PURGE=1
while [ $# -gt 0 ]; do
  case $1 in
    --ip) IP=$2; shift 2 ;; --key) KEY=$2; shift 2 ;; --purge) PURGE=1; shift ;; --keep) PURGE=0; shift ;;
    --non-interactive|--yes|-y) INTERACTIVE=0; shift ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;; *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
say "Remove Afterparty" "Afterparty entfernen"
info "This switches off the autostart hook and restarts the speaker. Afterwards the speaker is back to the plain StockRoot
firmware: the vendor's SSH server and the adb root shell on port 5555 are open again, and Harman's services (Cortana, OTA,
vendor Bluetooth) run again. Anyone in your network can then get in without a password. Settings, passwords and pairings
are deleted, so that nobody finds them there. In Home Assistant, remove the speaker and any access token you gave it." \
"Das schaltet den Autostart-Haken ab und startet den Lautsprecher neu. Danach ist er wieder die reine StockRoot-Firmware:
der SSH-Server des Herstellers und die adb-Root-Shell auf Port 5555 sind wieder offen, und die Harman-Dienste (Cortana, OTA,
Hersteller-Bluetooth) laufen wieder. Jeder im Netz kommt dann ohne Passwort hinein. Einstellungen, Passwörter und Kopplungen
werden gelöscht, damit sie dort niemand findet. In Home Assistant den Lautsprecher und ein ihm gegebenes Token entfernen."
[ -n "$IP" ] || ask IP "IP address of the speaker" "IP-Adresse des Lautsprechers"
[ -n "$IP" ] || die "--ip is missing" "--ip fehlt"
if [ -z "$KEY" ] && [ "$INTERACTIVE" = 1 ]; then choose_key; fi
[ -n "$KEY" ] || die "--key is missing" "--key fehlt"
if [ -f "${KEY%.pub}" ]; then ID=(-i "${KEY%.pub}" -o IdentitiesOnly=yes); else ID=(-i "$KEY" -o IdentitiesOnly=yes); fi
S(){ ssh -o BatchMode=yes -o ConnectTimeout=8 -o StrictHostKeyChecking=accept-new "${ID[@]}" root@"$IP" "$@"; }
S true || die "no SSH access to $IP" "kein SSH-Zugang zu $IP"
[ $PURGE = 1 ] || info "Settings, passwords and pairings stay on the speaker (--keep), readable for anyone in your network." \
  "Einstellungen, Passwörter und Kopplungen bleiben auf dem Lautsprecher (--keep), lesbar für jeden im Netz."
ask_yn "Remove Afterparty from $IP now?" "Afterparty jetzt von $IP entfernen?" y || die "aborted" "abgebrochen"
# ältere Installationen liegen noch unter /data/invoke (bis Oktober 2026)
S 'D=/data/afterparty; [ -d $D ] || D=/data/invoke
   touch $D/disable-hook
   if [ -f $D/dnsmasq.conf.orig ]; then cp $D/dnsmasq.conf.orig /data/dnsmasq.conf; rm -rf /data/afterparty-dns; echo "dnsmasq.conf restored"
   else sed -Ei "/(Afterparty|Invoke-Hack): Autostart-Haken/,\$d" /data/dnsmasq.conf; echo "hook removed from dnsmasq.conf"; fi'
if [ $PURGE = 1 ]; then S 'rm -rf /data/afterparty /data/afterparty-sendspin /data/invoke /data/invoke.alt; echo "/data/afterparty deleted"'; fi
info "Restarting ..." "Neustart ..."
# der Lautsprecher schließt die Verbindung beim Neustart nicht: ohne Grenze wartet ssh minutenlang
timeout 15 ssh -o BatchMode=yes -o ConnectTimeout=8 -o StrictHostKeyChecking=accept-new -o ServerAliveInterval=3 \
  -o ServerAliveCountMax=2 "${ID[@]}" root@"$IP" '/bin/reboot' </dev/null >/dev/null 2>&1 || true
info "Done. After the restart the speaker behaves like StockRoot (adb on port 5555 is open again!)." \
     "Fertig. Nach dem Neustart verhält sich das Gerät wie StockRoot (adb auf Port 5555 ist wieder offen!)."
