#!/bin/sh
# make-release.sh nimmt fertige Programme aus build/ (build.sh überspringt vorhandene). Ein Go-Programm, das älter ist
# als die letzte Änderung unter src/, käme unbemerkt alt ins Paket: das Release muss das ablehnen.
#   sh tests/release_stale_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1   # ohne Signier- und Benutzereinstellungen des Rechners
cd "$T" && git init -q . && git config user.email t@example.invalid && git config user.name test
mkdir -p tools scripts src/afterpartyd build/afterpartyd build/castrecv build/btagent build/keeper
cp "$ROOT/tools/make-release.sh" "$ROOT/tools/version.sh" "$ROOT/tools/third-party.py" "$ROOT/tools/third-party.list" tools/
printf '#!/bin/sh\necho ASSEMBLE >&2; exit 3\n' > scripts/assemble.sh; chmod 755 scripts/assemble.sh tools/make-release.sh
echo 'package main' > src/afterpartyd/main.go
git add -A && git commit -q -m init && git tag v1.0.0
for m in afterpartyd castrecv btagent keeper; do echo bin > build/$m/$m; touch -d '2000-01-01' build/$m/$m; done
bash tools/make-release.sh > out 2>&1; rc=$?
check "alter Bau abgelehnt" '[ $rc = 1 ] && grep -q "build/afterpartyd/afterpartyd is older than the last change in src/" out && ! grep -q ASSEMBLE out'
for m in afterpartyd castrecv btagent keeper; do touch build/$m/$m; done
bash tools/make-release.sh > out 2>&1
check "frischer Bau geht weiter" '! grep -q "older than" out && grep -q ASSEMBLE out'
# sendspin-player gegen seine Patches; die von sendspin-cpp und sendspin-cli zählen für ihn nicht
mkdir -p build/sendspin tools/patches; echo bin > build/sendspin/sendspin-player; touch -d '2000-01-01' build/sendspin/sendspin-player
echo p > tools/patches/sendspin-cli-x.patch; git add tools/patches && git commit -q -m cli
bash tools/make-release.sh > out 2>&1
check "sendspin-player: Patches von sendspin-cli zählen nicht" '! grep -q "older than" out && grep -q ASSEMBLE out'
echo p > tools/patches/sendspin-x.patch; git add tools/patches && git commit -q -m go
bash tools/make-release.sh > out 2>&1; rc=$?
check "alter sendspin-player abgelehnt" '[ $rc = 1 ] && grep -q "build/sendspin/sendspin-player is older than" out && ! grep -q ASSEMBLE out'
touch build/sendspin/sendspin-player
mkdir -p build/gmrender; echo bin > build/gmrender/gmediarender; touch -d '2000-01-01' build/gmrender/gmediarender
echo p > tools/patches/gmrender-x.patch; git add tools/patches && git commit -q -m gm
bash tools/make-release.sh > out 2>&1; rc=$?
check "alter gmediarender abgelehnt" '[ $rc = 1 ] && grep -q "build/gmrender/gmediarender is older than" out && ! grep -q ASSEMBLE out'
touch build/gmrender/gmediarender
mkdir -p build/viztap device/src; echo so > build/viztap/afterparty-viz-tap.so; touch -d '2000-01-01' build/viztap/afterparty-viz-tap.so
echo c > device/src/afterparty-viz-tap.c; git add device && git commit -q -m tap
bash tools/make-release.sh > out 2>&1; rc=$?
check "old sound plugin refused" '[ $rc = 1 ] && grep -q "build/viztap/afterparty-viz-tap.so is older than its source" out && ! grep -q ASSEMBLE out'
touch build/viztap/afterparty-viz-tap.so
cp "$ROOT/tools/recipe.sh" tools/; mkdir -p build/dropbear; echo b > build/dropbear/dropbearmulti
printf '# note\nmake\n' > tools/build-dropbear.sh
bash tools/make-release.sh > out 2>&1; rc=$?
check "SSH program of unknown origin refused" '[ $rc = 1 ] && grep -q "build/dropbear/dropbearmulti was built from another version" out && ! grep -q ASSEMBLE out'
sh tools/recipe.sh dropbear > build/dropbear/recipe; printf '# another note\nmake\n' > tools/build-dropbear.sh
bash tools/make-release.sh > out 2>&1
check "SSH program built the present way passes, comments do not count" 'grep -q ASSEMBLE out'
printf 'make newer\n' > tools/build-dropbear.sh
bash tools/make-release.sh > out 2>&1; rc=$?
check "build script changed since: refused" '[ $rc = 1 ] && grep -q "run tools/build-dropbear.sh" out'
rm build/dropbear/dropbearmulti
printf '#!/bin/sh\nmkdir -p "$1/bluez/bin" && echo /data/leuchtfeuer/bluez > "$1/bluez/bin/bluetoothd"\n' > scripts/assemble.sh
bash tools/make-release.sh > out 2>&1; rc=$?
check "program with the folder from before the rename refused" '[ $rc = 1 ] && grep -q "old folder name, build again: bluez/bin/bluetoothd" out && [ ! -d dist ]'
# Das Paket nennt nur root als Besitzer (auch als Nummer), egal wem die Dateien beim Bau gehören: sonst übernähme
# ein Entpacken als root die Nummer des Bau-Rechners
printf '#!/bin/sh\nmkdir -p "$1/bin" && echo x > "$1/bin/prog" && echo v1.0.0 > "$1/VERSION"\n' > scripts/assemble.sh
bash tools/make-release.sh > out 2>&1
pkg=$(ls dist/*.tar.gz 2>/dev/null | head -n 1)
check "Paket: nur root als Besitzer" '[ -n "$pkg" ] && [ -z "$(tar -tvzf "$pkg" --numeric-owner | awk "\$2 != \"0/0\"")" ] && [ -z "$(tar -tvzf "$pkg" | awk "\$2 != \"root/root\"")" ]'
[ $fail = 0 ] && echo "Alle Prüfungen bestanden." || exit 1
