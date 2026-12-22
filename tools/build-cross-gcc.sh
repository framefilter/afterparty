#!/usr/bin/env bash
# Baut einen armhf-Cross-Compiler (binutils + gcc mit C/C++) für Programme, die C++20 brauchen (sendspin-cpp-cli),
# gegen die glibc 2.23 des Invoke: im Xenial-Container (dessen armhf-glibc 2.23 = Gerät) als Sysroot. libstdc++ wird
# damit gegen die alten Header konfiguriert und später statisch gelinkt; auf das Gerät kommt keine neue libstdc++.
#   tools/build-cross-gcc.sh   -> build/cross-gcc (Präfix /opt/cross im Container, Sysroot /opt/cross/sysroot)
#   tools/build-cross-gcc.sh --stamp   Stempel des Baus, der zu den Werkzeugzeilen passt
# Versionen und Prüfsummen: tools/sendspin-cpp.versions. Liegt schon ein Bau mit denselben Werkzeugzeilen vor, endet
# das Skript sofort. Dauer beim ersten Mal: etwa 15-30 min (alle Kerne). Die Programme des Compilers gestrippt (strip-host, unten).
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
versions=$here/tools/sendspin-cpp.versions
out=$here/build/cross-gcc
dl=$here/build/dl

# tool NAME -> "VERSION SHA URL" (URL mit eingesetzter Version)
tool() {
  awk -v n="$1" '$1=="tool" && $2==n { u=$5; gsub(/\{v\}/, $3, u); print $3, $4, u; f=1 } END { exit !f }' "$versions" \
    || { echo "tools/sendspin-cpp.versions: no tool line for $1" >&2; exit 1; }
}

# "strip-host": die Programme des Compilers (x86-64) ohne Symbole, gut 300 statt 1500 MB (als Artefakt der Release-CI
# etwa 80 MB). Die Bibliotheken für das Gerät bleiben ungestrippt: sendspin-cli wird Byte für Byte gleich wie mit einem
# ungestrippten Bau. Steht im Stempel, damit ein älterer Bau neu entsteht.
stamp=$({ grep -E '^tool (binutils|gcc|gmp|mpfr|mpc) ' "$versions"; echo strip-host; } | sha256sum | cut -c1-16)
# --stamp: nur den Stempel ausgeben (tools/ci-sendspin.sh toolchain-unpack prüft damit ein übergebenes Artefakt)
[ "${1:-}" != --stamp ] || { echo "$stamp"; exit 0; }

# Die Bau-Images braucht auch tools/build-sendspin-cpp.sh, wenn der Cross-gcc schon fertig ist (etwa aus dem Cache der
# CI): darum vor der Prüfung, ob er aktuell ist
docker image inspect invoke-xenial-armhf >/dev/null 2>&1 || \
  docker build -q -t invoke-xenial-armhf -f "$here/tools/docker/xenial-armhf.Dockerfile" "$here/tools/docker"
docker image inspect invoke-xenial-armhf-gcc >/dev/null 2>&1 || \
  docker build -q -t invoke-xenial-armhf-gcc -f "$here/tools/docker/xenial-armhf-gcc.Dockerfile" "$here/tools/docker"

if [ -f "$out/STAMP" ] && [ "$(cat "$out/STAMP")" = "$stamp" ] && [ -x "$out/bin/arm-linux-gnueabihf-g++" ]; then
  echo "cross gcc up to date: $(cat "$out/VERSIONS" 2>/dev/null | head -1)"; exit 0
fi

args=()
for t in binutils gcc gmp mpfr mpc; do
  read -r ver sha url <<<"$(tool $t)"
  fetch_verified "$url" "$sha" "$dl/$(basename "$url")"
  args+=(-e "${t^^}_VER=$ver" -e "${t^^}_FILE=$(basename "$url")")
done


rm -rf "$out"; mkdir -p "$out"
drun -v "$out:/opt/cross" -v "$dl:/dl:ro" "${args[@]}" invoke-xenial-armhf-gcc bash -euc '
  T=arm-linux-gnueabihf; P=/opt/cross; SR=$P/sysroot; J=$(nproc)
  # Sysroot aus den armhf-Paketen des Containers: glibc 2.23 (Cross-Layout /usr/$T), Kernel-Header, ALSA
  mkdir -p $SR/usr/include $SR/usr/lib
  cp -a /usr/$T/include/. $SR/usr/include/
  cp -a /usr/$T/lib/. $SR/usr/lib/
  ln -s . $SR/usr/$T            # Linkerskripte (libc.so) nennen /usr/$T/lib/...
  ln -s usr/lib $SR/lib
  cp -a /usr/include/alsa $SR/usr/include/
  cp -a /usr/lib/$T/libasound.so* $SR/usr/lib/
  cd /tmp
  # deterministic-archives: ar schreibt keine Zeiten/UIDs in libgcc.a, libstdc++.a ...; zwei Bauten geben dann denselben
  # Cross-gcc Byte für Byte (tools/toolchain-publish.sh --verify)
  tar xJf /dl/$BINUTILS_FILE
  mkdir b-binutils && cd b-binutils
  ../binutils-$BINUTILS_VER/configure --target=$T --prefix=$P --with-sysroot=$SR --disable-nls --disable-werror \
    --disable-gdb --disable-gdbserver --disable-sim --disable-gprofng --disable-multilib \
    --enable-deterministic-archives >/dev/null
  make -s -j$J >/dev/null && make -s install-strip >/dev/null
  cd /tmp && tar xJf /dl/$GCC_FILE && cd gcc-$GCC_VER
  tar xjf /dl/$GMP_FILE && mv gmp-$GMP_VER gmp
  tar xjf /dl/$MPFR_FILE && mv mpfr-$MPFR_VER mpfr
  tar xzf /dl/$MPC_FILE && mv mpc-$MPC_VER mpc
  cd /tmp && mkdir b-gcc && cd b-gcc
  # armhf wie Debian/Ubuntu: ARMv7-A, Thumb-2, VFPv3-D16, Hard-Float
  PATH=$P/bin:$PATH ../gcc-$GCC_VER/configure --target=$T --prefix=$P --with-sysroot=$SR --with-glibc-version=2.23 \
    --enable-languages=c,c++ --with-arch=armv7-a --with-fpu=vfpv3-d16 --with-float=hard --with-mode=thumb \
    --disable-multilib --disable-nls --disable-libsanitizer --disable-libgomp --disable-libquadmath \
    --disable-libitm --disable-libssp --disable-libvtv --without-isl --enable-threads=posix \
    --enable-__cxa_atexit --enable-clocale=gnu --enable-linker-build-id >/dev/null
  PATH=$P/bin:$PATH make -s -j$J >/dev/null 2>&1 || { PATH=$P/bin:$PATH make -j1 2>&1 | tail -40; exit 1; }
  # nur die Programme des Compilers gestrippt; die Bibliotheken für das Gerät (libstdc++, libgcc) bleiben, wie sie sind,
  # sonst ändert sich, was in sendspin-cli gelinkt wird
  PATH=$P/bin:$PATH make -s installdirs install-strip-host install-target >/dev/null
  { $P/bin/$T-gcc --version | head -1; $P/bin/$T-ld --version | head -1; echo "sysroot glibc: $(ls $SR/usr/lib/libc-*.so)"; } > $P/VERSIONS
'
echo "$stamp" > "$out/STAMP"
cat "$out/VERSIONS"
