#!/bin/sh
# title: Bluetooth-Wiedergabe
# title-en: Bluetooth playback
# group: bluetooth
# process: bluealsa-aplay
# ports:
# requires: bluealsa-aplay
# default: off
# Spielt die Bluetooth-Audiodaten über ALSA "afterparty_bluetooth" (Quellen-Regler, Klang, "Afterparty Music") ab.
D=${AFTERPARTY_DIR:-/opt/afterparty}; PATH=$D/bin:$PATH
export ALSA_CONFIG=$D/asound-music.conf
exec bluealsa-aplay -D afterparty_bluetooth
