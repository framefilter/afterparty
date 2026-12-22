# Wird von den tools/build-*.sh eingebunden (source). Stellt drun bereit: wie `docker run --rm`, aber ohne Bind-Mounts, wenn
# die nicht funktionieren. In einem CI-Job (der Job läuft selbst in einem Container und spricht mit dem Docker des Hosts)
# sieht der Daemon das Arbeitsverzeichnis nicht: -v-Verzeichnisse blieben leer, Ergebnisse gingen verloren. Dann legt drun den
# Container an, kopiert die -v-Verzeichnisse mit `docker cp` hinein, startet ihn und kopiert die nicht schreibgeschützten
# (kein :ro) danach zurück. Sonst (lokal) ist drun einfach docker run --rm.
#   DRUN_COPY=1|0 erzwingt den Modus; Standard: Kopiermodus, wenn /.dockerenv existiert.
drun() {
  local copy=${DRUN_COPY:-auto}
  [ "$copy" = auto ] && { [ -e /.dockerenv ] && copy=1 || copy=0; }
  if [ "$copy" = 0 ]; then local rc=0; docker run --rm "$@" || rc=$?; drun_own "$@"; return $rc; fi
  local opts=() mounts=() image
  while [ $# -gt 0 ]; do
    case $1 in
      --rm) shift ;;
      -v) mounts+=("$2"); shift 2 ;;
      -e|--user|-w|--platform) opts+=("$1" "$2"); shift 2 ;;
      --userns=*) opts+=("$1"); shift ;;
      -*) echo "drun: option $1 not supported" >&2; return 2 ;;
      *) break ;;
    esac
  done
  image=$1; shift
  local cid rc=0 m host cont mode
  cid=$(docker create "${opts[@]}" "$image" "$@") || return
  for m in "${mounts[@]}"; do
    IFS=: read -r host cont mode <<<"$m"
    mkdir -p "$host"
    docker cp "$host/." "$cid:$cont" >/dev/null || rc=$?
  done
  [ $rc = 0 ] && { docker start -a "$cid" || rc=$?; }
  if [ $rc = 0 ]; then
    for m in "${mounts[@]}"; do
      IFS=: read -r host cont mode <<<"$m"
      [ "$mode" = ro ] || docker cp "$cid:$cont/." "$host/" >/dev/null || rc=$?
    done
  fi
  docker rm -f "$cid" >/dev/null 2>&1 || true
  return $rc
}

# drun_own <Argumente von drun>: Mit Docker als root (GitHub-Runner) gehören Dateien, die der Container in ein
# beschreibbares -v-Verzeichnis schreibt, root; das Bauskript könnte danach dort nichts mehr anlegen. Liegt unter einem
# beschreibbaren Mount eine fremde Datei, gibt ein kurzer Lauf desselben Images alles dem Aufrufer zurück. Mit rootless
# podman (Container-root = Aufrufer) gibt es keine fremden Dateien, dann passiert nichts.
drun_own() {
  local mounts=() image="" m host cont mode uid gid
  while [ $# -gt 0 ]; do
    case $1 in
      --rm) shift ;;
      -v) mounts+=("$2"); shift 2 ;;
      -e|--user|-w|--platform) shift 2 ;;
      -*) shift ;;
      *) image=$1; break ;;
    esac
  done
  [ -n "$image" ] || return 0
  uid=$(id -u) gid=$(id -g)
  for m in ${mounts[@]+"${mounts[@]}"}; do
    IFS=: read -r host cont mode <<<"$m"
    [ "$mode" = ro ] || [ ! -d "$host" ] && continue
    [ -n "$(find "$host" ! -user "$uid" -print -quit 2>/dev/null)" ] || continue
    docker run --rm --user 0:0 -v "$host:/fix" "$image" chown -R "$uid:$gid" /fix ||
      { echo "drun: could not hand $host back to uid $uid" >&2; return 1; }
  done
}

# fetch_verified URL SHA256 ZIEL: lädt auf dem Host (aktuelle CA) und prüft vor dem Entpacken. Für Quellen, deren Zertifikat
# der CA-Speicher im Container nicht kennt (downloads.xiph.org über ftp.osuosl.org, Xenial). Das Ziel dann mit -v DIR:/dl:ro
# einhängen; drun kopiert es im CI-Kopiermodus hinein.
fetch_verified() {
  local url=$1 sha=$2 dest=$3
  mkdir -p "$(dirname "$dest")"
  if [ -f "$dest" ] && echo "$sha  $dest" | sha256sum -c --quiet 2>/dev/null; then return 0; fi

  curl -fsSL -o "$dest" "$url" || { echo "download failed: $url" >&2; return 1; }
  echo "$sha  $dest" | sha256sum -c --quiet || { echo "wrong checksum: $url" >&2; rm -f "$dest"; return 1; }
}
