#!/usr/bin/env bash
# Baut sendspin-cli (sendspin-cpp-cli, C++20) für den Invoke: Cross-gcc aus tools/build-cross-gcc.sh gegen glibc 2.23,
# libstdc++/libgcc statisch (auf dem Gerät ist nur die alte libstdc++ von gcc 5), ALSA direkt über libasound.so.2.
#   tools/build-sendspin-cpp.sh           -> build/sendspin-cpp/sendspin-cli
#   tools/build-sendspin-cpp.sh --tests   dazu die Testprogramme von sendspin-cli und sendspin-cpp für armhf
#                                         -> build/sendspin-cpp/tests/ (Ausführen: tools/test-sendspin-cpp.sh)
# Alle Versionen stehen in tools/sendspin-cpp.versions. Die Quellen werden auf dem Host geklont und gegen die dort
# eingetragenen Commits geprüft; CMake baut danach ohne Netz (FETCHCONTENT_FULLY_DISCONNECTED), lädt also nichts
# Ungeprüftes nach.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
versions=$here/tools/sendspin-cpp.versions
out=$here/build/sendspin-cpp
src=$here/build/src-cpp
dl=$here/build/dl
TESTS=0; [ "${1:-}" = --tests ] && TESTS=1
# Übersetzungs-Schalter für das Programm und, genau gleich, für die Tests (tools/sendspin-cpp-flags.sh prüft das).
# -O2 statt -O3: gcc 14 übersetzt Code wie den der Format-Tests von sendspin-cli mit -O3 falsch (FORK_NOTES).
REL_CFLAGS="-O2 -DNDEBUG"
REL_LDFLAGS="-static-libstdc++ -static-libgcc"

bash "$here/tools/build-cross-gcc.sh"

# Quelle NAME auf dem eingetragenen Commit; der Tag muss auf genau diesen Commit zeigen
fetch_source() {
  local name=$1 url=$2 tag=$3 commit=$4 d=$src/$1
  [ -d "$d/.git" ] || { rm -rf "$d"; GIT_CONFIG_GLOBAL=/dev/null git clone -q --no-checkout "$url" "$d"; }
  GIT_CONFIG_GLOBAL=/dev/null git -C "$d" fetch -q --tags origin && git -C "$d" -c advice.detachedHead=false checkout -q --force "$commit"
  [ "$(git -C "$d" rev-parse HEAD)" = "$commit" ] || { echo "$name: checkout is not $commit" >&2; exit 1; }
  local at
  at=$(git -C "$d" rev-parse "refs/tags/$tag^{commit}" 2>/dev/null) || { echo "$name: tag $tag not found" >&2; exit 1; }
  [ "$at" = "$commit" ] || { echo "$name: tag $tag is $at, versions file says $commit" >&2; exit 1; }
  git -C "$d" clean -q -fdx
  # Untermodule (opus, ogg-Demuxer) hängen am Commit des Oberprojekts
  GIT_CONFIG_GLOBAL=/dev/null git -C "$d" submodule -q update --init --recursive --force
}

mkdir -p "$src"
while read -r kind name url tag commit; do
  { [ "$kind" = src ] || { [ "$kind" = test ] && [ $TESTS = 1 ]; }; } || continue
  fetch_source "$name" "$url" "$tag" "$commit"
done < "$versions"

# Die Abhängigkeiten müssen die Tags haben, die sendspin-cpp bei seinem Tag selbst verlangt
while read -r kind name url tag commit; do
  [ "$kind" = src ] && [ "$name" != sendspin ] && [ "$name" != sendspin-cli ] || continue
  want=$(awk -v n="$name" '$1==n {f=1} f && $1=="GIT_TAG" {print $2; exit}' "$src/sendspin/cmake/host.cmake")
  [ "$want" = "$tag" ] || { echo "$name: sendspin-cpp asks for ${want:-nothing}, versions file has $tag" >&2; exit 1; }
done < "$versions"
want=$(awk '$1=="set(SENDSPIN_GIT_TAG" {gsub(/[")]/, "", $2); print $2}' "$src/sendspin-cli/CMakeLists.txt")
lib_tag=$(awk '$1=="src" && $2=="sendspin" {print $4}' "$versions")
[ "$want" = "$lib_tag" ] || { echo "sendspin-cli expects sendspin-cpp $want, versions file has $lib_tag" >&2; exit 1; }
if [ $TESTS = 1 ]; then
  # googletest wie von sendspin-cli und den Tests von sendspin-cpp verlangt
  want=$(awk '$1=="set(GOOGLETEST_GIT_TAG" {gsub(/[")]/, "", $2); print $2}' "$src/sendspin-cli/CMakeLists.txt")
  have=$(awk '$1=="test" && $2=="googletest-cli" {print $4}' "$versions")
  [ "$want" = "$have" ] || { echo "sendspin-cli tests expect googletest $want, versions file has $have" >&2; exit 1; }
  want=$(awk '$1=="googletest" {b=1} b && $1=="GIT_TAG" {print $2; exit}' "$src/sendspin/tests/CMakeLists.txt")
  have=$(awk '$1=="test" && $2=="googletest-lib" {print $4}' "$versions")
  [ "$want" = "$have" ] || { echo "sendspin-cpp tests expect googletest $want, versions file has $have" >&2; exit 1; }
fi

read -r cmake_ver cmake_sha cmake_url <<<"$(awk '$1=="tool" && $2=="cmake" {u=$5; gsub(/\{v\}/, $3, u); print $3, $4, u}' "$versions")"
fetch_verified "$cmake_url" "$cmake_sha" "$dl/$(basename "$cmake_url")"

rm -rf "$out"; mkdir -p "$out"
drun -v "$here/build/cross-gcc:/opt/cross:ro" -v "$src:/src-ro:ro" -v "$dl:/dl:ro" -v "$out:/out" \
  -v "$here/tools/patches:/patches:ro" \
  -e CMAKE_FILE="$(basename "$cmake_url")" -e TESTS=$TESTS \
  -e REL_CFLAGS="$REL_CFLAGS" -e REL_LDFLAGS="$REL_LDFLAGS" invoke-xenial-armhf-gcc bash -euc '
  T=arm-linux-gnueabihf; P=/opt/cross
  cd /tmp && tar xzf /dl/$CMAKE_FILE && CMAKE=$(echo /tmp/cmake-*/bin/cmake)
  # Patches auf einer Kopie, die Klone auf dem Host bleiben unverändert
  cp -a /src-ro /src
  # Patches in der Reihenfolge und mit den Begründungen aus tools/patches/sendspin-cpp.series
  grep -v "^#" /patches/sendspin-cpp.series | while read -r dir p; do
    [ -n "$dir" ] || continue
    (cd /src/$dir && git apply /patches/$p) || {
      echo "PATCH DOES NOT APPLY: tools/patches/$p against $dir (tools/sendspin-cpp.versions)." \
        "Rewrite it for the new release; tools/bump-sendspin-cpp.sh shows the details." >&2; exit 1; }
  done
  cat > /tmp/toolchain.cmake <<TC
set(CMAKE_SYSTEM_NAME Linux)
set(CMAKE_SYSTEM_PROCESSOR arm)
set(CMAKE_SYSROOT $P/sysroot)
set(CMAKE_C_COMPILER $P/bin/$T-gcc)
set(CMAKE_CXX_COMPILER $P/bin/$T-g++)
set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)
set(CMAKE_FIND_ROOT_PATH_MODE_LIBRARY ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_INCLUDE ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_PACKAGE ONLY)
TC
  $CMAKE -S /src/sendspin-cli -B /tmp/b -DCMAKE_TOOLCHAIN_FILE=/tmp/toolchain.cmake -DCMAKE_BUILD_TYPE=Release \
    "-DCMAKE_C_FLAGS_RELEASE=$REL_CFLAGS" "-DCMAKE_CXX_FLAGS_RELEASE=$REL_CFLAGS" \
    "-DCMAKE_EXE_LINKER_FLAGS=$REL_LDFLAGS" -DCMAKE_EXPORT_COMPILE_COMMANDS=ON \
    -DFETCHCONTENT_FULLY_DISCONNECTED=ON \
    -DFETCHCONTENT_SOURCE_DIR_SENDSPIN=/src/sendspin -DFETCHCONTENT_SOURCE_DIR_ARDUINOJSON=/src/ArduinoJson \
    -DFETCHCONTENT_SOURCE_DIR_MICRO_FLAC=/src/micro_flac -DFETCHCONTENT_SOURCE_DIR_MICRO_OPUS=/src/micro_opus \
    -DFETCHCONTENT_SOURCE_DIR_IXWEBSOCKET=/src/IXWebSocket -DFETCHCONTENT_SOURCE_DIR_NOISE_C=/src/noise_c \
    -DSENDSPIN_CLI_WITH_ALSA=ON -DSENDSPIN_CLI_WITH_MDNS=OFF -DSENDSPIN_CLI_WITH_TUI=OFF \
    -DSENDSPIN_CLI_WITH_PORTAUDIO=OFF -DSENDSPIN_CLI_WITH_PULSE=OFF -DSENDSPIN_CLI_WITH_PIPEWIRE=OFF \
    -DSENDSPIN_CLI_BUILD_TESTS=OFF >/tmp/cmake.log 2>&1 || { tail -30 /tmp/cmake.log; exit 1; }
  grep -q "ALSA" /tmp/b/CMakeCache.txt
  $CMAKE --build /tmp/b -j$(nproc) >/tmp/build.log 2>&1 || { grep -E "error|Error" /tmp/build.log | head -30; exit 1; }
  $P/bin/$T-strip -o /out/sendspin-cli /tmp/b/sendspin-cli
  $P/bin/$T-readelf -d /out/sendspin-cli | grep NEEDED > /out/needed.txt
  # Version und Name je fehlendem Symbol, z. B. "GLIBC_2.4 memcpy"
  $P/bin/$T-objdump -T /out/sendspin-cli | awk "/UND/{print \$(NF-1), \$NF}" | tr -d "()" | sort -u > /out/undefined.txt
  cat $P/VERSIONS > /out/toolchain.txt
  cp /tmp/b/compile_commands.json /out/compile-release.json
  [ "$TESTS" = 1 ] || exit 0
  # Testprogramme in eigenen Bauverzeichnissen (das Produkt bleibt unberührt). Die Tests werden erst beim Ausführen
  # aufgelistet (PRE_TEST): beim Bauen läuft hier kein ARM-Programm.
  mkdir -p /out/tests
  common="-DCMAKE_TOOLCHAIN_FILE=/tmp/toolchain.cmake -DCMAKE_BUILD_TYPE=Release -DFETCHCONTENT_FULLY_DISCONNECTED=ON
    -DCMAKE_EXPORT_COMPILE_COMMANDS=ON
    -DCMAKE_GTEST_DISCOVER_TESTS_DISCOVERY_MODE=PRE_TEST -DFETCHCONTENT_SOURCE_DIR_ARDUINOJSON=/src/ArduinoJson
    -DFETCHCONTENT_SOURCE_DIR_MICRO_FLAC=/src/micro_flac -DFETCHCONTENT_SOURCE_DIR_MICRO_OPUS=/src/micro_opus
    -DFETCHCONTENT_SOURCE_DIR_IXWEBSOCKET=/src/IXWebSocket -DFETCHCONTENT_SOURCE_DIR_NOISE_C=/src/noise_c"
  # shellcheck disable=SC2086
  $CMAKE -S /src/sendspin-cli -B /tmp/bt $common "-DCMAKE_C_FLAGS_RELEASE=$REL_CFLAGS"     "-DCMAKE_CXX_FLAGS_RELEASE=$REL_CFLAGS" "-DCMAKE_EXE_LINKER_FLAGS=$REL_LDFLAGS"     -DFETCHCONTENT_SOURCE_DIR_SENDSPIN=/src/sendspin -DFETCHCONTENT_SOURCE_DIR_GOOGLETEST=/src/googletest-cli     -DSENDSPIN_CLI_WITH_ALSA=ON -DSENDSPIN_CLI_WITH_MDNS=OFF -DSENDSPIN_CLI_WITH_TUI=OFF     -DSENDSPIN_CLI_WITH_PORTAUDIO=OFF -DSENDSPIN_CLI_WITH_PULSE=OFF -DSENDSPIN_CLI_WITH_PIPEWIRE=OFF     -DSENDSPIN_CLI_BUILD_TESTS=ON >/tmp/cmake-t.log 2>&1 || { tail -30 /tmp/cmake-t.log; exit 1; }
  $CMAKE --build /tmp/bt -j$(nproc) --target sendspin-cli-tests >/tmp/build-t.log 2>&1 \
    || { grep -E "error|Error" /tmp/build-t.log | head -30; exit 1; }
  cp /tmp/bt/sendspin-cli-tests /out/tests/
  cp /tmp/bt/compile_commands.json /out/tests/compile-cli.json
  # shellcheck disable=SC2086
  $CMAKE -S /src/sendspin -B /tmp/bl $common "-DCMAKE_C_FLAGS_RELEASE=$REL_CFLAGS"     "-DCMAKE_CXX_FLAGS_RELEASE=$REL_CFLAGS" "-DCMAKE_EXE_LINKER_FLAGS=$REL_LDFLAGS"     -DFETCHCONTENT_SOURCE_DIR_GOOGLETEST=/src/googletest-lib -DSENDSPIN_BUILD_TESTS=ON -DBUILD_EXAMPLES=OFF     -DSENDSPIN_USE_CCACHE=OFF -DCMAKE_CXX_STANDARD=20 -DCMAKE_CXX_STANDARD_REQUIRED=ON -DCMAKE_CXX_EXTENSIONS=OFF >/tmp/cmake-l.log 2>&1 || { tail -30 /tmp/cmake-l.log; exit 1; }
  $CMAKE --build /tmp/bl -j$(nproc) --target sendspin_tests sendspin_alloc_tests >/tmp/build-l.log 2>&1 \
    || { grep -E "error|Error" /tmp/build-l.log | head -30; exit 1; }
  cp /tmp/bl/tests/sendspin_tests /tmp/bl/tests/sendspin_alloc_tests /out/tests/
  cp /tmp/bl/compile_commands.json /out/tests/compile-lib.json
'
# Gerät: glibc 2.23, keine libstdc++ von außen, an Bibliotheken nur libc, libm, libpthread, libdl, librt, libasound
newest=$(grep -o 'GLIBC_[0-9.]*' "$out/undefined.txt" | sort -t. -k2,2n -k3,3n -u | tail -1 || true)
[ -n "$newest" ] || { echo "ERROR: no versioned glibc symbols found in $out/undefined.txt" >&2; exit 1; }
case $newest in GLIBC_2.[0-9]|GLIBC_2.1[0-9]|GLIBC_2.2[0-3]|GLIBC_2.[0-9].*|GLIBC_2.1[0-9].*|GLIBC_2.2[0-3].*) ;;
  *) echo "ERROR: needs $newest, device has glibc 2.23" >&2; exit 1 ;; esac
! grep -q 'GLIBCXX\|CXXABI' "$out/undefined.txt" || { echo "ERROR: libstdc++ not linked statically" >&2; exit 1; }
! grep -vE 'lib(c|m|pthread|dl|rt|asound)\.so|ld-linux-armhf' "$out/needed.txt" | grep -q . || \
  { echo "ERROR: unexpected libraries:" >&2; cat "$out/needed.txt" >&2; exit 1; }
{ awk '$1=="src" {print $2, $4, $5}' "$versions"
  echo "patches: $(grep -v '^#' "$here/tools/patches/sendspin-cpp.series" | awk '{print $2}' | tr '\n' ' ')"; } > "$out/sources.txt"
# Schalter des Programms festhalten; mit --tests: die Tests müssen dieselben haben (sonst kein Testlauf)
flags=$here/tools/sendspin-cpp-flags.sh
bash "$flags" extract "$out/compile-release.json" > "$out/flags.txt"
if [ "$TESTS" = 1 ]; then
  for k in cli lib; do bash "$flags" extract "$out/tests/compile-$k.json" > "$out/tests/flags-$k.txt"; done
  # Bibliothek: ihre Tests schalten als eigenes Projekt alle Funktionen ein (andere -D), die Code-Schalter gleich
  # (Sprachstandard wie im Programm, das sendspin-cli als oberstes Projekt für alle Ziele setzt)
  { bash "$flags" compare "$out/flags.txt" "$out/tests/flags-cli.txt" &&
    bash "$flags" compare --codegen "$out/flags.txt" "$out/tests/flags-lib.txt"; } ||
    { echo "ERROR: tests not built with the release flags" >&2; exit 1; }
  md5sum < "$out/sendspin-cli" > "$out/tests/flags.ok"
fi
file "$out/sendspin-cli"; cat "$out/needed.txt"; echo "newest glibc symbol: $newest"
