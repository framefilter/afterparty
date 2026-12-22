#!/bin/sh
# Prüft den vorgebauten Cross-gcc (tools/ci-sendspin.sh toolchain-pack, -unpack, -check, -fetch) an einem
# nachgebildeten build/cross-gcc in einer Kopie der Skripte, mit einer gh-Attrappe statt GitHub: bestimmt gepackt;
# geholt und ausgepackt nur mit dem SHA-256 der prebuilt-Zeile und passendem Stempel; eine veraltete prebuilt-Zeile
# (Eingaben des Cross-gcc geändert) sagt, was zu tun ist. Kein Docker, kein Netz.
#   sh tests/toolchain_artifact_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p "$T/r/tools/docker" "$T/r/build/cross-gcc/bin" "$T/bin" "$T/rel"
cp "$ROOT/tools/ci-sendspin.sh" "$ROOT/tools/build-cross-gcc.sh" "$ROOT/tools/docker-run.sh" "$T/r/tools/"
cp "$ROOT/tools/docker/xenial-armhf.Dockerfile" "$ROOT/tools/docker/xenial-armhf-gcc.Dockerfile" "$T/r/tools/docker/"
grep -v '^prebuilt ' "$ROOT/tools/sendspin-cpp.versions" > "$T/versions"
cp "$T/versions" "$T/r/tools/sendspin-cpp.versions"
# gh-Attrappe: "release download TAG --repo R -p NAME -D DIR" kopiert $T/rel/NAME, protokolliert jeden Aufruf
cat > "$T/bin/gh" <<EOF
#!/bin/sh
echo "\$*" >> "$T/gh.log"
[ "\$1 \$2" = "release download" ] || exit 9
name=\$7 dir=\$9
[ -f "$T/rel/\$name" ] && cp "$T/rel/\$name" "\$dir/"
EOF
chmod +x "$T/bin/gh"
cs(){ (cd "$T/r" && PATH="$T/bin:$PATH" GITHUB_OUTPUT="$T/out" GITHUB_ACTIONS= GITHUB_REPOSITORY=owner/repo bash tools/ci-sendspin.sh "$@"); }
tc=$T/r/build/cross-gcc
printf 'x\n' > "$tc/bin/arm-linux-gnueabihf-g++"; echo "gcc 99" > "$tc/VERSIONS"; ln -s bin "$tc/link"

echo "alt" > "$tc/STAMP"
check "pack: anderer Stempel abgelehnt" '! cs toolchain-pack "$T/a.tar.zst" 2>/dev/null && [ ! -e "$T/a.tar.zst" ]'
bash "$T/r/tools/build-cross-gcc.sh" --stamp > "$tc/STAMP"
cs toolchain-pack "$T/a.tar.zst" > "$T/pack1.log"
touch -d @12345 "$tc/VERSIONS"; cs toolchain-pack "$T/a2.tar.zst" > /dev/null
check "pack: bestimmt (Zeiten egal)" 'cmp -s "$T/a.tar.zst" "$T/a2.tar.zst"'
sha=$(sha256sum "$T/a.tar.zst" | cut -c1-64)
check "pack: nennt SHA-256 und Inhalt" 'grep -q "sha256 $sha (content, uncompressed tar: [0-9a-f]\{64\})" "$T/pack1.log"'

rm -rf "$tc"
check "unpack: richtige SHA-256" 'cs toolchain-unpack "$T/a.tar.zst" "$sha" >/dev/null'
check "unpack: Inhalt und Symlink wieder da" '[ "$(cat "$tc/VERSIONS")" = "gcc 99" ] && [ -L "$tc/link" ]'
check "unpack: andere SHA-256 abgelehnt" 'cs toolchain-unpack "$T/a.tar.zst" 0000 2>&1 | grep -q "TOOLCHAIN CHANGED"'
check "unpack: leere SHA-256 abgelehnt" '! cs toolchain-unpack "$T/a.tar.zst" "" 2>/dev/null'

# check/fetch über die prebuilt-Zeile
k=$(cs toolchain-key)
check "check: ohne prebuilt-Zeile abgelehnt" 'cs toolchain-check 2>&1 | grep -q "no line .prebuilt cross-gcc"'
{ cat "$T/versions"; echo "prebuilt cross-gcc 0123456789abcdef $sha"; } > "$T/r/tools/sendspin-cpp.versions"
check "check: veraltete Zeile sagt, was zu tun ist" 'cs toolchain-check 2>&1 | grep -q "inputs changed.*tools/toolchain-publish.sh"'
{ cat "$T/versions"; echo "prebuilt cross-gcc $k $sha"; } > "$T/r/tools/sendspin-cpp.versions"
check "check: passende Zeile" 'cs toolchain-check >/dev/null'
cp "$T/a.tar.zst" "$T/rel/cross-gcc-$k.tar.zst"; rm -rf "$tc" "$T/gh.log"
check "fetch: vom Release toolchain-<schlüssel>, geprüft ausgepackt" 'cs toolchain-fetch >/dev/null && [ "$(cat "$tc/VERSIONS")" = "gcc 99" ] && grep -q "^release download toolchain-$k --repo owner/repo " "$T/gh.log"'
check "fetch: schon da, kein zweiter Download" 'cs toolchain-fetch | grep -q "already here" && [ "$(wc -l < "$T/gh.log")" = 1 ]'
rm -rf "$tc"; echo tampered >> "$T/rel/cross-gcc-$k.tar.zst"
check "fetch: geändertes Asset abgelehnt" 'cs toolchain-fetch 2>&1 | grep -q "TOOLCHAIN CHANGED" && [ ! -e "$tc" ]'
rm -f "$T/rel/cross-gcc-$k.tar.zst"
check "fetch: fehlendes Asset mit Meldung" 'cs toolchain-fetch 2>&1 | grep -q "could not download cross-gcc-$k.tar.zst"'
# Asset mit fremdem Stempel (aus anderen Werkzeugzeilen), aber passender SHA-256
mkdir -p "$tc"; echo "alt" > "$tc/STAMP"; tar -C "$T/r/build" -cf - cross-gcc | zstd -q -o "$T/b.tar.zst"
check "unpack: anderer Stempel abgelehnt" '! cs toolchain-unpack "$T/b.tar.zst" "$(sha256sum "$T/b.tar.zst" | cut -c1-64)" 2>/dev/null'
exit $fail
