#!/usr/bin/env bash
# Baut librespot (Spotify Connect) statisch für den Invoke (armv7 musl), ohne ALSA:
# Ausgabe über das subprocess-Backend an das aplay des Geräts (Geräte-alsa-lib, dmix "music").
# Patch tools/patches/libmdns-busy-network.patch: beantwortet auch geteilte und dicht aufeinander folgende Anfragen
# (Netz mit vielen Spotify-Geräten).
# Patch tools/patches/librespot-fixed-volume.patch: "--volume-ctrl fixed" dämpft gar nicht; die Lautstärke aus der
# Spotify-App setzt afterpartyd über audio-ui (Ereignis volume_changed über --onevent), wie beim Drehrad.
#   tools/build-librespot.sh [tag commit]   -> build/librespot/librespot
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
tag=${1:-v0.8.0}
# Commit des Tags (git ls-remote), bei einem anderen Tag als zweites Argument angeben
commit=${2:-d36f9f1907e8cc9d68a93f8ebc6b627b1bf7267d}
out=$here/build/librespot
mkdir -p "$out" "$here/build/cargo-cache"; rm -f "$out/recipe"
docker image inspect invoke-rust-armv7 >/dev/null 2>&1 || \
  docker build -q -t invoke-rust-armv7 -f "$here/tools/docker/rust-armv7.Dockerfile" "$here/tools/docker"
drun -v "$out:/out" -v "$here/build/cargo-cache:/usr/local/cargo/registry" -v "$here/tools/patches:/patches:ro" \
  -e TAG="$tag" -e COMMIT="$commit" invoke-rust-armv7 bash -euc '
  cd /tmp && git clone -q --depth 1 --branch "$TAG" https://github.com/librespot-org/librespot.git && cd librespot
  [ "$(git rev-parse HEAD)" = "$COMMIT" ] || { echo "ERROR: $TAG is not commit $COMMIT" >&2; exit 1; }
  git rev-parse HEAD > /out/source.commit
  git apply /patches/librespot-fixed-volume.patch
  # libmdns with our patch: a copy of exactly the crate Cargo.lock names (cargo checks it on download), nothing else changes
  cargo fetch -q --locked
  cp -r /usr/local/cargo/registry/src/*/libmdns-0.10.1 /tmp/libmdns
  (cd /tmp/libmdns && git apply /patches/libmdns-busy-network.patch)
  cp Cargo.lock /tmp/Cargo.lock.orig
  cargo build -q --release --offline --target armv7-unknown-linux-musleabihf \
    --config "patch.crates-io.libmdns.path=\"/tmp/libmdns\"" \
    --no-default-features --features "rustls-tls-webpki-roots,with-libmdns"
  n=$(diff /tmp/Cargo.lock.orig Cargo.lock | grep -c "^[<>]" || true)
  [ "$n" = 2 ] || { echo "ERROR: Cargo.lock changed in more than the libmdns entry:" >&2; diff /tmp/Cargo.lock.orig Cargo.lock >&2; exit 1; }
  cp target/armv7-unknown-linux-musleabihf/release/librespot /out/
  /opt/tc/bin/strip /out/librespot
'
file "$out/librespot"; ls -la "$out/librespot"; cat "$out/source.commit"
sh "$here/tools/recipe.sh" librespot > "$out/recipe" # last: only a finished build has it
