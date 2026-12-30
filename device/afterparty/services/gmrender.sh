#!/bin/sh
# title: UPnP/DLNA
# title-en: UPnP/DLNA
# group: upnp
# process: gmediarender
# ports: tcp 49494, udp 1900
# requires: gmediarender
# default: on
# uses: DEVICE_NAME UPNP_UID
# UPnP/DLNA-Renderer (gmrender-resurrect, GStreamer 1.10 des Geräts) -> ALSA "afterparty_upnp" (Quellen-Regler, asound-music.conf).
# Ports: 49494/tcp (HTTP/SOAP), 1900/udp (SSDP) – in $AFTERPARTY_DIR/ports.local freigegeben.
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
# UPnP-UUID aus der WLAN-MAC: pro Gerät eindeutig
MAC=$(tr -d : < /sys/class/net/${WIFI_IFACE:-wlan0}/address)
export ALSA_CONFIG=$D/asound-music.conf
AS=""; BIN=gmediarender; H=${AFTERPARTY_RUN:-/run}/afterparty/upnp
# UPNP_UID: without root (it reads media from the network with the device's decoders of 2016). $D is closed to that user: a
# readable copy of the sound chain and of the program, and a folder of its own.
U=$(player-user UPNP_UID)
if [ -n "$U" ]; then
  P=${AFTERPARTY_RUN:-/run}/afterparty-players/upnp; H=$P-home
  chain-copy "$P" "$U" && mkdir -p "$P/bin" && cp "$(command -v gmediarender)" "$P/bin/" || exit 1
  chmod 755 "$P/bin" "$P/bin/gmediarender"
  export ALSA_CONFIG=$P/asound-music.conf HOME=$H XDG_CACHE_HOME=$H
  AS="afterpartyd -run-as $U"; BIN=$P/bin/gmediarender
fi
# As root GStreamer loads what its registry names: it lies in a folder only root can enter, not in /tmp
[ -n "$U" ] || (umask 077; mkdir -p "$H") || exit 1
export GST_REGISTRY=$H/gst-registry.bin
cd "$H" || exit 1
# shellcheck disable=SC2086
exec alsa-quiet $AS "$BIN" -f "$NAME" \
  -u 4b494e56-4f4b-4500-0000-$MAC --port 49494 \
  --gstout-audiosink=alsasink --gstout-audiodevice=afterparty_upnp
