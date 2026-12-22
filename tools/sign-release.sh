#!/usr/bin/env bash
# Signiert fertige Release-Pakete (dist/afterparty-<Version>-<Paket>.tar.gz): Version und Zielgerät stammen aus dem
# Dateinamen, die Signatur (.sig daneben) deckt beide und die Prüfsumme ab. Damit kann ein Release ohne Schlüssel
# gebaut (Release-Workflow) und dort signiert werden, wo der Schlüssel liegt.
#   tools/sign-release.sh --key <geheimer-schlüssel> dist/afterparty-*.tar.gz
# Schlüssel auch über AFTERPARTY_SIGNING_KEY (Inhalt, Base64). Steht ein Schlüssel in docs/release-key.pub, wird
# jede Signatur gleich damit geprüft (eine andere Datei mit AFTERPARTY_RELEASE_PUB, für Tests mit eigenem Schlüssel).
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
KEY=""
[ "${1:-}" = --key ] && { KEY=${2:?}; shift 2; }
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
if [ -z "$KEY" ] && [ -n "${AFTERPARTY_SIGNING_KEY:-}" ]; then
  KEY=$tmp/key; printf '%s\n' "$AFTERPARTY_SIGNING_KEY" > "$KEY"; chmod 600 "$KEY"
fi
[ -n "$KEY" ] || { echo "no signing key: --key <file> or AFTERPARTY_SIGNING_KEY" >&2; exit 2; }
[ $# -gt 0 ] || { echo "no packages given" >&2; exit 2; }
KEY=$(cd "$(dirname "$KEY")" && pwd)/$(basename "$KEY")
pub=$(grep -v "^#" "${AFTERPARTY_RELEASE_PUB:-$here/docs/release-key.pub}" 2>/dev/null | head -n 1 || true)
re='^afterparty-(v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9]+-g[0-9a-f]+)?)-([a-z0-9-]+)\.tar\.gz$'
for pkg in "$@"; do
  # Geräte nehmen nur höhere Versionen der Form v1.2.3 an
  [[ $(basename "$pkg") =~ $re ]] || { echo "$pkg: name is not afterparty-<v1.2.3>-<package>.tar.gz" >&2; exit 1; }
  ver=${BASH_REMATCH[1]} name=${BASH_REMATCH[3]}
  abs=$(cd "$(dirname "$pkg")" && pwd)/$(basename "$pkg")
  (cd "$here/src/relsign" && go run . sign "$KEY" "$abs" "$ver" "$name")
  if [ -n "$pub" ]; then (cd "$here/src/relsign" && go run . verify "$pub" "$abs"); fi
  echo "signed $(basename "$pkg"): $ver $name"
done
