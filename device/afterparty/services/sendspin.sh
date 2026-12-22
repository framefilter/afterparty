#!/bin/sh
# title: Sendspin
# group: sendspin
# process: sendspin-player
# ports:
# requires: sendspin-player
# default: on
# uses: DEVICE_NAME SENDSPIN_SERVER
# Sendspin-Player (sendspin-go) für Music Assistant. Der Player verbindet sich selbst zum
# Server; mit SENDSPIN_SERVER in $AFTERPARTY_DIR/config fest "host:8927" (mDNS-Suche klappt über manche
# Router zwischen WLAN und LAN nicht), sonst mDNS. Ausgabe über das ALSA-Standardgerät, das asound-music.conf mit
# AFTERPARTY_SRC=sendspin auf "afterparty_sendspin" (Quellen-Regler) legt; höchstens 48 kHz/24 bit anbieten (DSP läuft mit 48 kHz, spart Resampling).
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
export ALSA_CONFIG=$D/asound-music.conf AFTERPARTY_SRC=sendspin
# Wechsel des Players: sendspin-cli meldet sich mit einer anderen Kennung (aus dem eigenen Schlüssel). Music Assistant
# 2.11 macht daraus einen zweiten Player, auch nach Warten; zusammenführen einmal von Hand (FORK_NOTES.md).
export HOME=$D/sendspin
mkdir -p "$HOME"
cd "$HOME" || exit 1
SERVER=""; [ -n "$SENDSPIN_SERVER" ] && SERVER="--server $SENDSPIN_SERVER"
  --max-sample-rate 48000 --max-bit-depth 24
