#!/usr/bin/env bash
# Die CI auf diesem Rechner, mit denselben Befehlen und demselben Image wie GitHub Actions:
#   tools/ci-local.sh [--committed] [checks go scripts sendspin ...]
# Ohne Angabe: checks, go und scripts (wie ci.yml bei jedem Push), parallel. sendspin: die Jobs von sendspin-cpp.yml
# (Cross-gcc, Bau, Tests unter qemu-arm, Reproduzierbarkeit), nacheinander auf dem Rechner (braucht docker/podman).
# Der Cross-gcc kommt wie in der CI vorgebaut (toolchain-fetch, braucht gh mit Zugriff auf das Repository);
# CI_LOCAL_TOOLCHAIN=build baut ihn stattdessen hier (tools/build-cross-gcc.sh, einige Minuten).
# Die Gruppen laufen im CI-Image (tools/ci-image.sh; gebaut, falls es mit dem aktuellen Schlüssel fehlt) mit den
# Dateien des Arbeitsbaums (im Index und nicht ignorierte neue), --committed: nur HEAD. Protokolle: $CI_LOCAL_LOGS
# (Standard: ${TMPDIR:-/tmp}/afterparty-ci-local). Exit 0 nur, wenn alles besteht.
set -uo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
committed=""
[ "${1:-}" = --committed ] && { committed=--committed; shift; }
jobs=("$@"); [ ${#jobs[@]} -gt 0 ] || jobs=(checks go scripts)
logs=${CI_LOCAL_LOGS:-${TMPDIR:-/tmp}/afterparty-ci-local}
rm -rf "$logs"; mkdir -p "$logs"
groups=() sendspin=0
for j in "${jobs[@]}"; do
  case $j in checks|go|scripts) groups+=("$j") ;; sendspin) sendspin=1 ;;
    *) echo "unknown job: $j (checks go scripts sendspin)" >&2; exit 2 ;; esac
done
fail=0 summary=""
note(){ summary="$summary$(printf '%-9s %-6s %4s s' "$1" "$2" "$3")"$'\n'; [ "$2" = ok ] || fail=1; }

if [ ${#groups[@]} -gt 0 ]; then
  s=$(date +%s)
  bash "$here/tools/ci-image.sh" build > "$logs/image.log" 2>&1 || { cat "$logs/image.log"; exit 1; }
  note image ok $(( $(date +%s) - s ))
  for g in "${groups[@]}"; do
    ( s=$(date +%s); bash "$here/tools/ci-image.sh" run $committed "$g" > "$logs/$g.log" 2>&1; rc=$?
      echo "$rc $(( $(date +%s) - s ))" > "$logs/$g.rc" ) &
  done
  wait
  for g in "${groups[@]}"; do
    read -r rc secs < "$logs/$g.rc"
    if [ "$rc" = 0 ]; then note "$g" ok "$secs"; else note "$g" FAILED "$secs"
      echo "---- $g: failed steps ($logs/$g.log)"; sed -n '/^Es gibt Fehler:/,$p' "$logs/$g.log" | tail -n +2
      grep -q '^Es gibt Fehler:' "$logs/$g.log" || tail -n 20 "$logs/$g.log"; fi
  done
fi

if [ $sendspin = 1 ]; then
  ss(){ local name=$1; shift; local s rc; s=$(date +%s)
    bash "$here/tools/ci-sendspin.sh" "$@" > "$logs/sendspin-$name.log" 2>&1; rc=$?
    if [ $rc = 0 ]; then note "sendspin-$name" ok $(( $(date +%s) - s )); else note "sendspin-$name" FAILED $(( $(date +%s) - s ))
      echo "---- sendspin $name failed ($logs/sendspin-$name.log)"; tail -n 20 "$logs/sendspin-$name.log"; fi
    return $rc; }
  sha(){ sed -n 's/^sendspin-cli sha256 //p' "$logs/sendspin-$1.log"; }
  tc=toolchain-fetch; [ "${CI_LOCAL_TOOLCHAIN:-fetch}" = build ] && tc=toolchain
  if ss toolchain $tc && ss build build; then
    ss test test && ss reproducible compare "$(sha build)" "$(sha test)"
  fi
fi
echo; printf '%s' "$summary"
[ $fail = 0 ] && echo "CI (local): all passed" || echo "CI (local): FAILED (logs in $logs)"
exit $fail
