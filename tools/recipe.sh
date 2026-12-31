#!/bin/sh
# Checksum of what decides how a program is built: tools/build-NAME.sh without its comments, and its patches. The build
# script leaves it beside the result (build/NAME/recipe); make-release.sh refuses a program whose recipe has changed since.
#   tools/recipe.sh NAME
set -eu
cd "$(dirname "$0")/.."
{ grep -v '^[[:space:]]*#' "tools/build-$1.sh"
  for p in tools/patches/"$1"-* tools/patches/lib*; do [ "$1" = librespot ] || case $p in tools/patches/lib*) continue ;; esac; [ ! -f "$p" ] || cat "$p"; done
} | sha256sum | cut -d' ' -f1
