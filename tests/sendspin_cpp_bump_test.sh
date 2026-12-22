#!/bin/sh
# tools/bump-sendspin-cpp.sh und tools/check-sendspin-cpp.sh gegen nachgebaute Upstream-Repositories (lokal, ohne Netz):
#  - Prüfung auf ein neueres Release: aktuell (Exit 0) oder neuer da (Exit 2, nennt beide Tags)
#  - Anheben: Patches passen -> .versions mit Tag und Commit; Patches passen nicht -> deutlich gemeldet, Exit 3,
#    .versions unverändert
#   sh tests/sendspin_cpp_bump_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
g(){ git -C "$@"; }

# Upstream: eine Abhängigkeit, die Bibliothek (nennt die Abhängigkeit), das Programm (nennt die Bibliothek)
mkdir -p "$T/up/dep" "$T/up/lib/cmake" "$T/up/cli"
g "$T/up/dep" init -q; echo d > "$T/up/dep/d.txt"; g "$T/up/dep" add -A; g "$T/up/dep" commit -qm d; g "$T/up/dep" tag v1.0
g "$T/up/lib" init -q
printf 'FetchContent_Declare(\n  dep\n  GIT_REPOSITORY %s\n  GIT_TAG v1.0\n)\n' "$T/up/dep" > "$T/up/lib/cmake/host.cmake"
printf 'lib eins\n' > "$T/up/lib/lib.txt"
mkdir -p "$T/up/gt" "$T/up/lib/tests"; g "$T/up/gt" init -q; echo g > "$T/up/gt/g"; g "$T/up/gt" add -A; g "$T/up/gt" commit -qm g
g "$T/up/gt" tag v1.15.2; g "$T/up/gt" tag v1.17.0; gc=$(g "$T/up/gt" rev-parse HEAD)
printf 'FetchContent_Declare(\n    googletest\n    GIT_REPOSITORY %s\n    GIT_TAG        v1.15.2\n)\n' "$T/up/gt" \
  > "$T/up/lib/tests/CMakeLists.txt"
g "$T/up/lib" add -A; g "$T/up/lib" commit -qm l; g "$T/up/lib" tag v0.1.0
g "$T/up/cli" init -q
printf 'set(SENDSPIN_GIT_TAG "v0.1.0")\nset(GOOGLETEST_GIT_TAG "v1.17.0" CACHE STRING\n  "x")\nFetchContent_Declare(\n  googletest\n  GIT_REPOSITORY %s\n  GIT_TAG ${GOOGLETEST_GIT_TAG}\n)\n' "$T/up/gt" > "$T/up/cli/CMakeLists.txt"
printf 'alt\nzeile zwei\n' > "$T/up/cli/main.cpp"
g "$T/up/cli" add -A; g "$T/up/cli" commit -qm c1; g "$T/up/cli" tag v1.0.0
c1=$(g "$T/up/cli" rev-parse HEAD)

# Fork: Skripte, Patches (je einer für Programm und Bibliothek), .versions auf v1.0.0
F=$T/fork; mkdir -p "$F/tools/patches"
cp "$ROOT/tools/bump-sendspin-cpp.sh" "$ROOT/tools/check-sendspin-cpp.sh" "$F/tools/" 2>/dev/null
printf '# Kommentar\nsendspin     sendspin-cpp-x.patch\nsendspin-cli sendspin-cli-x.patch\n' > "$F/tools/patches/sendspin-cpp.series"
cat > "$F/tools/patches/sendspin-cli-x.patch" <<'P'
--- a/main.cpp
+++ b/main.cpp
@@ -1,2 +1,2 @@
-alt
+neu
 zeile zwei
P
cat > "$F/tools/patches/sendspin-cpp-x.patch" <<'P'
--- a/lib.txt
+++ b/lib.txt
@@ -1 +1 @@
-lib eins
+lib gepatcht
P
lc=$(g "$T/up/lib" rev-parse HEAD)
{ echo '# Kommentar bleibt'
  echo 'tool cmake 4.5.2 abc https://example.invalid/cmake'
  printf 'src %-12s %-52s %-7s %s\n' sendspin-cli "$T/up/cli" v1.0.0 "$c1"
  printf 'src %-12s %-52s %-7s %s\n' sendspin "$T/up/lib" v0.1.0 "$lc"; } > "$F/tools/sendspin-cpp.versions"
g "$F" init -q; g "$F" add -A; g "$F" commit -qm f

out=$(bash "$F/tools/check-sendspin-cpp.sh" 2>&1); rc=$?
check "Prüfung: aktuell, Exit 0" '[ $rc = 0 ] && echo "$out" | grep -q "v1.0.0"'

# Upstream veröffentlicht v1.1.0, an dem der Patch noch passt
printf 'alt\nzeile zwei\nzeile drei\n' > "$T/up/cli/main.cpp"; g "$T/up/cli" commit -qam c2; g "$T/up/cli" tag v1.1.0
c2=$(g "$T/up/cli" rev-parse HEAD)
out=$(bash "$F/tools/check-sendspin-cpp.sh" 2>&1); rc=$?
check "Prüfung: neueres Release, Exit 2, beide Tags genannt" '[ $rc = 2 ] && echo "$out" | grep -q "v1.1.0" && echo "$out" | grep -q "v1.0.0"'

out=$(bash "$F/tools/bump-sendspin-cpp.sh" 2>&1); rc=$?
check "Anheben auf v1.1.0: Patches passen, Exit 0" '[ $rc = 0 ]'
check "Anheben: Tag und Commit eingetragen" 'grep -q "^src sendspin-cli .* v1.1.0 *$c2$" "$F/tools/sendspin-cpp.versions"'
check "Anheben: Abhängigkeit aus host.cmake mit Commit" 'grep -q "^src dep .* v1.0 *$(g "$T/up/dep" rev-parse HEAD)$" "$F/tools/sendspin-cpp.versions"'
check "Anheben: googletest für beide Testläufe (test-Zeilen)" 'grep -q "^test googletest-cli .* v1.17.0 *$gc$" "$F/tools/sendspin-cpp.versions" && grep -q "^test googletest-lib .* v1.15.2 *$gc$" "$F/tools/sendspin-cpp.versions"'
check "Anheben: Kommentare und Werkzeugzeilen bleiben" 'grep -q "^# Kommentar bleibt" "$F/tools/sendspin-cpp.versions" && grep -q "^tool cmake" "$F/tools/sendspin-cpp.versions"'
g "$F" commit -qam bump

# v1.2.0 ändert die Zeile, die der Patch ändert: er passt nicht mehr
printf 'anders\nzeile zwei\nzeile drei\n' > "$T/up/cli/main.cpp"; g "$T/up/cli" commit -qam c3; g "$T/up/cli" tag v1.2.0
cp "$F/tools/sendspin-cpp.versions" "$T/before"
out=$(bash "$F/tools/bump-sendspin-cpp.sh" 2>&1); rc=$?
check "Patch passt nicht: Exit 3" '[ $rc = 3 ]'
check "Patch passt nicht: deutlich gemeldet, mit Patch und Tag" 'echo "$out" | grep -q "does not apply" && echo "$out" | grep -q "sendspin-cli-x.patch" && echo "$out" | grep -q "v1.2.0"'
check "Patch passt nicht: .versions unverändert" 'cmp -s "$T/before" "$F/tools/sendspin-cpp.versions"'
exit $fail
