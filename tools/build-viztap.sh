#!/usr/bin/env bash
# Baut die LADSPA-Plugins der Tonkette (asound-music.conf) gegen glibc 2.23 armhf (Xenial-Cross):
#   afterparty-viz-tap.so  Tonabgriff für den Leuchtring-Visualizer (device/src/afterparty-viz-tap.c)
#   afterparty-eq.so       Klang: Bass, Höhen, Raumkorrektur, Loudness, Nachtmodus (device/src/afterparty-eq.c)
# Beide sind Pflicht: asound-music.conf bindet sie ein, ohne sie gibt es keinen Ton.
#   tools/build-viztap.sh   -> build/viztap/afterparty-viz-tap.so, build/viztap/afterparty-eq.so
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
mkdir -p "$here/build/viztap"
docker image inspect invoke-xenial-armhf >/dev/null 2>&1 || \
  docker build -q -t invoke-xenial-armhf -f "$here/tools/docker/xenial-armhf.Dockerfile" "$here/tools/docker"
drun -v "$here/device/src:/src:ro" -v "$here/build/viztap:/out" invoke-xenial-armhf bash -euc '
  arm-linux-gnueabihf-gcc -shared -fPIC -O2 -Wall -Wextra -o /out/afterparty-viz-tap.so /src/afterparty-viz-tap.c
  arm-linux-gnueabihf-gcc -shared -fPIC -O2 -mfpu=neon -Wall -Wextra -o /out/afterparty-eq.so /src/afterparty-eq.c -lm
'
file "$here/build/viztap/afterparty-viz-tap.so" "$here/build/viztap/afterparty-eq.so"
