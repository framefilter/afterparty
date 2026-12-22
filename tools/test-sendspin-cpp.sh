#!/usr/bin/env bash
# Unit-Tests von sendspin-cli und sendspin-cpp, so gebaut wie das Programm für den Invoke (Cross-gcc, armhf, mit den
# Patches aus tools/patches) und unter qemu-arm ausgeführt, mit dem Sysroot des Cross-gcc (glibc 2.23, alsa-lib).
#   tools/test-sendspin-cpp.sh [--no-build]
# Baut zuerst mit tools/build-sendspin-cpp.sh --tests (auch das Programm selbst). qemu-arm vom Rechner, sonst aus dem
# Image tools/docker/qemu-user.Dockerfile. Läuft nicht als root: einige Tests erwarten ein Verzeichnis, in das man
# nicht schreiben kann. Exit 0 nur, wenn alle drei Testprogramme bestehen.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
[ "${1:-}" = --no-build ] || bash "$here/tools/build-sendspin-cpp.sh" --tests
t=$here/build/sendspin-cpp/tests sysroot=$here/build/cross-gcc/sysroot
for b in sendspin-cli-tests sendspin_tests sendspin_alloc_tests; do
  [ -x "$t/$b" ] || { echo "missing $t/$b (tools/build-sendspin-cpp.sh --tests)" >&2; exit 1; }
done
# Nur Tests mit den Schaltern des Programms aus demselben Bau (gcc 14 übersetzt manches mit -O3 falsch, FORK_NOTES)
out=$here/build/sendspin-cpp
[ -f "$t/flags.ok" ] && [ "$(md5sum < "$out/sendspin-cli")" = "$(cat "$t/flags.ok")" ] ||
  { echo "tests are not from the same build as $out/sendspin-cli (tools/build-sendspin-cpp.sh --tests)" >&2; exit 1; }
{ bash "$here/tools/sendspin-cpp-flags.sh" compare "$out/flags.txt" "$t/flags-cli.txt" &&
  bash "$here/tools/sendspin-cpp-flags.sh" compare --codegen "$out/flags.txt" "$t/flags-lib.txt"; } ||
  { echo "tests not built with the release flags" >&2; exit 1; }
echo "release flags: $(cut -f2 "$out/flags.txt" | tr ' ' '\n' | grep -E '^-O' | sort -u | tr '\n' ' ')(same in the tests)"
# Ausgenommen: PrivateRuntimeDir.ADirectoryOwnedBySomeoneElseIsRefused erwartet, dass "/" einem anderen gehört.
# qemu-arm -L leitet "/" auf das Sysroot um, und das gehört dem, der die Tests startet.
skip=-PrivateRuntimeDir.ADirectoryOwnedBySomeoneElseIsRefused
# run <Programm>: unter qemu-arm, höchstens 30 Minuten (die Tests haben einen eigenen Wachhund). Arbeitsverzeichnis
# ist ein leeres, beschreibbares $t/run: die Tests legen dort ihre Verzeichnisse an.
# SENDSPIN_QEMU=image: immer das Image, auch wenn der Rechner qemu-arm hat (CI und tools/ci-local.sh: überall dasselbe qemu)
if [ "${SENDSPIN_QEMU:-auto}" != image ] && command -v qemu-arm >/dev/null 2>&1 && [ "$(id -u)" != 0 ]; then
  run() { rm -rf "$t/run"; mkdir "$t/run"; (cd "$t/run" && timeout 1800 qemu-arm -L "$sysroot" "../$1" --gtest_brief=1 "--gtest_filter=$skip"); }
else
  docker build -q -t afterparty-qemu-user -f "$here/tools/docker/qemu-user.Dockerfile" "$here/tools/docker" >/dev/null
  # Rootless podman: dort ist --user im Container ein Unter-UID, nicht der Besitzer von $t; die Tests könnten in
  # $t/run nichts anlegen. --userns=keep-id bildet den eigenen Benutzer ab. Docker kennt .Host nicht: keine Option.
  userns=()
  [ "$(docker info --format '{{.Host.Security.Rootless}}' 2>/dev/null)" = true ] && userns=(--userns=keep-id)
  run() {
    rm -rf "$t/run"; mkdir "$t/run"
    drun "${userns[@]}" --user "$(id -u):$(id -g)" -v "$t:/t" -v "$sysroot:/sysroot:ro" -w /t/run afterparty-qemu-user \
      timeout 1800 qemu-arm -L /sysroot "../$1" --gtest_brief=1 "--gtest_filter=$skip"
  }
fi
# Protokolle neben $t, nicht darin: im Kopiermodus (CI) kopiert drun $t nach dem Lauf zurück und überschriebe sie.
fail=0
for b in sendspin-cli-tests sendspin_tests sendspin_alloc_tests; do
  echo "== $b (armhf, qemu-arm)"
  log=$out/$b.test.log
  if run "$b" > "$log" 2>&1; then tail -n 3 "$log"
  else echo "FAILED: $b"; grep -E '^\[  FAILED|Failure|error' "$log" | head -n 40 || true; fail=1; fi
done
[ $fail = 0 ] && echo "sendspin-cpp tests: all passed" || { echo "sendspin-cpp tests: failures (logs in $out/*.test.log)"; exit 1; }
