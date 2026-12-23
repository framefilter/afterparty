#!/bin/sh
# title: Weboberfläche (afterpartyd)
# title-en: Web interface (afterpartyd)
# group: core
# process: afterpartyd
# ports:
# requires: afterpartyd
# default: on
# afterpartyd: Weboberfläche (Port WEB_PORT, Standard 80; Passwort nur als Hash WEB_PASSWORD_HASH), WLAN-Wächter, Lautstärke-Abgleich,
# Webradio, Wecker, Timer, Tastenbelegung, Home-Assistant-Anbindung (ESPHome-API). Webradio über "afterparty_radio", Wecker-/Timertöne über "afterparty_music", Durchsagen über "afterparty_announce".
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
export ALSA_CONFIG=$D/asound-music.conf
. $D/config 2>/dev/null
exec afterpartyd -listen ":${WEB_PORT:-80}"
