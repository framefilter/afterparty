#!/bin/sh
# title: UPnP/DLNA
# title-en: UPnP/DLNA
# group: upnp
# process: gmediarender
# ports: tcp 49494, udp 1900
# requires: gmediarender
# default: on
# uses: DEVICE_NAME
# UPnP/DLNA-Renderer (gmrender-resurrect, GStreamer 1.10 des Geräts) -> ALSA "afterparty_upnp" (Quellen-Regler, asound-music.conf).
# Ports: 49494/tcp (HTTP/SOAP), 1900/udp (SSDP) – in $AFTERPARTY_DIR/ports.local freigegeben.
D=${AFTERPARTY_DIR:-/data/afterparty}; PATH=$D/bin:$PATH
. $D/config 2>/dev/null
NAME=${DEVICE_NAME:-${AFTERPARTY_NAME:-Afterparty}}
# UPnP-UUID aus der WLAN-MAC: pro Gerät eindeutig
MAC=$(tr -d : < /sys/class/net/${WIFI_IFACE:-wlan0}/address)
export ALSA_CONFIG=$D/asound-music.conf
export GST_REGISTRY=/tmp/gst-registry.bin
cd /tmp || exit 1
exec alsa-quiet gmediarender -f "$NAME" \
  -u 4b494e56-4f4b-4500-0000-$MAC --port 49494 \
  --gstout-audiosink=alsasink --gstout-audiodevice=afterparty_upnp
