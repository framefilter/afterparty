#!/bin/sh
# Installiert Afterparty auf einem beliebigen Linux mit systemd und ALSA (Zielgerät "generic"), aus dem entpackten
# Paket afterparty-<Version>-generic-<arch>.tar.gz:
#   mkdir ap && tar -xzf afterparty-*-generic-*.tar.gz -C ap && sudo sh ap/setup.sh
#   sudo sh ap/setup.sh --dir /opt/afterparty --password geheim --port 8080 --name Küche
#   sudo sh @DIR@/setup.sh --uninstall          (Einstellungen bleiben; mit --purge auch die)
#   sudo sh @DIR@/setup.sh --module afterparty-tidal-*.tar.gz     Modul nachrüsten (z. B. Tidal Connect)
#   sudo sh @DIR@/setup.sh --remove-module tidal                    Modul wieder entfernen
# Ein zweiter Aufruf mit einem neueren Paket aktualisiert (Einstellungen, Schlüssel und Kopplungen bleiben).
# Musikdienste anderer Projekte kommen aus den Paketen des Systems, z. B. Debian/Raspberry Pi OS:
#   apt install alsa-utils librespot shairport-sync gmediarender snapclient bluez-alsa-utils
# Fehlt eines, zeigt die Oberfläche den Dienst als "nicht installiert".
set -eu
src=$(cd "$(dirname "$0")" && pwd)
DIR=@DIR@ PW="" PORT="" NAME="" MODE=install MOD=
while [ $# -gt 0 ]; do
  case $1 in
    --dir) DIR=$2; shift 2 ;;
    --password) PW=$2; shift 2 ;;
    --port) PORT=$2; shift 2 ;;
    --name) NAME=$2; shift 2 ;;
    --uninstall) MODE=uninstall; shift ;;
    --purge) MODE=purge; shift ;;
    --module) MODE=module; MOD=$2; shift 2 ;;
    --remove-module) MODE=rmmodule; MOD=$2; shift 2 ;;
    -h|--help) sed -n '2,11p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
[ "$(id -u)" = 0 ] || { echo "please run as root (sudo)" >&2; exit 1; }
command -v systemctl >/dev/null || { echo "systemd missing (systemctl)" >&2; exit 1; }
UNIT=/etc/systemd/system/afterparty.service
restart(){ systemctl is-active -q afterparty.service 2>/dev/null && systemctl restart afterparty.service || true; }

# Module: eigene Dateien (MODULE: name, arch, check) nach $DIR; welche es waren, merkt modules/<name>.files fürs Entfernen
module_remove(){
  list=$DIR/modules/$1.files
  [ -f "$list" ] || { echo "module $1 is not installed" >&2; return 1; }
  while IFS= read -r f; do [ -n "$f" ] && rm -f "$DIR/$f"; done < "$list"
  # nur die Ordner des Moduls, und nur wenn leer (tiefste zuerst)
  sed 's|/[^/]*$||' "$list" | grep / | sort -ru | while IFS= read -r d; do
    while [ -n "$d" ] && [ "$d" != . ]; do rmdir "$DIR/$d" 2>/dev/null || break; d=${d%/*}; [ "$d" = "${d%/*}" ] && { rmdir "$DIR/$d" 2>/dev/null; break; }; done
  done
  rm -f "$list" "$DIR/modules/$1.module"
}
if [ $MODE = module ]; then
  [ -f "$DIR/hook.sh" ] || { echo "Afterparty is not installed in $DIR" >&2; exit 1; }
  [ -f "$MOD" ] || { echo "file $MOD missing" >&2; exit 1; }
  tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
  tar -xzf "$MOD" -C "$tmp"
  [ -f "$tmp/MODULE" ] || { echo "$MOD is not a Afterparty module" >&2; exit 1; }
  name=$(sed -n 's/^name=\([a-z0-9-]*\)$/\1/p' "$tmp/MODULE"); march=$(sed -n 's/^arch=//p' "$tmp/MODULE")
  [ -n "$name" ] || { echo "module without a valid name" >&2; exit 1; }
  case $(uname -m)/$march in */any|armv7l/armhf|armv8l/armhf|aarch64/armhf|x86_64/amd64|aarch64/arm64) ;; *)
    echo "module for $march, this computer is $(uname -m)" >&2; exit 1 ;; esac
  [ -f "$DIR/modules/$name.files" ] && module_remove "$name"
  mkdir -p "$DIR/modules"
  (cd "$tmp" && find . -type f ! -name MODULE | sed 's|^\./||') > "$DIR/modules/$name.files"
  cp "$tmp/MODULE" "$DIR/modules/$name.module"
  (cd "$tmp" && tar -cf - --exclude=./MODULE .) | (cd "$DIR" && tar -xf - --no-same-owner)
  chk=$(sed -n 's/^check=//p' "$tmp/MODULE")
  [ -z "$chk" ] || (cd "$DIR" && AFTERPARTY_DIR=$DIR sh $chk) || echo "Module $name installed, but not ready to start yet (see above)" >&2
  restart
  echo "Module $name $(sed -n 's/^version=//p' "$tmp/MODULE") installed ($(du -sh "$DIR" | cut -f1) in total in $DIR)"
  exit 0
fi
if [ $MODE = rmmodule ]; then
  module_remove "$MOD" || exit 1
  restart
  echo "Module $MOD removed"
  exit 0
fi

if [ $MODE != install ]; then
  systemctl disable --now afterparty.service 2>/dev/null || true
  rm -f $UNIT; systemctl daemon-reload
  if [ $MODE = purge ]; then rm -rf "$DIR"; echo "Afterparty removed (with settings)"
  else
    for f in hook.sh target.sh migrate.sh apply-update.sh setup.sh asound-music.conf afterparty.service config.example VERSION ARCH .remove; do rm -f "$DIR/$f"; done
    for l in "$DIR"/modules/*.files; do [ -f "$l" ] && module_remove "$(basename "$l" .files)"; done
    rm -rf "${DIR:?}/bin" "${DIR:?}/lib" "${DIR:?}/services" "${DIR:?}/modules"
    echo "Afterparty removed; settings remain in $DIR (--purge deletes them)"
  fi
  exit 0
fi

[ -f "$src/hook.sh" ] && [ -f "$src/target.sh" ] || { echo "$src is not an unpacked Afterparty package" >&2; exit 1; }
arch=$(cat "$src/ARCH" 2>/dev/null || echo ?)
case $(uname -m)/$arch in x86_64/amd64|aarch64/arm64|armv7l/armv7|armv8l/armv7|aarch64/armv7) ;; *)
  echo "package for $arch, this computer is $(uname -m)" >&2; exit 1 ;; esac
command -v aplay >/dev/null || echo "Note: aplay missing (package alsa-utils) - Spotify and Snapcast need it"

first=0; [ -f "$DIR/config" ] || first=1
running=0; systemctl is-active -q afterparty.service 2>/dev/null && running=1
[ $running = 1 ] && systemctl stop afterparty.service
mkdir -p "$DIR"
if [ "$src" != "$(cd "$DIR" && pwd)" ]; then
  # Programme und Skripte ersetzen, Einstellungen bleiben
  (cd "$src" && tar -cf - --exclude=./config --exclude=./authorized_keys .) | (cd "$DIR" && tar -xf -)
  if [ -f "$src/.remove" ]; then sed 's|^/*||' "$src/.remove" | while read -r f; do [ -n "$f" ] && rm -f "$DIR/$f"; done; fi
fi
if [ $first = 1 ]; then
  sed -e "s|^DEVICE_NAME=.*|DEVICE_NAME=\"${NAME:-Afterparty}\"|" -e "s|^WEB_PORT=.*|WEB_PORT=\"${PORT:-8080}\"|" \
    "$DIR/config.example" > "$DIR/config"
  tz=$(timedatectl show -p Timezone --value 2>/dev/null || true)
  [ -n "$tz" ] && sed -i "s|^TIMEZONE=.*|TIMEZONE=\"$tz\"|" "$DIR/config"
  chmod 600 "$DIR/config"
else
  [ -n "$NAME" ] && sed -i "s|^DEVICE_NAME=.*|DEVICE_NAME=\"$NAME\"|" "$DIR/config"
  [ -n "$PORT" ] && sed -i "s|^WEB_PORT=.*|WEB_PORT=\"$PORT\"|" "$DIR/config"
fi
if [ -n "$PW" ]; then
  printf '%s\n' "$PW" | AFTERPARTY_DIR="$DIR" "$DIR/bin/afterpartyd" -set-password -config "$DIR/config"
elif [ $first = 1 ]; then
  echo "No password given: afterpartyd creates one and stores it in $DIR/initial-password (root only) until you set your own."
fi
sed "s|^Environment=AFTERPARTY_DIR=.*|Environment=AFTERPARTY_DIR=$DIR|; s|^ExecStart=.*|ExecStart=/bin/sh $DIR/hook.sh|" \
  "$DIR/afterparty.service" > $UNIT
systemctl daemon-reload
systemctl enable --now afterparty.service
port=$(sed -n 's/^WEB_PORT="\{0,1\}\([0-9]*\).*/\1/p' "$DIR/config" | head -n 1)
echo "Afterparty $(cat "$DIR/VERSION" 2>/dev/null) running: http://$(hostname):${port:-80}/"
