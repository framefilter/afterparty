#!/usr/bin/env bash
# Baut gmrender-resurrect (UPnP/DLNA-Renderer) für den Invoke: glibc 2.23 armhf (Xenial-Cross),
# libupnp 1.14 statisch eingebunden, GStreamer/GLib dynamisch aus dem Gerät (1.10 / 2.46).
# Patch tools/patches/gmrender-external-volume.patch: Lautstärke und Stumm dämpfen nicht selbst, sie werden nur gemerkt;
# afterpartyd gleicht sie über UPnP mit denen des Geräts ab (remote_volume.go).
#   tools/build-gmrender.sh   -> build/gmrender/gmediarender
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
out=$here/build/gmrender
mkdir -p "$out"
docker image inspect invoke-xenial-armhf >/dev/null 2>&1 || \
  docker build -q -t invoke-xenial-armhf -f "$here/tools/docker/xenial-armhf.Dockerfile" "$here/tools/docker"
drun -v "$out:/out" -v "$here/tools/patches:/patches:ro" invoke-xenial-armhf bash -euc '
  H=arm-linux-gnueabihf; P=/opt/upnp
  export PKG_CONFIG_LIBDIR=/usr/lib/$H/pkgconfig:/usr/share/pkgconfig:$P/lib/pkgconfig
  cd /tmp
  git clone -q --depth 1 --branch release-1.14.31 https://github.com/pupnp/pupnp.git
  [ "$(git -C pupnp rev-parse HEAD)" = 79ff958ed1012e60faba84981481f76cea43c7f2 ] || { echo "ERROR: pupnp release-1.14.31 has a different commit" >&2; exit 1; }
  (cd pupnp && ./bootstrap >/dev/null 2>&1 && ./configure -q --host=$H --prefix=$P --enable-static --disable-shared \
     --disable-samples --disable-blocking-tcp-connections --enable-ipv6=no >/dev/null && make -s -j$(nproc) >/dev/null && make -s install >/dev/null)
  git clone -q https://github.com/hzeller/gmrender-resurrect.git && cd gmrender-resurrect
  git checkout -q 3d87b3678bef4d0886cc526fe75d5e1285704310
  [ "$(git rev-parse HEAD)" = 3d87b3678bef4d0886cc526fe75d5e1285704310 ] || { echo "ERROR: gmrender-resurrect commit missing" >&2; exit 1; }
  git rev-parse HEAD > /out/source.commit
  git apply /patches/gmrender-external-volume.patch
  ./autogen.sh >/dev/null 2>&1
  ./configure -q --host=$H --prefix=/data/afterparty >/dev/null
  make -s -j$(nproc) >/dev/null
  $H-strip src/gmediarender && cp src/gmediarender /out/
  $H-readelf -d /out/gmediarender | grep NEEDED > /out/needed.txt
  $H-objdump -T /out/gmediarender | awk "/UND/{print \$NF}" | sort -u > /out/undefined.txt
'
file "$out/gmediarender"; cat "$out/needed.txt"
