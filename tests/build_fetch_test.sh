#!/usr/bin/env bash
# Quellarchive von downloads.xiph.org kennt der CA-Speicher der Build-Container nicht (Xenial). Kein Build-Skript lädt sie
# im Container; fetch_verified (tools/docker-run.sh) lädt auf dem Host und weist eine falsche Prüfsumme ab. Ohne Netz.
#   bash tests/build_fetch_test.sh
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT

if grep -n 'wget.*downloads\.xiph\.org' "$ROOT"/tools/build-*.sh; then
  echo "FEHLER: wget von downloads.xiph.org im Container (fetch_verified nutzen)"; exit 1
fi

# Jeder Download in einem Bauskript wird geprüft: wget/curl höchstens zwei Zeilen vor "sha256sum -c" (oder
# fetch_verified), jedes "git clone" höchstens drei Zeilen vor dem Vergleich [ "$(git rev-parse HEAD)" = ... ] (Tag
# auf den erwarteten Commit). Ausnahme nur mit der Markierung "folgt HEAD" (Entscheidungen in FORK_NOTES.md).
unchecked=$(awk '
  /^[[:space:]]*#/ { next }
  /(wget|curl) +-/ && !/fetch_verified/ && !/folgt HEAD/ { w[FILENAME ":" FNR] = FNR; wf[FILENAME ":" FNR] = FILENAME }
  /git clone/ && !/folgt HEAD/ { g[FILENAME ":" FNR] = FNR; gf[FILENAME ":" FNR] = FILENAME }
  /sha256sum -c/ { for (k in w) if (wf[k] == FILENAME && FNR - w[k] <= 2) delete w[k] }
  /rev-parse HEAD\)" = / { for (k in g) if (gf[k] == FILENAME && FNR - g[k] <= 3) delete g[k] }
  END { for (k in w) print "ungeprüfter Download " k; for (k in g) print "ungeprüfter Klon " k }
' "$ROOT"/tools/build-*.sh)
if [ -n "$unchecked" ]; then echo "$unchecked"; echo "FEHLER: Download ohne Prüfung"; exit 1; fi

# Das musl-Image ist Alpine: sein sha256sum (BusyBox) kennt keine langen Optionen wie --quiet, der Bau bräche dort ab
long=$(grep -l 'invoke-armv7-musl' "$ROOT"/tools/build-*.sh | xargs grep -nE '^[^#]*sha256sum[^|;]* --[a-z]' /dev/null || :)
if [ -n "$long" ]; then echo "$long"; echo "FEHLER: lange sha256sum-Option im Alpine-Image (BusyBox): -cs nehmen"; exit 1; fi

# Fremde Basis-Images nur mit Digest (eigene invoke-* sind lokal gebaut; "FROM <Stufe>" nennt eine Stufe derselben Datei)
unpinned=$(for f in "$ROOT"/tools/docker/*.Dockerfile; do
  grep '^FROM ' "$f" | grep -v 'FROM invoke-' | grep -v '@sha256:[0-9a-f]\{64\}' | while read -r _ img _; do
    grep -q -i "^FROM .* AS $img\$" "$f" || echo "$f: FROM $img"
  done; done)
if [ -n "$unpinned" ]; then echo "$unpinned"; echo "FEHLER: Basis-Image ohne Digest"; exit 1; fi

# Jeder Patch in tools/patches wird von einem Bauskript angewendet (git apply /patches/<name> oder Zeile in einer
# .series-Datei, die das Bauskript abarbeitet)
for p in "$ROOT"/tools/patches/*.patch; do
  grep -q "git apply /patches/$(basename "$p")" "$ROOT"/tools/build-*.sh ||
    grep -q "^[a-z-]* *$(basename "$p")$" "$ROOT"/tools/patches/*.series ||
    { echo "FEHLER: $(basename "$p") wird nirgends angewendet"; exit 1; }
done

. "$ROOT/tools/docker-run.sh"
echo payload > "$T/src"
good=$(sha256sum "$T/src" | cut -d' ' -f1)

fetch_verified "file://$T/src" "$good" "$T/dl/ok" || { echo "FEHLER: gültige Prüfsumme abgewiesen"; exit 1; }
[ -f "$T/dl/ok" ] || { echo "FEHLER: Datei fehlt"; exit 1; }

if fetch_verified "file://$T/src" "$(printf 0%.0s $(seq 64))" "$T/dl/bad" 2>/dev/null; then
  echo "FEHLER: falsche Prüfsumme angenommen"; exit 1
fi
[ ! -f "$T/dl/bad" ] || { echo "FEHLER: Datei mit falscher Prüfsumme bleibt liegen"; exit 1; }
echo "ok"
