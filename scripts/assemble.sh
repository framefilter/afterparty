#!/usr/bin/env bash
# Stellt die Dateien des Installationsverzeichnisses (Invoke: /data/afterparty) aus build/, dem gemeinsamen Teil
# device/afterparty/ und dem Teil des Zielgeräts targets/<ziel>/ zusammen (ohne Einstellungen und Schlüssel).
# Genutzt von install.sh, tools/make-release.sh und targets/generic (Paket für beliebiges Linux).
#   scripts/assemble.sh <Ziel-Verzeichnis> [--target invoke|generic] [--arch amd64|arm64|armv7] [--tidal] [--no-wake]
# Ergebnis: <Ziel-Verzeichnis>/ mit hook.sh, target.sh, asound-music.conf, bin/, lib/ladspa/, services/, VERSION und
# .remove (Dateien früherer Versionen, die entfallen). Gerätespezifisches legt targets/<ziel>/assemble.sh dazu.
set -euo pipefail
cd "$(dirname "$0")/.."
S=${1:?target directory missing}; shift
TARGET=invoke TIDAL=0 ARCH="" WAKE=1
while [ $# -gt 0 ]; do
  case $1 in
    --target) TARGET=${2:?}; shift 2 ;;
    --arch) ARCH=${2:?}; shift 2 ;;
    --tidal) TIDAL=1; shift ;;
    --no-wake) WAKE=0; shift ;;   # ohne Modelle für das Aktivierungswort (Tests ohne Netz)
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
d=device/afterparty t=targets/$TARGET
[ -f "$t/target.env" ] || { echo "unknown target $TARGET (targets/*)" >&2; exit 2; }
DIR="" OUT="" CARD=""
# shellcheck disable=SC1090
. "$t/target.env"
mkdir -p "$S"/{bin,services,lib/ladspa}
cp "$d/hook.sh" "$d/migrate.sh" "$d/apply-update.sh" "$t/target.sh" "$S/"
cp "$d"/bin/* "$S/bin/"   # Hilfsskripte (alsa-quiet)
# Modelle für das Aktivierungswort: beim Bauen geholt (tools/build-wake-models.sh, neueste Fassung) und geprüft
if [ $WAKE = 1 ]; then
  [ -f build/wake/SOURCE ] || { echo "wake word models missing: tools/build-wake-models.sh (or --no-wake)" >&2; exit 1; }
  mkdir -p "$S/share/wake" && cp build/wake/* "$d"/share/wake/NOTICE "$S/share/wake/"
fi
# Tonkette: Teil des Zielgeräts, dann der gemeinsame; Platzhalter aus target.env
# (die erste Zeile merkt sich den eingebauten Pfad: der Hook schreibt ihn um, wenn die Installation woanders liegt)
{ echo "# afterparty-dir: $DIR"; cat "$t/asound-target.conf"; echo; cat "$d/asound-music.conf"; } |
  sed -e "s|@AFTERPARTY_DIR@|$DIR|g" -e "s|@OUT@|$OUT|g" -e "s|@CARD@|$CARD|g" > "$S/asound-music.conf"
for f in "$d"/services/*.sh "$t"/services/*.sh; do
  [ -f "$f" ] || continue
  case $(basename "$f") in tidal-*) [ $TIDAL = 1 ] || continue ;; esac
  cp "$f" "$S/services/"
done
# Lizenztexte der Programme anderer Projekte (tools/third-party.py licenses), gepackt: auf /data ist wenig Platz
mkdir -p "$S/lib/licenses"
for f in "$d"/licenses/*.txt; do gzip -9n < "$f" > "$S/lib/licenses/$(basename "$f").gz"; done
cp THIRD_PARTY.md "$S/lib/licenses/"
# Gerätespezifisches (Programme, Systemdateien)
# shellcheck disable=SC1090
. "$t/assemble.sh"
sh tools/version.sh > "$S/VERSION"
# entfallene Dateien älterer Versionen (volume-sync: jetzt in afterpartyd; bis Oktober 2026 hieß alles "invoke")
printf '%s\n' services/volume-sync.sh services/invoked.sh bin/invoked lib/ladspa/invoke-viz-tap.so lib/ladspa/invoke-eq.so >> "$S/.remove"
# bis Dezember 2026 hieß das Projekt "Leuchtfeuer"
printf '%s\n' bin/leuchtfeuerd services/leuchtfeuerd.sh lib/ladspa/leuchtfeuer-viz-tap.so lib/ladspa/leuchtfeuer-eq.so \
  lib/leuchtfeuer-manifest.sha256 >> "$S/.remove"
chmod 755 "$S"/*.sh "$S"/bin/* "$S"/services/*.sh
# Prüfsumme und Rechte aller Dateien ("<sha256> <Modus> ./<Pfad>"): der Hook ersetzt damit Dateien, die nicht root
# gehören, durch eigene Kopien (nur bei gleichem Inhalt, Rechte von hier). Unter lib/, weil ältere Fassungen von
# afterpartyd nur bekannte Pfade auspacken.
mkdir -p "$S/lib"
(cd "$S" && find . -type f ! -path ./lib/afterparty-manifest.sha256 ! -name .remove | LC_ALL=C sort |
  while IFS= read -r f; do echo "$(sha256sum "$f" | cut -d' ' -f1) $(stat -c %a "$f") $f"; done) \
  > "$S/lib/afterparty-manifest.sha256"
