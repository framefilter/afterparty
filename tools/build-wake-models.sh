#!/usr/bin/env bash
# Holt die Modelle für das Aktivierungswort (Modus "local") in ihrer neuesten Fassung aus der offiziellen Sammlung
# (ESPHome micro-wake-word-models, models/v2) und prüft sie mit wakeword-check als fremde Eingabe (laden, laufen,
# eigene Beispiele aus src/wakeword/testdata erkennen, fremde nicht).
#   tools/build-wake-models.sh   -> build/wake/<name>.{json,tflite}, build/wake/SOURCE
# Entscheidung des Besitzers (FORK_NOTES.md): neueste Fassung, keine feste Version und keine Prüfsumme. Welcher Stand
# geholt wurde (Commit, Prüfsummen), steht in der Ausgabe und in SOURCE (kommt mit aufs Gerät).
#   WAKE_WORDS="hey_jarvis okay_nabu" (Vorgabe)
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
repo=https://github.com/esphome/micro-wake-word-models
words=${WAKE_WORDS:-hey_jarvis okay_nabu}
out=$here/build/wake
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT

commit=$(git ls-remote "$repo" HEAD | cut -f1)   # folgt HEAD
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo "ERROR: cannot determine the revision of $repo" >&2; exit 1; }
echo "Wake word models: $repo @ $commit"
for w in $words; do
  [[ $w =~ ^[a-z0-9_]{1,40}$ ]] || { echo "ERROR: invalid name $w" >&2; exit 1; }
  for ext in json tflite; do
    url=https://raw.githubusercontent.com/esphome/micro-wake-word-models/$commit/models/v2/$w.$ext
    curl -fsSL --proto '=https' --tlsv1.2 --max-filesize 2000000 -o "$tmp/$w.$ext" "$url" ||   # folgt HEAD
      { echo "ERROR: download $url" >&2; exit 1; }
  done
done
# fremde Eingabe: muss laden, laufen, die eigenen Beispiele erkennen und fremde nicht (src/wakeword/testdata)
(cd "$here/src/wakeword" && go run ./cmd/wakeword-check -clips testdata "$tmp" $words)
{
  echo "source: $repo"
  echo "commit: $commit"
  echo "fetched: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  (cd "$tmp" && sha256sum -- *.json *.tflite)
} > "$tmp/SOURCE"
cat "$tmp/SOURCE"
rm -rf "$out"; mkdir -p "$out"
cp "$tmp"/* "$out/"
