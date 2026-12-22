# Go-Toolchain über die toolchain-Zeile in jedem go.mod; alle Pins aus tools/pins (tools/pins.sh).
# Pins (Go-Toolchain, Aktionen, Basis-Images) stehen nur in tools/pins; tools/pins.sh apply schreibt sie überall hin
check "Pins: jede Stelle wie in tools/pins" 'sh "$ROOT/tools/pins.sh" check'
  check "toolchain aus tools/pins: ${m#$ROOT/}" 'grep -q "^toolchain go$(awk "\$1==\"go\"{print \$2}" "$ROOT/tools/pins")$" "$m"'
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
  -e 's#^image alpine:3.24 .*#image alpine:3.24 sha256:00000000000000000000000000000000000000000000000000000000000000aa#' "$T/tools/pins"
check "Pins: check merkt eine geänderte Zeile in tools/pins" '! sh "$T/tools/pins.sh" check >/dev/null 2>&1'
sh "$T/tools/pins.sh" apply >/dev/null
check "Pins: apply schreibt Go in jedes go.mod" '[ "$(grep -l "^toolchain go1.26.99$" "$T"/src/*/go.mod | wc -l)" = "$(ls "$T"/src/*/go.mod | wc -l)" ]'
check "Pins: apply schreibt das Image in jedes Dockerfile" 'grep -q "^FROM alpine:3.24@sha256:0*aa$" "$T/tools/docker/armv7-musl.Dockerfile"'
check "Pins: danach stimmt check" 'sh "$T/tools/pins.sh" check'
