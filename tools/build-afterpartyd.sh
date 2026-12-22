#!/usr/bin/env bash
# Baut afterpartyd (src/afterpartyd: Weboberfläche, WLAN-Wächter, Webradio, Wecker, Timer, Tastenbelegung, Home-Assistant-
# Anbindung) für den Invoke (ARMv7, reines Go ohne cgo).
#   tools/build-afterpartyd.sh   -> build/afterpartyd/afterpartyd
# Prüft, dass kein Demo-Code im Programm steckt: Der Demo-Modus (Screenshots und Tests der Weboberfläche, Build-Tag "demo") darf nie
# ausgeliefert werden; steht seine Marke im Ergebnis, wird es gelöscht und der Build bricht ab.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$here/build/afterpartyd"
ver=$(sh "$here/tools/version.sh")
cd "$here/src/afterpartyd"
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w -X main.version=$ver" -o "$here/build/afterpartyd/afterpartyd" .
if grep -aq "AFTERPARTY-DEMO-BUILD" "$here/build/afterpartyd/afterpartyd"; then
  rm -f "$here/build/afterpartyd/afterpartyd"
  echo "ERROR: demo code in the release program (marker AFTERPARTY-DEMO-BUILD) - aborted" >&2
  exit 1
fi
file "$here/build/afterpartyd/afterpartyd"
