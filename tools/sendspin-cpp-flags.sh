#!/usr/bin/env bash
# Übersetzungs-Schalter von sendspin-cli und sendspin-cpp aus CMakes compile_commands.json, damit die Tests unter
# qemu genau so übersetzt sind wie das Programm fürs Gerät (gcc 14 übersetzt mit -O3 Code wie den der Format-Tests
# falsch, FORK_NOTES: die Tests sollen eine solche Änderung bemerken).
#   tools/sendspin-cpp-flags.sh extract <compile_commands.json>     -> "<Datei>\t<Schalter>" je Quelldatei
#   tools/sendspin-cpp-flags.sh compare [--codegen] <produkt.tsv> <test.tsv>
#                                    -> Exit 1, wenn der Test eine Datei des Produkts nicht mit dessen Schaltern
#                                       übersetzt oder das Produkt mit -O3/-Ofast übersetzt ist
# Gezählt werden die Schalter, die den erzeugten Code bestimmen: -O -f -m -g -std -D -U (nicht -I, -W, Pfade).
set -euo pipefail
case ${1:-} in
  extract)
    awk '
      /^[ \t]*"command":/ { c = $0; sub(/^[^:]*: *"/, "", c); sub(/",? *$/, "", c) }
      /^[ \t]*"file":/ {
        f = $0; sub(/^[^:]*: *"/, "", f); sub(/",? *$/, "", f)
        n = split(c, t, /[ \t]+/); s = ""
        for (i = 2; i <= n; i++) {
          if (t[i] == "-o" || t[i] == "-MF" || t[i] == "-MT" || t[i] == "-isystem" || t[i] == "-I") { i++; continue }
          if (t[i] ~ /^-(O|f|m|g|std=|D|U)/ && t[i] !~ /^-fdiagnostics/) s = s " " t[i]
        }
        print f "\t" substr(s, 2)
      }' "${2:?compile_commands.json}" | LC_ALL=C sort -u ;;
  compare)
    # compare [--codegen] <produkt.tsv> <test.tsv>: jede Übersetzung des Produkts einer Datei, die auch der Test
    # übersetzt, kommt dort genau so vor. --codegen: nur die Code-Schalter (-O -f -m -g -std), für die Tests der
    # Bibliothek, die als eigenes Projekt alle Funktionen einschaltet (andere -D).
    cg=0; [ "${2:-}" = --codegen ] && { cg=1; shift; }
    rel=${2:?release flags} t=${3:?test flags}
    bad=0
    if awk -F'\t' '$2 ~ /(^| )-O(3|fast)( |$)/ {print "release built with -O3/-Ofast: " $1; f=1} END {exit !f}' "$rel" >&2
    then bad=1; fi
    awk -F'\t' -v name="$t" -v cg=$cg '
      function key(f, s,   n, a, i, o) {
        if (!cg) return f "\t" s
        n = split(s, a, " "); o = ""
        for (i = 1; i <= n; i++) if (a[i] !~ /^-(D|U)/) o = o " " a[i]
        return f "\t" substr(o, 2)
      }
      NR == FNR { have[key($1, $2)] = 1; seen[$1] = $2; next }
      ($1 in seen) { common++; if (!(key($1, $2) in have)) {
        printf "flags differ for %s in %s:\n  release: %s\n  test:    %s\n", $1, name, $2, seen[$1]; f = 1 } }
      END { if (!common) { print "no file in common between the release build and " name; f = 1 } exit f }' \
      "$t" "$rel" >&2 || bad=1
    exit $bad ;;
  *) sed -n '2,9p' "$0" >&2; exit 2 ;;
esac
