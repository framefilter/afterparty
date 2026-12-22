#!/bin/sh
# ESPHome-API gegen aioesphomeapi (den Client von Home Assistant): Protokoll (src/esphomeapi) und das Gerät dahinter
# (src/afterpartyd, Tests *ESPHome*). Legt bei Bedarf ein venv an (Standard: ~/.cache/afterparty-esphome-venv,
#   sh tests/esphome/run.sh
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
VENV=${ESPHOME_VENV:-${XDG_CACHE_HOME:-$HOME/.cache}/afterparty-esphome-venv}
if [ ! -x "$VENV/bin/python" ] || ! "$VENV/bin/python" -c "import aioesphomeapi" 2>/dev/null; then
		echo "übersprungen: venv/pip nicht verfügbar oder Installation fehlgeschlagen (Netz?)"; exit 0; }
fi
export ESPHOME_PY="$VENV/bin/python"
cd "$ROOT/src/esphomeapi" && go test -count=1 -run Aioesphomeapi .
cd "$ROOT/src/afterpartyd" && go test -count=1 -run ESPHome .
