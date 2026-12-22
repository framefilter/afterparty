#!/bin/sh
# Weboberfläche in echten Browser-Engines (Playwright): WebKit (iPhone 13, iPhone SE: wie Safari auf iOS), Chromium
# (Pixel 7: wie Chrome auf Android), Firefox (390 px), dazu 320 px Breite. Braucht Python mit dem Paket playwright und
# die installierten Browser (python -m playwright install webkit firefox chromium); sonst übersprungen. Das Python wählt
# PLAYWRIGHT_PY, sonst ~/.cache/afterparty-playwright-venv, sonst python3. LF_SHOTS=<Ordner> legt Bildschirmfotos ab.
#   sh tests/browsers/run.sh
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
VENV=${XDG_CACHE_HOME:-$HOME/.cache}/afterparty-playwright-venv
PY=${PLAYWRIGHT_PY:-}
[ -n "$PY" ] || { [ -x "$VENV/bin/python" ] && PY="$VENV/bin/python"; } || PY=python3
if ! "$PY" -c "import playwright" 2>/dev/null; then
	echo "übersprungen: kein Python mit playwright (PLAYWRIGHT_PY setzen)"; exit 0
fi
BIN=$(mktemp -d)
trap 'rm -rf "$BIN"' EXIT
(cd "$ROOT/src/afterpartyd" && go build -tags demo -o "$BIN/afterpartyd-demo" .)
"$PY" "$ROOT/tests/browsers/mobile_test.py" "$BIN/afterpartyd-demo" "$ROOT/demo/world.json"
