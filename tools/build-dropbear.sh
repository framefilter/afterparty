#!/usr/bin/env bash
# Baut ein statisches dropbear (armv7, musl) für den Invoke. Das mitgelieferte
# dropbear 2016.72 kann kein ed25519. Toolchain: tools/docker/armv7-musl.Dockerfile.
#   tools/build-dropbear.sh [tag sha256]   -> build/dropbear/dropbearmulti
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
tag=${1:-DROPBEAR_2026.95}
# SHA-256 des GitHub-Archivs zum Tag; bei einem anderen Tag als zweites Argument angeben
sha=${2:-cf7de5b2e250a95046db6b2881a4220db7ca574bce2a9f8224dbcea79bec304b}
out=$here/build/dropbear
mkdir -p "$out"; rm -f "$out/recipe"
docker image inspect invoke-armv7-musl >/dev/null 2>&1 || \
  docker build -q -t invoke-armv7-musl -f "$here/tools/docker/armv7-musl.Dockerfile" "$here/tools/docker"
drun -v "$out:/out" -e TAG="$tag" -e SHA="$sha" invoke-armv7-musl sh -euc '
  cd /tmp
  wget -q -O db.tar.gz "https://github.com/mkj/dropbear/archive/refs/tags/$TAG.tar.gz"
  # Alpine: BusyBox sha256sum kennt nur -s, kein --quiet
  echo "$SHA  db.tar.gz" | sha256sum -cs || { echo "wrong checksum: dropbear $TAG" >&2; exit 1; }
  sha256sum db.tar.gz > /out/source.sha256
  tar xzf db.tar.gz && cd dropbear-*
  cat > localoptions.h <<EOF
#define DROPBEAR_X11FWD 0
#define DROPBEAR_SVR_PASSWORD_AUTH 0
#define DROPBEAR_SVR_PAM_AUTH 0
#define DROPBEAR_SVR_PUBKEY_AUTH 1
#define DROPBEAR_ED25519 1
#define DROPBEAR_ECDSA 1
#define DROPBEAR_RSA 1
#define DEFAULT_PATH "/usr/bin:/bin:/usr/sbin:/sbin:/lsync/opt/bin"
#define DEFAULT_ROOT_PATH "/usr/sbin:/usr/bin:/sbin:/bin:/lsync/opt/bin"
#define SFTPSERVER_PATH "/lsync/opt/libexec/sftp-server"
EOF
  CC=gcc AR=ar RANLIB=ranlib LDFLAGS="-static -no-pie" CFLAGS="-Os -fno-pie" ./configure --host=armv7l-linux-musleabihf \
     --disable-zlib --disable-lastlog --disable-utmp --disable-utmpx --disable-wtmp --disable-wtmpx \
     --disable-pututline --disable-pututxline --enable-static >/dev/null
  make -j"$(nproc)" PROGRAMS="dropbear dropbearkey scp" MULTI=1 STATIC=1 >/dev/null
  strip dropbearmulti
  cp dropbearmulti /out/
'
file "$out/dropbearmulti"
cat "$out/source.sha256"
sh "$here/tools/recipe.sh" dropbear > "$out/recipe" # last: only a finished build has it
