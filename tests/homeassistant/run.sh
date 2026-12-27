#!/bin/sh
# Mit der Vergleichsbibliothek von Home Assistant (AwesomeVersion): die Versionen der Update-Entität (ESPHome-API)
# (test_version_order.py).
# Legt bei Bedarf ein venv an (Standard: ~/.cache/afterparty-ha-venv, änderbar mit HA_VENV) mit genau den Paketen aus
# tools/ci/requirements-ha.txt (wie das CI-Image) und startet pytest. Ändert sich die Datei, wird das venv neu angelegt.
# Aufruf aus beliebigem Verzeichnis: tests/homeassistant/run.sh [pytest-Optionen]
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
VENV=${HA_VENV:-${XDG_CACHE_HOME:-$HOME/.cache}/afterparty-ha-venv}
LOCK=$HERE/../../tools/ci/requirements-ha.txt
want=$(sha256sum < "$LOCK" | cut -c1-64)
# Das venv des CI-Images (HA_VENV) hat keine Markierung, es wurde mit genau dieser Datei gebaut
if [ -x "$VENV/bin/python" ] && [ -f "$VENV/.lock-sha256" ] && [ "$(cat "$VENV/.lock-sha256")" != "$want" ]; then
	echo "requirements-ha.txt geändert: lege venv neu an"; rm -rf "$VENV"
fi

if [ ! -x "$VENV/bin/python" ]; then
	PY=""
	for c in python3.13 python3.12; do
		if command -v "$c" >/dev/null 2>&1; then PY=$c; break; fi
	done
	if [ -z "$PY" ]; then
		echo "übersprungen: Python 3.12 oder 3.13 nicht gefunden (Home Assistant braucht >= 3.12)"
		exit 0
	fi
	echo "lege venv an: $VENV ($PY)"
	if command -v uv >/dev/null 2>&1; then
		uv venv -q -p "$(command -v "$PY")" "$VENV" &&
			VIRTUAL_ENV=$VENV uv pip install -q --no-deps --require-hashes -r "$LOCK" || {
			echo "übersprungen: Installation fehlgeschlagen (Netz?)"; exit 0; }
	else
		"$PY" -m venv "$VENV" && "$VENV/bin/pip" install -q --no-deps --require-hashes -r "$LOCK" || {
			echo "übersprungen: venv/pip nicht verfügbar oder Installation fehlgeschlagen"; exit 0; }
	fi
	echo "$want" > "$VENV/.lock-sha256"
fi

cd "$HERE"
exec "$VENV/bin/python" -m pytest -c pytest.ini -q -p no:logging --timeout=30 "$@" .
