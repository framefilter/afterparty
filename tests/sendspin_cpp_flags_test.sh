#!/bin/sh
# tools/sendspin-cpp-flags.sh: die Tests unter qemu müssen genau mit den Schaltern des Programms fürs Gerät übersetzt
# sein (gcc 14 übersetzt mit -O3 Code wie den der Format-Tests falsch; die Tests sollen das bemerken).
#   sh tests/sendspin_cpp_flags_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
f="$ROOT/tools/sendspin-cpp-flags.sh"
# cc <Datei> <Optimierung> <Quelle>...: compile_commands.json wie von CMake
cc(){
  out=$1 o=$2; shift 2
  { echo "["; sep=""
    for s in "$@"; do
      printf '%s{\n  "directory": "/tmp/b",\n  "command": "/opt/cross/bin/arm-linux-gnueabihf-g++ -DSENDSPIN_X=1 -I/src/sendspin/include -isystem /src/x %s -DNDEBUG -std=gnu++20 -Wall -fdiagnostics-color=always -o CMakeFiles/a.o -c %s",\n  "file": "%s",\n  "output": "CMakeFiles/a.o"\n}' "$sep" "$o" "$s" "$s"
      sep=",
"
    done; echo; echo "]"; } > "$out"
}
cc "$T/rel.json" -O2 /src/sendspin-cli/src/supported_formats.cpp /src/sendspin/src/client.cpp
cc "$T/test.json" -O2 /src/sendspin-cli/src/supported_formats.cpp /src/sendspin-cli/tests/supported_formats_test.cpp
cc "$T/o3.json" -O3 /src/sendspin-cli/src/supported_formats.cpp /src/sendspin-cli/tests/supported_formats_test.cpp
bash "$f" extract "$T/rel.json" > "$T/rel.tsv"; bash "$f" extract "$T/test.json" > "$T/test.tsv"
bash "$f" extract "$T/o3.json" > "$T/o3.tsv"
check "Schalter je Datei, ohne -I, -W, Pfade" \
  'grep -qx "/src/sendspin/src/client.cpp	-DSENDSPIN_X=1 -O2 -DNDEBUG -std=gnu++20" "$T/rel.tsv"'
check "gleiche Schalter: bestanden" 'bash "$f" compare "$T/rel.tsv" "$T/test.tsv" 2>/dev/null'
check "Test mit -O3, Programm mit -O2: abgelehnt mit Dateiname" \
  'bash "$f" compare "$T/rel.tsv" "$T/o3.tsv" 2>&1 | grep -q "flags differ for /src/sendspin-cli/src/supported_formats.cpp"'
# eine Datei zweimal im Test (Bibliothek und ein Testprogramm mit anderen -D): eine Übersetzung wie im Produkt genügt
sed 's/-DSENDSPIN_X=1/-DTEST_ONLY/' "$T/test.json" > "$T/dup.json"
{ bash "$f" extract "$T/test.json"; bash "$f" extract "$T/dup.json"; } | LC_ALL=C sort -u > "$T/dup.tsv"
check "Datei zweimal übersetzt, einmal wie im Produkt: bestanden" 'bash "$f" compare "$T/rel.tsv" "$T/dup.tsv" 2>/dev/null'
bash "$f" extract "$T/dup.json" > "$T/other.tsv"
check "nur andere -D: streng abgelehnt, --codegen bestanden" \
  '! bash "$f" compare "$T/rel.tsv" "$T/other.tsv" 2>/dev/null && bash "$f" compare --codegen "$T/rel.tsv" "$T/other.tsv" 2>/dev/null'
check "--codegen: -O3 im Test abgelehnt" '! bash "$f" compare --codegen "$T/rel.tsv" "$T/o3.tsv" 2>/dev/null'
check "Programm mit -O3: abgelehnt" '! bash "$f" compare "$T/o3.tsv" "$T/o3.tsv" 2>/dev/null'
: > "$T/empty.tsv"
check "Tests ohne gemeinsame Datei: abgelehnt" '! bash "$f" compare "$T/rel.tsv" "$T/empty.tsv" 2>/dev/null'
check "Bau-Skript: Programm und Tests aus einer Schalter-Angabe" \
  '[ "$(grep -o "\$REL_CFLAGS" "$ROOT/tools/build-sendspin-cpp.sh" | wc -l)" -ge 6 ] && ! grep -q "FLAGS_RELEASE=-O" "$ROOT/tools/build-sendspin-cpp.sh"'
check "Test-Skript prüft die Schalter vor qemu" 'grep -q "sendspin-cpp-flags.sh\" compare" "$ROOT/tools/test-sendspin-cpp.sh"'
exit $fail
