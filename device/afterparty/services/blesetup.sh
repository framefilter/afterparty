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
while :; do
  if grep -q '	002BA8C0	' ${ROUTES:-/proc/net/route} 2>/dev/null; then
    afterpartyd -ble-setup & c=$!; wait $c; c=
  fi
  sleep ${BLE_WAIT:-10} & c=$!; wait $c; c=
done
