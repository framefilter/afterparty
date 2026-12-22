#!/bin/sh
# Prüft drun (tools/docker-run.sh) mit einem nachgebildeten docker: Dateien, die ein Container in ein beschreibbares
# Verzeichnis schreibt, gehören danach dem Aufrufer. Mit Docker als root (GitHub-Runner) gehören sie sonst root, und
# das Bauskript kann danach nichts mehr hineinschreiben (sendspin-cpp: tests/flags-cli.txt, Permission denied).
# Mit rootless podman (Container-root = Aufrufer) bleibt es bei einem einzigen docker-Aufruf.
#   sh tests/drun_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p "$T/bin" "$T/rw/sub" "$T/ro"
: > "$T/rw/sub/out.txt"; : > "$T/ro/in.txt"
# docker-Attrappe: protokolliert jeden Aufruf, eine Zeile je Aufruf
cat > "$T/bin/docker" <<EOF
#!/bin/sh
echo "\$*" >> "$T/docker.log"
EOF
# id-Attrappe: FAKE_UID als eigene UID; so wirken die Dateien des Tests wie von einem anderen geschrieben
cat > "$T/bin/id" <<'EOF'
#!/bin/sh
case $1 in -u) echo "${FAKE_UID:-$(/usr/bin/id -u)}" ;; -g) echo "${FAKE_GID:-$(/usr/bin/id -g)}" ;; *) exec /usr/bin/id "$@" ;; esac
EOF
chmod +x "$T/bin/docker" "$T/bin/id"
run(){ rm -f "$T/docker.log"; (PATH="$T/bin:$PATH" DRUN_COPY=0 bash -c '. "$1/tools/docker-run.sh"; shift; drun "$@"' _ "$ROOT" "$@"); }

# Rootless (Dateien gehören dem Aufrufer): nur der eine Lauf
run -v "$T/rw:/out" -v "$T/ro:/in:ro" img sh -c true
check "eigene Dateien: ein docker-Aufruf" '[ "$(wc -l < "$T/docker.log")" = 1 ]'
check "Lauf unverändert durchgereicht" 'grep -qx -- "run --rm -v $T/rw:/out -v $T/ro:/in:ro img sh -c true" "$T/docker.log"'

# Docker als root: die Dateien gehören einem anderen -> danach chown im selben Image, nur für beschreibbare Mounts
FAKE_UID=4242 FAKE_GID=4343 run -v "$T/rw:/out" -v "$T/ro:/in:ro" img sh -c true
check "fremde Dateien: zurückgegeben (chown im selben Image)" \
  'grep -qx -- "run --rm --user 0:0 -v $T/rw:/fix img chown -R 4242:4343 /fix" "$T/docker.log"'
check "schreibgeschützter Mount bleibt unberührt" '! grep -q -- "$T/ro:/fix" "$T/docker.log"'

# Scheitert der Lauf, bleibt sein Exit-Code, die Dateien gehören trotzdem dem Aufrufer
cat > "$T/bin/docker" <<EOF
#!/bin/sh
echo "\$*" >> "$T/docker.log"
case "\$*" in *chown*) exit 0 ;; *) exit 7 ;; esac
EOF
FAKE_UID=4242 FAKE_GID=4343 run -v "$T/rw:/out" img false; rc=$?
check "Exit-Code des Laufs bleibt (7)" '[ "$rc" = 7 ]'
check "auch nach einem Fehler zurückgegeben" 'grep -q -- "chown -R 4242:4343 /fix" "$T/docker.log"'
exit $fail
