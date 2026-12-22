#!/bin/sh
# ESPHome-API gegen aioesphomeapi (den Client von Home Assistant): Protokoll (src/esphomeapi) und das Gerät dahinter
# (src/afterpartyd, Tests *ESPHome*). Legt bei Bedarf ein venv an (Standard: ~/.cache/afterparty-esphome-venv,
# änderbar mit ESPHOME_VENV) mit genau den Paketen aus tools/ci/requirements-esphome.txt (wie das CI-Image); ändert
# sich die Datei, wird es neu angelegt. Ohne Netz übersprungen.
#   sh tests/esphome/run.sh
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
VENV=${ESPHOME_VENV:-${XDG_CACHE_HOME:-$HOME/.cache}/afterparty-esphome-venv}
LOCK=$ROOT/tools/ci/requirements-esphome.txt
want=$(sha256sum < "$LOCK" | cut -c1-64)
# Das venv des CI-Images (ESPHOME_VENV) hat keine Markierung, es wurde mit genau dieser Datei gebaut
if [ -x "$VENV/bin/python" ] && { [ -f "$VENV/.lock-sha256" ] || [ -z "${ESPHOME_VENV:-}" ]; } &&
	[ "$(cat "$VENV/.lock-sha256" 2>/dev/null)" != "$want" ]; then
	rm -rf "$VENV"
fi
if [ ! -x "$VENV/bin/python" ] || ! "$VENV/bin/python" -c "import aioesphomeapi" 2>/dev/null; then
	{ python3 -m venv "$VENV" && "$VENV/bin/pip" install -q --no-deps --require-hashes -r "$LOCK" &&
		echo "$want" > "$VENV/.lock-sha256"; } || {
		echo "übersprungen: venv/pip nicht verfügbar oder Installation fehlgeschlagen (Netz?)"; exit 0; }
fi
export ESPHOME_PY="$VENV/bin/python"
cd "$ROOT/src/esphomeapi" && go test -count=1 -run Aioesphomeapi .
cd "$ROOT/src/afterpartyd" && go test -count=1 -run ESPHome .
