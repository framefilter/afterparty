#!/bin/sh
# Pins aus tools/pins übertragen oder prüfen.
#   sh tools/pins.sh apply   schreibt jede Zeile von tools/pins an alle ihre Stellen
#   sh tools/pins.sh check   meldet jede Stelle, die davon abweicht (oder eine Aktion/ein Image ohne Zeile), Exit 1
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
P=$ROOT/tools/pins
mode=${1:-check}
case $mode in apply|check) ;; *) echo "usage: $0 apply|check" >&2; exit 2 ;; esac

gomods(){ ls "$ROOT"/src/*/go.mod; }
dockerfiles(){ ls "$ROOT"/tools/docker/*.Dockerfile; }
# esc: Text als festen Teil eines sed-Musters (Punkte, Schrägstriche)
esc(){ printf '%s' "$1" | sed 's/[.[\*^$/]/\\&/g'; }

bad=0
miss(){ echo "pin differs: $*" >&2; bad=1; }

# apply_line <Art> <Name> <Wert> [Tag]
apply_line(){
  case $1 in
    go) for f in $(gomods); do sed -i "s/^toolchain go.*/toolchain go$3/" "$f"; done ;;
    action) n=$(esc "$2")
            for f in $(flows); do sed -i -E "s/(uses: $n)@[0-9a-f]{40}( #.*)?\$/\\1@$3 # $4/" "$f"; done ;;
  esac
}

check_line(){
  case $1 in
    go) for f in $(gomods); do grep -qx "toolchain go$3" "$f" || miss "${f#$ROOT/}: go $3"; done ;;
    action) for f in $(flows); do
              grep -F "uses: $2@" "$f" | grep -v -q -x " *-\? *uses: $2@$3 # $4" && miss "${f#$ROOT/}: $2 $3 $4"
            done; : ;;
    image) for f in $(dockerfiles); do
             grep "^FROM $2@" "$f" | grep -v -q "^FROM $2@$3\( \|$\)" && miss "${f#$ROOT/}: $2 $3"
           done; : ;;
  esac
}

grep -v '^#' "$P" | {
  while read -r kind name val tag; do
    [ -n "$kind" ] || continue
    if [ "$kind" = go ]; then val=$name; fi
    if [ $mode = apply ]; then apply_line "$kind" "$name" "$val" "${tag:-}"; else check_line "$kind" "$name" "$val" "${tag:-}"; fi
  done
  exit $bad
} || bad=1

# jede Aktion und jedes Image braucht eine Zeile (sonst bliebe ein Pin außerhalb von tools/pins)
for a in $(cat $(flows) | sed -n -E 's/^ *-? *uses: ([^@ ]+)@.*/\1/p' | sort -u); do
  grep -q "^action $a " "$P" || miss "action $a has no line in tools/pins"
done
for i in $(cat $(dockerfiles) | sed -n -E 's/^FROM ([^@ ]+)@.*/\1/p' | sort -u); do
  grep -q "^image $i " "$P" || miss "image $i has no line in tools/pins"
done
exit $bad
