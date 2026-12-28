#!/usr/bin/env bash
# Baut den Sendspin-Player (sendspin-go) für den Invoke: Go + cgo gegen glibc 2.23 armhf
# (Xenial-Cross). miniaudio lädt libasound.so.2 des Geräts zur Laufzeit; libopus statisch.
#   tools/build-sendspin.sh [tag commit]   -> build/sendspin/sendspin-player
# Die Prüfsummen unten sind gegen die veröffentlichten Werte geprüft (Go: Liste auf go.dev/dl, opus: SHA256SUMS.txt
# von xiph). Bei neuen Versionen Version und Prüfsumme zusammen anpassen und die Herkunft erneut kontrollieren.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tools/docker-run.sh"
tag=${1:-v1.8.2}
# Commit des Tags (git ls-remote), bei einem anderen Tag als zweites Argument angeben
commit=${2:-830294f67f2a19607a7cdab0e11a3a3f71bd2749}
out=$here/build/sendspin
GO_VER=1.27.1
GO_SHA=63d339f0da5ab53635a56f2490a7984dfe12dfcff22ad749f63edaf590168445
OPUS_VER=1.6.1
OPUS_SHA=6ffcb593207be92584df15b32466ed64bbec99109f007c82205f0194572411a1
mkdir -p "$out" "$here/build/go-cache"
# downloads.xiph.org: Zertifikat im Xenial-Container unbekannt, darum auf dem Host laden und prüfen
fetch_verified "https://downloads.xiph.org/releases/opus/opus-$OPUS_VER.tar.gz" $OPUS_SHA "$here/build/dl/opus-$OPUS_VER.tar.gz"
drun -v "$out:/out" -v "$here/build/go-cache:/root/go" -v "$here/build/dl:/dl:ro" -v "$here/tools/patches:/patches:ro" -e TAG="$tag" -e COMMIT="$commit" \
  -e GO_VER=$GO_VER -e GO_SHA=$GO_SHA -e OPUS_VER=$OPUS_VER -e OPUS_SHA=$OPUS_SHA invoke-xenial-armhf bash -euc '
  cd /tmp && wget -q https://go.dev/dl/go$GO_VER.linux-amd64.tar.gz
  echo "$GO_SHA  go$GO_VER.linux-amd64.tar.gz" | sha256sum -c --quiet
  tar xzf go$GO_VER.linux-amd64.tar.gz
  # libopus aktuell und statisch (Xenial hat 1.1.2, zu alt für hraban/opus)
  tar xzf /dl/opus-$OPUS_VER.tar.gz
  (cd opus-$OPUS_VER && ./configure -q --host=arm-linux-gnueabihf --prefix=/opt/opus --enable-static --disable-shared \
     --disable-doc --disable-extra-programs CFLAGS="-O2 -fPIC -mfpu=neon" >/dev/null && make -s -j$(nproc) >/dev/null && make -s install >/dev/null)
  { echo "go $GO_VER $GO_SHA"; echo "opus $OPUS_VER $OPUS_SHA"; } > /out/opus.sha256
  export PATH=/tmp/go/bin:$PATH
  mkdir -p /tmp/pc && cat > /tmp/pc/opus.pc <<PC
Name: opus
Description: opus (statisch)
Version: $OPUS_VER
Cflags: -I/opt/opus/include/opus
Libs: /opt/opus/lib/libopus.a -lm
PC
  git clone -q --depth 1 --branch "$TAG" https://github.com/Sendspin/sendspin-go.git && cd sendspin-go
  [ "$(git rev-parse HEAD)" = "$COMMIT" ] || { echo "ERROR: $TAG is not commit $COMMIT" >&2; exit 1; }
  git rev-parse HEAD > /out/source.commit
  # Invoke: miniaudio spinnt mit mmap auf dmix/softvol (ein Kern 100 % beim Abspielen) -> kein mmap (ab v1.8.2 setzt
  # sendspin-go das selbst; ältere Stände bekommen es hier)
  grep -q "Alsa.NoMMap = 1" pkg/audio/output/malgo.go || \
    sed -i "s/^\(\s*\)deviceConfig.PeriodSizeInMilliseconds = 20$/&\n\1deviceConfig.Alsa.NoMMap = 1/" pkg/audio/output/malgo.go
  grep -q "Alsa.NoMMap = 1" pkg/audio/output/malgo.go
  # Gerät freigeben, sobald nichts mehr spielt (Ende des Stroms, Verbindungsabbruch): Afterparty erkennt Sendspin am
  # offenen ALSA-Gerät; ohne Freigabe galt es nach dem ersten Abspielen dauerhaft als spielend
  git apply /patches/sendspin-release-output.patch
  # Server gefunden: mDNS-Suche beenden. Sonst fragt der Player alle 3 s weiter und lässt je Antwort eine blockierte
  # Goroutine zurück (Speicher wächst, solange er läuft); eine Wiederfindung bekäme zudem eine veraltete Adresse
  git apply /patches/sendspin-discovery-stop.patch
  # Neustart durch den Dienstverwalter (SIGTERM): Abschied mit "restart" statt "shutdown" und sauberer Close-Frame.
  # Mit "shutdown" nimmt der Server den Player sofort aus der Gruppe, Music Assistant hält die Wiedergabe an und
  # setzt sie nach dem Wiederverbinden nicht fort
  git apply /patches/sendspin-goodbye-restart.patch
  # client/state nach aktueller Spezifikation: "available" statt player.state, Lautstärke 0 und "nicht stumm" werden
  # gemeldet (vorher weggelassen, der Server behielt den alten Wert), Zeitwerte und Befehle in jedem Zustand, nach dem
  # Wiederverbinden die echte Lautstärke statt 100; Bildrolle abschaltbar (der Lautsprecher hat keine Anzeige)
  git apply /patches/sendspin-spec-state.patch
  git apply /patches/sendspin-search-pause.patch
  # Lautstärke über einen Neustart merken (SENDSPIN_PLAYER_VOLUME_FILE), statt immer mit 100 % zu beginnen
  git apply /patches/sendspin-volume-file.patch
  # Lautstärke des Geräts statt einer eigenen Verstärkung (--external-volume) und Steuer-Socket für afterpartyd
  git apply /patches/sendspin-external-volume.patch
  # mDNS library: an address listed before its SRV record was dropped, and the server only found if its answer came twice
  go mod download github.com/hashicorp/mdns
  cp -r "$(go list -m -f "{{.Dir}}" github.com/hashicorp/mdns)" /tmp/mdns && chmod -R u+w /tmp/mdns
  (cd /tmp/mdns && git apply /patches/sendspin-mdns-record-order.patch)
  go mod edit -replace github.com/hashicorp/mdns=/tmp/mdns
  CGO_ENABLED=0 go test -run TestAddressBeforeSRV github.com/hashicorp/mdns
  export CGO_ENABLED=1 GOOS=linux GOARCH=arm GOARM=7 CC=arm-linux-gnueabihf-gcc PKG_CONFIG_LIBDIR=/tmp/pc
  go build -trimpath -tags nolibopusfile -ldflags "-s -w" -o /out/sendspin-player .
  arm-linux-gnueabihf-readelf -d /out/sendspin-player | grep NEEDED > /out/needed.txt
  arm-linux-gnueabihf-objdump -T /out/sendspin-player | awk "/UND/{print \$NF}" | sort -u > /out/undefined.txt
'
file "$out/sendspin-player"; cat "$out/needed.txt"
