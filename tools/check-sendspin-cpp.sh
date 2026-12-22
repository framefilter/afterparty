#!/usr/bin/env bash
# Gibt es ein neueres sendspin-cli-Release (sendspin-cpp-cli) als das in tools/sendspin-cpp.versions? Fragt nur die
# Tags des Upstream-Repositorys ab (git ls-remote), klont und ändert nichts.
#   tools/check-sendspin-cpp.sh        Exit 0: aktuell; 2: neueres Release (Zeile "newer: <tag>"); 1: Fehler
# Für Menschen und für den geplanten Workflow (.github/workflows/sendspin-cpp-update.yml), der dann
# tools/bump-sendspin-cpp.sh aufruft und einen Pull Request öffnet.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
versions=$here/tools/sendspin-cpp.versions
url=$(awk '$1=="src" && $2=="sendspin-cli" {print $3}' "$versions")
cur=$(awk '$1=="src" && $2=="sendspin-cli" {print $4}' "$versions")
[ -n "$url" ] && [ -n "$cur" ] || { echo "no sendspin-cli line in $versions" >&2; exit 1; }
newest=$(GIT_CONFIG_GLOBAL=/dev/null git ls-remote --tags --refs "$url" | sed -n 's|.*refs/tags/||p' |
  grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1)
[ -n "$newest" ] || { echo "no release tags at $url" >&2; exit 1; }
if [ "$newest" = "$cur" ] || [ "$(printf '%s\n%s\n' "$cur" "$newest" | sort -V | tail -n 1)" = "$cur" ]; then
  echo "sendspin-cli $cur is the newest release"
  exit 0
fi
echo "sendspin-cli $cur entered, newer release upstream"
echo "newer: $newest"
exit 2
