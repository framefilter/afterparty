#!/bin/sh
# Prüft tools/pin-check.py ohne Netz (PIN_CHECK_FIXTURES beantwortet jede Anfrage): alles aktuell -> Exit 0; neuere
# Version, neuer Digest, altes Snapshot-Datum, Python zu neu fürs Image, nicht erreichbare Quelle -> gemeldet, Exit 3.
#   sh tests/pin_check_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
mkdir -p "$T/tools/ci"
cp "$ROOT/tools/pin-check.py" "$T/tools/"
D1=sha256:1111111111111111111111111111111111111111111111111111111111111111
D2=sha256:2222222222222222222222222222222222222222222222222222222222222222
cat > "$T/tools/pins" <<EOF
go 1.26.12
action actions/checkout 0000000000000000000000000000000000000001 v4.4.0
image alpine:3.24 $D1
snapshot apt 20261201T000000Z
EOF
echo "tool binutils 2.47 abc https://ftp.gnu.org/gnu/binutils/binutils-{v}.tar.xz" > "$T/tools/sendspin-cpp.versions"
echo "lizard==1.26.0" > "$T/tools/ci/requirements-tools.in"
echo "cldr Unicode-3.0 tar https://github.com/unicode-org/cldr/releases/download/release-49-1/cldr-common-49.1.zip abc LICENSE bin/afterpartyd" > "$T/tools/third-party.list"
# fixtures <go> <checkout-Tag> <Digest> <binutils-Listing|-> <lizard> <requires_python> <CLDR-Tag>
fixtures(){ python3 - "$@" > "$T/fx.json" <<'P'
import json, sys
go, tag, dig, binu, liz, rp, cldr = sys.argv[1:]
fx = {
  "https://go.dev/dl/?mode=json&include=all": json.dumps([{"version": "go" + go, "stable": True}, {"version": "go1.25.9", "stable": True}]),
  "https://api.github.com/repos/actions/checkout/releases/latest": json.dumps({"tag_name": tag}),
  "https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/alpine:pull": json.dumps({"token": "t"}),
  "https://registry-1.docker.io/v2/library/alpine/manifests/3.24": dig,
  "https://pypi.org/pypi/lizard/json": json.dumps({"info": {"version": liz, "requires_python": rp}}),
  "https://api.github.com/repos/unicode-org/cldr/releases/latest": json.dumps({"tag_name": cldr}),
}
if binu != "-":
    fx["https://ftp.gnu.org/gnu/binutils/"] = binu
print(json.dumps(fx))
P
}
run(){ out=$(PIN_CHECK_FIXTURES="$T/fx.json" PIN_CHECK_TODAY="$1" python3 "$T/tools/pin-check.py"); rc=$?; }

fixtures 1.26.12 v4.4.0 "$D1" '<a href="binutils-2.46.tar.xz"> <a href="binutils-2.47.tar.xz">' 1.26.0 ">=3.9" release-49-1
run 2026-12-22
check "alles aktuell: Exit 0" '[ "$rc" = 0 ]'
check "alles aktuell: keine Meldung" '! echo "$out" | grep -q "^- "'

fixtures 1.26.13 v5.0.0 "$D2" - 1.27.0 ">=3.14" release-50
run 2027-06-01
check "etwas veraltet: Exit 3" '[ "$rc" = 3 ]'
check "Go-Patch gemeldet" 'echo "$out" | grep -q "Go 1.26.12: 1.26.12 -> 1.26.13"'
check "Aktion gemeldet" 'echo "$out" | grep -q "actions/checkout v4.4.0: v4.4.0 -> v5.0.0"'
check "neuer Digest gemeldet" 'echo "$out" | grep -q "image alpine:3.24: the tag 3.24 now points to a new image"'
check "altes Snapshot-Datum gemeldet" 'echo "$out" | grep -q "package snapshot 20261201T000000Z: .* days old"'
check "Python: neuere Version, braucht neueres Python" 'echo "$out" | grep -q "lizard 1.26.0.*-> 1.27.0 (needs Python 3.14"'
check "CLDR gemeldet" 'echo "$out" | grep -q "CLDR cldr-common-49.1.zip (tools/third-party.list): release-49-1 -> release-50"'
check "nicht erreichbar: eigener Abschnitt" 'echo "$out" | grep -q "binutils 2.47.*could not check"'
exit $fail
