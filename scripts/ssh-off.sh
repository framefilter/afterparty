# shellcheck shell=bash disable=SC2154
# SSH nach der Erstinstallation ausschalten; von install.sh eingebunden, setzt LOGIN für den letzten Bildschirm.
# Benutzt SSH_OFF, RESULT, DRY, KEY, IP und sshd aus install.sh.
# Zuletzt, und nur wenn alles geprüft ist: mit Problemen bleibt der Weg zum Nachsehen offen.
LOGIN=$(t "Log in: ssh -i ${KEY%.pub} root@$IP   (settings: /data/afterparty/config, logs: /data/afterparty/log/)" \
          "Anmelden: ssh -i ${KEY%.pub} root@$IP   (Einstellungen: /data/afterparty/config, Logs: /data/afterparty/log/)")
if [ $SSH_OFF = 1 ] && [ $RESULT = ok ] && [ $DRY = 0 ]; then
  if sshd 'f=/data/afterparty/config; grep -v "^SSH=" $f > $f.new && echo "SSH=\"off\"" >> $f.new && chmod 600 $f.new && mv $f.new $f && rm -f /data/afterparty/first-install'; then
    ok "SSH goes off within half a minute: nobody can log in over the network then" "SSH geht binnen einer halben Minute aus: Danach kann sich niemand übers Netz anmelden"
    LOGIN=$(t "SSH (command line) is off. You need it only for updates with install.sh and for uninstall.sh: switch it on in Home Assistant
(SSH) or on the web page (System > Access & logs)." \
              "SSH (Kommandozeile) ist aus. Nötig ist es nur für Updates mit install.sh und für uninstall.sh: einschalten in Home
Assistant (SSH) oder auf der Weboberfläche (System > Zugang & Protokolle).")
  else warn "SSH could not be switched off: use the switch in Home Assistant or on the web page" "SSH ließ sich nicht ausschalten: den Schalter in Home Assistant oder auf der Weboberfläche nehmen"; fi
elif [ $SSH_OFF = 1 ] && [ $DRY = 0 ]; then
  LOGIN="$LOGIN
$(t "SSH stays on until the problems are solved. Then switch it off in Home Assistant (SSH) or on the web page (System > Access & logs)." \
     "SSH bleibt an, bis die Probleme gelöst sind. Danach in Home Assistant (SSH) oder auf der Weboberfläche (System > Zugang & Protokolle) ausschalten.")"
elif [ $SSH_OFF = keep ] && [ $DRY = 0 ]; then sshd 'rm -f /data/afterparty/first-install' || true
fi
