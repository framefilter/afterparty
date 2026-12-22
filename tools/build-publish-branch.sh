#!/usr/bin/env bash
# Folge-Commit für den veröffentlichten Zweig aus einem privaten Arbeitszweig: ein neuer Commit mit dem Baum von
# --from und dem Text aus --message auf <onto> (dem veröffentlichten Stand). Die veröffentlichte Geschichte beginnt
# bei der Geschichte des Originals bis zum Tag v1.0.4 und wird nie neu geschrieben, nur fortgesetzt; ein Zusammenfassen
# auf die Basis gibt es nicht mehr. Wer direkt auf dem veröffentlichten Stand arbeitet, braucht das Skript nicht
# (RELEASE.md, "Publishing to the repository").
# Autor und Committer sind die erlaubte Identität aus tools/leak-check.allow, die Zeit die des Ausgangs in +0000. Die
# Commits von --from (Texte, Zeitzonen, entfernte Dateien) kommen nicht mit. Danach prüft
# tools/leak-check.sh --history <onto>..<Zweig>; bei einem Fund steht der Zweig wieder, wo er stand (Exit 1).
# Den Ausgangszweig und die Arbeitskopie fasst das Skript nicht an. Ein bestehender Zweig muss auf genau <onto> stehen
# und rückt vor. Steht in tools/leak-check.allow eine Ausnahme für private Muster (local), baut es nicht.
#   tools/build-publish-branch.sh --onto <commit> --branch <name> --from <branch> --message <text>
set -euo pipefail
cd "$(dirname "$0")/.."
FROM="" BRANCH="" ONTO="" MESSAGE=""
while [ $# -gt 0 ]; do
  case $1 in
    --from) FROM=${2:?}; shift 2 ;;
    --branch) BRANCH=${2:?}; shift 2 ;;
    --onto) ONTO=${2:?}; shift 2 ;;
    --message) MESSAGE=${2:?}; shift 2 ;;
    --base) echo "--base is gone: the published history is never squashed onto the base again; use --onto <published commit>" >&2; exit 2 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
[ -n "$ONTO" ] || { echo "--onto <published commit> is missing (the squash onto the base is gone)" >&2; exit 2; }
[ -n "$BRANCH" ] || { echo "--branch <name> is missing" >&2; exit 2; }
[ -n "$FROM" ] || { echo "--from <branch> is missing" >&2; exit 2; }
[ -n "$MESSAGE" ] || { echo "--message <text> is missing" >&2; exit 2; }
git check-ref-format --branch "$BRANCH" >/dev/null
old=$(git rev-parse -q --verify "refs/heads/$BRANCH" || true)
onto=$(git rev-parse --verify "$ONTO^{commit}")
[ -z "$old" ] || [ "$old" = "$onto" ] || { echo "branch $BRANCH is not at $ONTO; not moved" >&2; exit 1; }
id=$(sed -n 's/^identity //p' tools/leak-check.allow)
name=${id% <*} mail=${id##*<}; mail=${mail%>}
[ -n "$name" ] && [ -n "$mail" ] && [ "$id" = "$name <$mail>" ] || { echo "no identity in tools/leak-check.allow" >&2; exit 1; }
tip=$(git rev-parse --verify "$FROM^{commit}")
[ "$(git rev-parse "$tip^{tree}")" != "$(git rev-parse "$onto^{tree}")" ] || { echo "$FROM has the tree of $ONTO: nothing to publish" >&2; exit 1; }
# Ausnahmen für private Muster gehören in die private Datei: in der veröffentlichten verriete jede, welche öffentliche
# Zeile auf ein privates Muster passt (geprüft im Stand, der veröffentlicht wird, und in der Arbeitskopie)
if { git show "$tip:tools/leak-check.allow" 2>/dev/null; cat tools/leak-check.allow; } | grep -q '^local[[:space:]]'; then
  echo "tools/leak-check.allow has local exceptions: move them to the private allow file (LEAK_ALLOW_FILE); not built" >&2
  exit 1
fi
when="$(git log -1 --format=%ct "$tip") +0000"
msg="$MESSAGE

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
commit=$(printf '%s\n' "$msg" | GIT_AUTHOR_NAME=$name GIT_AUTHOR_EMAIL=$mail GIT_AUTHOR_DATE=$when \
  GIT_COMMITTER_NAME=$name GIT_COMMITTER_EMAIL=$mail GIT_COMMITTER_DATE=$when \
  git -c commit.gpgsign=false commit-tree "$tip^{tree}" -p "$onto")
git branch -f "$BRANCH" "$commit"
echo "branch $BRANCH: $commit (tree of $FROM at ${tip:0:12}, on $ONTO)"
echo "leak check of $onto..$BRANCH"
rc=0
bash tools/leak-check.sh --history "$onto..$BRANCH" || rc=$?
if [ "$rc" != 0 ]; then
  if [ -n "$old" ]; then git branch -f "$BRANCH" "$old"; else git branch -D -q "$BRANCH"; fi
  echo "leak check of $onto..$BRANCH failed (exit $rc): branch reset (commit $commit stays unreferenced)" >&2
  exit 1
fi
