#!/bin/sh
# Programme anderer Projekte (tools/third-party.list, tools/third-party.py), ohne Netz:
# - die Fassungen der Liste sind die der Bauskripte; jede hat ihren Lizenztext und steht in THIRD_PARTY.md
# - check-stage lehnt ein Programm ohne Eintrag ab
# - ein Paket für den Invoke trägt die Lizenztexte (lib/licenses, gzip) und den gebauten ALAC-Commit; ohne ihn bricht
#   scripts/assemble.sh ab
# - sources baut aus einem Paket das Quellarchiv: Repository beim Commit der Version, Archive und Git-Stände der
#   Liste (geprüft), nur was das Paket enthält; eine falsche Prüfsumme bricht ab
#   sh tests/third_party_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
L=$ROOT/tools/third-party.list
field(){ awk -v n="$1" -v f="$2" '$1==n {print $f}' "$L"; }
# Festgelegter Stand (Prüfsumme oder Commit) steht im Bauskript
for n in dropbear librespot shairport-sync mbedtls snapcast flac alsa-lib openssl gmrender-resurrect pupnp \
         sendspin-go opus bluez bluez-alsa; do
  check "Liste = Bauskript: $n" 'ref=$(field "$n" 5); [ -n "$ref" ] && grep -q "$ref" "$ROOT"/tools/build-*.sh'
done
check "Liste = go.mod: Go-Toolchain" 'grep -q "go$(grep -h "^toolchain go" "$ROOT/src/afterpartyd/go.mod" | sed "s/toolchain go//").src.tar.gz" "$L"'
check "Liste = build-sendspin.sh: Go für sendspin-player" 'grep -q "go$(sed -n "s/^GO_VER=//p" "$ROOT/tools/build-sendspin.sh").src.tar.gz" "$L"'
check "kein fdk-aac in der Liste" '! grep -q -i fdk "$L"'
for n in $(grep -v "^#" "$L" | awk "NF {print \$1}"); do
  check "Lizenztext und THIRD_PARTY.md: $n" 'f=$ROOT/device/afterparty/licenses/$n.txt; [ -s "$f" ] && grep -q "^Licence: $(field "$n" 2)$" "$f" && grep -q "^| $n |" "$ROOT/THIRD_PARTY.md"'
done
check "Crates von librespot und Go-Module" '[ -s "$ROOT/device/afterparty/licenses/librespot-crates.txt" ] && [ -s "$ROOT/device/afterparty/licenses/go-modules.txt" ]'

# Go-Module: ein lokal ersetztes Modul (replace => ../b, eigener Code) ist kein Fremdmodul
mkdir -p "$T/gm/a" "$T/gm/b"
printf 'module ex/a\n\ngo 1.22\n\nrequire ex/b v0.0.0\n\nreplace ex/b => ../b\n' > "$T/gm/a/go.mod"
printf 'package main\n\nimport _ "ex/b"\n\nfunc main() {}\n' > "$T/gm/a/main.go"
printf 'module ex/b\n\ngo 1.22\n' > "$T/gm/b/go.mod"; printf 'package b\n' > "$T/gm/b/b.go"
check "Go-Module: lokales replace nicht als Fremdmodul" 'command -v go >/dev/null || { echo "(ohne go übersprungen)"; true; } && [ -z "$(cd "$T/gm/a" && python3 -c "
import importlib.util, sys
spec = importlib.util.spec_from_file_location(\"tp\", sys.argv[1]); tp = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tp); print(tp.go_modules(\".\", tp.go_env(False)))" "$ROOT/tools/third-party.py" | grep "ex/b")" ]'

# check-stage: ELF-Dateien ohne Eintrag werden abgelehnt, Skripte nicht beachtet
S=$T/stage; mkdir -p "$S/bin"; printf '\177ELF....' > "$S/bin/snapclient"; printf '\177ELF....' > "$S/bin/afterpartyd"
printf '#!/bin/sh\n' > "$S/bin/alsa-quiet"
check "check-stage: bekannte Programme" 'python3 "$ROOT/tools/third-party.py" check-stage "$S" 2>"$T/err"'
printf '\177ELF....' > "$S/bin/fremd"
check "check-stage: Programm ohne Eintrag abgelehnt" '! python3 "$ROOT/tools/third-party.py" check-stage "$S" 2>"$T/err" && grep -q "bin/fremd" "$T/err"'

# Paket für den Invoke: Lizenztexte und ALAC-Commit
R=$T/repo; mkdir -p "$R/tools"
cp -r "$ROOT/scripts" "$ROOT/device" "$ROOT/targets" "$ROOT/THIRD_PARTY.md" "$R/" && cp "$ROOT/tools/version.sh" "$R/tools/"
touch_x(){ for f in "$@"; do mkdir -p "$(dirname "$R/$f")"; echo x > "$R/$f"; done; }
touch_x build/dropbear/dropbearmulti build/librespot/librespot build/gmrender/gmediarender build/sendspin/sendspin-player \
  build/sendspin-cpp/sendspin-cli build/castrecv/castrecv build/btagent/btagent build/keeper/keeper build/afterpartyd/afterpartyd \
  build/shairport/shairport-sync build/snapclient/snapclient build/wake/SOURCE build/bluez/bluetoothd build/bluez/bluealsa \
  build/bluez/bluealsa-aplay build/bluez/hciconfig build/bluez/hcitool build/bluez/lib/libsbc.so.1 \
  build/viztap/afterparty-viz-tap.so build/viztap/afterparty-eq.so
check "ohne ALAC-Commit: Abbruch" '! (cd "$R" && bash scripts/assemble.sh "$T/p0" --target invoke) >"$T/err" 2>&1 && grep -q "alac.commit" "$T/err"'
echo 5d8c5db0dfcadd5872f28e665cf4f4303447352a > "$R/build/shairport/alac.commit"
(cd "$R" && bash scripts/assemble.sh "$T/p1" --target invoke) >/dev/null 2>&1
check "Paket: ALAC-Commit" 'grep -q 5d8c5db0 "$T/p1/lib/licenses/alac.commit"'
check "Paket: Lizenztexte gzip" '[ -s "$T/p1/lib/licenses/snapcast.txt.gz" ] && gzip -dc "$T/p1/lib/licenses/snapcast.txt.gz" | grep -q "GPL-3.0" && [ -s "$T/p1/lib/licenses/THIRD_PARTY.md" ]'

# sources: Wegwerf-Repository mit einem Archiv (file://) und einem Git-Stand (lokales Repository)
G=$T/g; mkdir -p "$G/tools" "$T/up/a" "$T/b"
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=x GIT_AUTHOR_EMAIL=x@example.org GIT_COMMITTER_NAME=x GIT_COMMITTER_EMAIL=x@example.org
printf 'MIT text a\n' > "$T/up/a/LICENSE"; tar -C "$T/up" -czf "$T/a-1.0.tar.gz" a
git -C "$T/b" init -q; printf 'BSD text b\n' > "$T/b/COPYING"; git -C "$T/b" add -A; git -C "$T/b" commit -qm b
bsha=$(git -C "$T/b" rev-parse HEAD) asha=$(sha256sum "$T/a-1.0.tar.gz" | cut -d" " -f1)
cp "$ROOT/tools/third-party.py" "$G/tools/"
{ echo "a MIT tar file://$T/a-1.0.tar.gz $asha LICENSE bin/a"; echo "b BSD-3-Clause git $T/b $bsha COPYING bin/b"
  echo "c MIT tar file://$T/a-1.0.tar.gz $asha LICENSE bin/c"; } > "$G/tools/third-party.list"
git -C "$G" init -q; git -C "$G" add -A; git -C "$G" commit -qm r; git -C "$G" tag v1.0.0
mkdir -p "$T/pk/bin"; echo v1.0.0 > "$T/pk/VERSION"; echo x > "$T/pk/bin/a"; echo x > "$T/pk/bin/b"
tar -C "$T/pk" -czf "$T/afterparty-v1.0.0-invoke.tar.gz" .
check "sources: Archiv gebaut" '(cd "$G" && python3 tools/third-party.py sources "$T/afterparty-v1.0.0-invoke.tar.gz") >"$T/out" 2>&1 && [ -f "$G/dist/afterparty-v1.0.0-sources.tar" ]'
tar -tf "$G/dist/afterparty-v1.0.0-sources.tar" > "$T/toc" 2>/dev/null
check "sources: Repository, Archiv, Git-Stand, Verzeichnis" 'grep -qx afterparty-v1.0.0.tar.gz "$T/toc" && grep -qx third-party/a/a-1.0.tar.gz "$T/toc" && grep -qx "third-party/b/b-$(echo $bsha | cut -c1-12).tar.gz" "$T/toc" && grep -qx SOURCES.tsv "$T/toc"'
check "sources: nur was das Paket enthält" '! grep -q "third-party/c/" "$T/toc"'
check "sources: Repository beim Commit der Version" 'tar -xOf "$G/dist/afterparty-v1.0.0-sources.tar" afterparty-v1.0.0.tar.gz | tar -tzf - | grep -qx afterparty-v1.0.0/tools/third-party.list'
rm -rf "$G/dist" "$G/build"; printf 'changed\n' > "$T/up/a/LICENSE"; tar -C "$T/up" -czf "$T/a-1.0.tar.gz" a
check "sources: falsche Prüfsumme bricht ab" '! (cd "$G" && python3 tools/third-party.py sources "$T/afterparty-v1.0.0-invoke.tar.gz") >"$T/out" 2>&1 && grep -q "wrong checksum" "$T/out" && [ ! -f "$G/dist/afterparty-v1.0.0-sources.tar" ]'
exit $fail
