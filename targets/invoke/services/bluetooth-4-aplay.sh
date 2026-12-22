#!/bin/sh
# title: Bluetooth-Wiedergabe
# title-en: Bluetooth playback
# group: bluetooth
# process: bluealsa-aplay
# ports:
# default: on
# Spielt die Bluetooth-Audiodaten über ALSA "afterparty_bluetooth" (Quellen-Regler, dann wie alle Musikdienste: Regler
# "Afterparty Music" -> dmix -> DSP) ab.
B=/data/afterparty/bluez
export LD_LIBRARY_PATH=$B/lib ALSA_CONFIG=/data/afterparty/asound-music.conf DBUS_SYSTEM_BUS_ADDRESS=unix:path=/run/dbus/system_bus_socket
sleep 10
exec /data/afterparty/bin/alsa-quiet $B/bin/bluealsa-aplay -D afterparty_bluetooth
