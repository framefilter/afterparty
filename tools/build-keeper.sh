#!/usr/bin/env bash
# Builds keeper, which starts and watches the services (src/keeper, plain Go, no cgo), for the Invoke (ARMv7).
#   tools/build-keeper.sh   -> build/keeper/keeper
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$here/build/keeper"
cd "$here/src/keeper"
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$here/build/keeper/keeper" .
file "$here/build/keeper/keeper"
