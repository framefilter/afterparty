#!/bin/sh
# tools/build-publish-branch.sh in einem Wegwerf-Repository: auf den veröffentlichten Stand kommt ein neuer Commit mit
# dem Baum eines Arbeitszweigs mit Fremdzeiten und einem Commit-Text mit einer (erfundenen) Adresse: erlaubte
# Identität, +0000, der Text aus --message, derselbe Baum. Danach prüft das Skript die Geschichte (leak-check
#   sh tests/publish_branch_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
export GIT_CONFIG_GLOBAL=/dev/null LEAK_PATTERNS_FILE=/dev/null
R=$T/r; mkdir -p "$R/tools"; cd "$R" || exit 1
git init -q; git config user.name Upstream; git config user.email up@example.org
cp "$ROOT/tools/build-publish-branch.sh" "$ROOT/tools/leak-check.sh" "$ROOT/tools/leak-check.py" tools/
allow(){ printf 'identity Beispiel <beispiel@example.org>\n' > tools/leak-check.allow; }
allow
echo base > a.txt; git add -A; GIT_COMMITTER_DATE="2026-01-01T10:00:00-0800" git commit -qm base; git tag v1.0.4
o3(){ printf '%s.%s.%s' "$1" "$2" "$3"; }
git config user.name Jemand; git config user.email jemand@example.org
echo fork > a.txt; GIT_AUTHOR_DATE="2026-02-01T10:00:00-0500" GIT_COMMITTER_DATE="2026-02-01T10:00:00-0500" \
  git commit -qam "fix for $(o3 192 168 77).5"
echo fork2 >> a.txt; git commit -qam second
before=$(git rev-parse work)
check "Folge-Commit mit --onto" 'bash tools/build-publish-branch.sh --onto pub --from work --branch pub --message "Make the next change" > "$T/out" 2>&1'
check "ein Commit mehr, Elternteil der veröffentlichte Stand" '[ "$(git rev-list --count "$pub1"..pub)" = 1 ] && [ "$(git rev-parse pub^)" = "$pub1" ]'
check "Folge-Commit: Baum des Arbeitszweigs" '[ "$(git rev-parse pub^{tree})" = "$(git rev-parse work^{tree})" ]'
check "Folge-Commit: erlaubte Identität, +0000" '[ "$(git log -1 --format="%an <%ae> %ad|%cn <%ce> %cd" --date=format:%z pub)" = "Beispiel <beispiel@example.org> +0000|Beispiel <beispiel@example.org> +0000" ]'
check "Folge-Commit: Text aus --message, ohne alte Texte" '[ "$(git log -1 --format=%s pub)" = "Make the next change" ] && git log -1 --format=%B pub | grep -q "^Co-Authored-By: " && ! git log -1 --format=%B pub | grep -q -e "fix for" -e second'
check "Folge-Commit: geprüft wird der neue Commit, 0" 'grep -qF "$pub1..pub" "$T/out" && grep -q "leak-check: nothing found" "$T/out"'
pub2=$(git rev-parse pub)
check "Fund im Folge-Commit: Abbruch, Zweig bleibt auf dem veröffentlichten Stand" '! bash tools/build-publish-branch.sh --onto pub --from work --branch pub --message "Leak" > "$T/out" 2>&1 && grep -q "^ip	b.txt@" "$T/out" && [ "$(git rev-parse pub)" = "$pub2" ]'
exit $fail
