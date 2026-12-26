#!/bin/sh
# title: Einrichtung über Bluetooth
# title-en: Setup over Bluetooth
# group: core
# process: afterpartyd
# ports:
# requires: afterpartyd
# default: on
# WLAN-Einrichtung aus Home Assistant oder vom Handy (Improv über Bluetooth, src/afterpartyd/improv.go), nur solange der
# Lautsprecher sein eigenes Einrichtungsnetz (192.168.43.1) offen hat. Sonst wartet hier nur diese Shell; das Programm
# prüft die genaue Adresse noch einmal (ein Handy-Hotspot benutzt denselben Bereich) und endet nach der Einrichtung.
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
c=; trap '[ -z "$c" ] || kill $c 2>/dev/null; wait; exit 0' TERM INT
said=
setup_net(){ grep -q '	002BA8C0	' ${ROUTES:-/proc/net/route} 2>/dev/null; }
nap(){ sleep ${BLE_WAIT:-10} & c=$!; wait $c; c=; }
while :; do
  if setup_net; then
    afterpartyd -ble-setup & c=$!; wait $c; r=$?; c=
    case $r in
      3) while setup_net; do nap; done ;; # beigetreten: erst wieder, wenn das Einrichtungsnetz weg war
      4) [ -n "$said" ] || echo "Setup over Bluetooth: this is not the speaker's own setup network, nothing offered"; said=1 ;;
    esac
  fi
  nap
done
