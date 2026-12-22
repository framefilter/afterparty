#!/bin/sh
# tools/build-bluez.sh baut bluez-alsa standardmäßig ohne fdk-aac (dessen Lizenz erlaubt die Weitergabe in Paketen
# nicht ohne Weiteres); AAC nur mit BLUEALSA_AAC=1 für einen eigenen Bau. Docker ist ein Skript, das die Aufrufe
# mitschreibt, gebaut wird nichts.
#   sh tests/bluez_build_aac_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p "$T/r/tools/docker" "$T/bin"; cp "$ROOT/tools/build-bluez.sh" "$ROOT/tools/docker-run.sh" "$T/r/tools/"
cat > "$T/bin/docker" <<'S'
#!/bin/sh
printf '%s\n' "$@" >> "$DOCKER_LOG"
S
chmod +x "$T/bin/docker"
run(){ : > "$T/log"; (PATH=$T/bin:$PATH DOCKER_LOG=$T/log DRUN_COPY=0 bash "$T/r/tools/build-bluez.sh") >/dev/null 2>&1; }
run
check "Standard: kein fdk-aac" '! grep -q -e fdk-aac -e "--enable-aac" -e FDKAAC "$T/log"'
check "Standard: bluez-alsa wird gebaut" 'grep -q "arkq/bluez-alsa" "$T/log"'
BLUEALSA_AAC=1; export BLUEALSA_AAC; run; unset BLUEALSA_AAC
check "BLUEALSA_AAC=1: mit fdk-aac" 'grep -q "mstorsjo/fdk-aac" "$T/log" && grep -q -e "--enable-aac" "$T/log"'
exit $fail
