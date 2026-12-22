#!/bin/sh
# Eine Quelle für die Version: tools/version.sh (git describe nur über v-Tags). Andere Tags (Arbeitsstände) dürfen
# weder ins Programm (Geräteinfo für Home Assistant) noch in VERSION oder den Paketnamen.
#   sh tests/version_source_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
# Kein Skript fragt git selbst nach der Version
other=$(cd "$ROOT" && grep -ln 'git[^|;]* describe' tools/*.sh scripts/*.sh build.sh install.sh 2>/dev/null | grep -v '^tools/version.sh$')
check "git describe nur in tools/version.sh (sonst: $other)" '[ -z "$other" ]'
for f in tools/build-afterpartyd.sh tools/build-generic.sh tools/make-release.sh tools/make-tidal-module.sh scripts/assemble.sh; do
  check "$f nimmt tools/version.sh" 'grep -q "tools/version.sh" "$ROOT/$f"'
done
# Ein Tag ohne v näher als das letzte v-Tag: die Version kommt trotzdem vom v-Tag
g(){ git -C "$T/r" -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false -c tag.gpgsign=false "$@"; }
mkdir -p "$T/r/tools" && cp "$ROOT/tools/version.sh" "$T/r/tools/" && g init -q && g add -A && g commit -qm a && g tag v1.2.3
echo x > "$T/r/x" && g add -A && g commit -qm b && g tag arbeit-1 && echo y > "$T/r/y" && g add -A && g commit -qm c
v=$(sh "$T/r/tools/version.sh")
check "v-Tag statt des näheren Arbeits-Tags ($v)" 'case $v in v1.2.3-2-g*) true ;; *) false ;; esac'
echo z >> "$T/r/x"
check "geänderter Stand: -dirty" 'case $(sh "$T/r/tools/version.sh") in v1.2.3-2-g*-dirty) true ;; *) false ;; esac'
check "ohne git: dev" '[ "$(cd "$T" && cp "$ROOT/tools/version.sh" v.sh && GIT_DIR=/nonexistent sh v.sh)" = dev ]'
exit $fail
