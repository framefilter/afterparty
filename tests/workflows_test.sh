#!/bin/sh
# Prüft die GitHub-Workflows: kein Signieren in CI (der Schlüssel bleibt offline), Aktionen per Commit-SHA gepinnt,
# kein gespeichertes Token im Checkout, Release-Lauf geteilt (lesender Bau, schreibender Entwurf ohne Checkout),
# Go-Toolchain über die toolchain-Zeile in jedem go.mod; alle Pins aus tools/pins (tools/pins.sh).
#   sh tests/workflows_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
W=$ROOT/.github/workflows
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
# Kommentare dürfen das Signieren von Hand beschreiben; ausgeführt wird es nie
check "kein Signierschlüssel und kein Signieren in Workflows" '! grep -h -v "^ *#" "$W"/*.yml | grep -q -e SIGNING_KEY -e sign-release -e publish-beta -e "secrets\.AFTERPARTY"'
check "Aktionen per Commit-SHA gepinnt (eigene ./.github/workflows ausgenommen)" '! grep -E "uses: " "$W"/*.yml | grep -v -E "uses: [a-z0-9-]+/[a-z0-9-]+(/[a-z0-9-]+)?@[0-9a-f]{40} # v[0-9.]+$" | grep -v -E "uses: \./\.github/workflows/[a-z0-9-]+\.yml$" | grep -q .'
check "kein pull_request_target, kein workflow_run (fremder Code mit Schreibrechten)" '! grep -h -v "^ *#" "$W"/*.yml | grep -q -E "pull_request_target|workflow_run"'
check "CI, sendspin-cpp, Wartung: kein Secret" '! grep -h -v "^ *#" "$W/ci.yml" "$W/sendspin-cpp.yml" "$W/maintenance.yml" | grep -q "secrets\."'
# Das Image-Archiv liegt nie im Arbeitsbaum: tools/ci-image.sh run gibt dessen Dateien als Quellen in den Container
check "CI-Image-Archiv außerhalb des Arbeitsbaums (runner.temp)" '! grep -h "ci-image.tar.zst" "$W"/*.yml | grep -v -q -E "(runner\.temp|RUNNER_TEMP)"'
check "jeder Workflow mit permissions auf oberster Ebene" 'for f in "$W"/*.yml; do grep -q "^permissions:" "$f" || exit 1; done'
check "Dependabot nicht für Aktionen und Images (Quelle ist tools/pins)" '! grep -q -E "package-ecosystem: *(github-actions|docker)" "$ROOT/.github/dependabot.yml"'
check "jeder Checkout ohne gespeichertes Token" '[ "$(grep -c "uses: actions/checkout@" "$W"/*.yml | awk -F: "{s+=\$2} END {print s}")" = "$(grep -c "persist-credentials: false" "$W"/*.yml | awk -F: "{s+=\$2} END {print s}")" ]'
check "Release: kein Start von Hand (Beta)" '! grep -q workflow_dispatch "$W/release.yml"'
python3 - "$W/release.yml" <<'P' && echo "ok    Release: Bau nur lesend, Entwurf schreibt ohne Checkout" || { echo "FEHLER Release: Bau nur lesend, Entwurf schreibt ohne Checkout"; fail=1; }
# ohne YAML-Bibliothek (CI und jeder Rechner haben nur die Standardbibliothek): Blöcke nach Einrückung, wie die
# Workflows geschrieben sind; eine andere Schreibweise (etwa "permissions: {contents: read}") lässt die Prüfung scheitern
import re, sys
lines = [l for l in open(sys.argv[1], encoding="utf-8").read().split("\n") if l.strip() and not l.lstrip().startswith("#")]
def block(rows, head, indent):
    """Zeilen unter "<indent>head:" bis zur nächsten Zeile mit derselben oder kleinerer Einrückung."""
    i = rows.index(" " * indent + head + ":")
    out = []
    for l in rows[i + 1:]:
        if len(l) - len(l.lstrip()) <= indent:
            break
        out.append(l)
    return out
def perms(job):
    return {k.strip(): v.strip() for k, v in (l.split(":", 1) for l in block(job, "permissions", 4))}
assert "permissions: {}" in lines
jobs = block(lines, "jobs", 0)
build, draft = block(jobs, "build", 2), block(jobs, "draft", 2)
assert perms(build) == {"contents": "read"}, perms(build)
assert perms(draft) == {"contents": "write"}, perms(draft)
steps = block(draft, "steps", 4)
assert not any(re.search(r"uses:\s*\S*checkout", l) for l in steps)
assert any("--draft" in l for l in steps)
for name in ("suite", "sendspin"):
    j = block(jobs, name, 2)
    assert perms(j) == {"contents": "read"}, (name, perms(j))
assert any("uses: ./.github/workflows/ci.yml" in l for l in block(jobs, "suite", 2))
assert any("uses: ./.github/workflows/sendspin-cpp.yml" in l for l in block(jobs, "sendspin", 2))
assert any(l.strip() == "needs: [suite, sendspin, build]" for l in draft)
P
# Ein Job hinter einem, der übersprungen werden kann (eigene Bedingung, auch über mehrere Stufen), würde ohne eigene
# Bedingung still mit übersprungen (GitHub: implizites success()). Er braucht ein if mit !cancelled() und dem Ergebnis
# jedes direkten Vorgängers (needs.<job>.result).
S="Jobs hinter überspringbaren Jobs mit ausdrücklicher Bedingung (needs.<job>.result)"
python3 - "$W" <<'P' && echo "ok    $S" || { echo "FEHLER $S"; fail=1; }
import os, re, sys
W = sys.argv[1]
def rows(f):
    return [l for l in open(os.path.join(W, f), encoding="utf-8").read().split("\n") if l.strip() and not l.lstrip().startswith("#")]
def block(rows, head, indent):
    i = rows.index(" " * indent + head + ":")
    out = []
    for l in rows[i + 1:]:
        if len(l) - len(l.lstrip()) <= indent:
            break
        out.append(l)
    return out
for f in sorted(os.listdir(W)):
    jobs = block(rows(f), "jobs", 0)
    names = [l.strip()[:-1] for l in jobs if re.match(r"^  [a-z0-9-]+:$", l)]
    needs, cond = {}, {}
    for n in names:
        j = block(jobs, n, 2)
        nl = [l.split(":", 1)[1].strip() for l in j if l.startswith("    needs:")]
        needs[n] = [x.strip() for x in nl[0].strip("[]").split(",")] if nl else []
        il = [l.split(":", 1)[1].strip() for l in j if l.startswith("    if:")]
        cond[n] = il[0] if il else ""
    def skippable(n, seen=()):
        return bool(cond[n]) or any(skippable(m) for m in needs[n])
    for n in names:
        if any(skippable(m) for m in needs[n]):
            c = cond[n]
            assert "!cancelled()" in c, (f, n, "needs !cancelled()", c)
            for m in needs[n]:
                assert f"needs.{m}.result" in c, (f, n, f"needs.{m}.result missing", c)
P
# Ein Release vertraut keinem Cache (Einträge des Actions-Cache sind veränderlich): release.yml nutzt keinen, setup-go
# ohne Cache; jeder Workflow, den es (auch über mehrere Stufen) aufruft, bekommt fresh, und dort ist jeder Cache-Schritt
# mit !inputs.fresh abgeschaltet. Artefakte nur aus diesem Lauf (kein run-id/github-token/repository).
# Der Cross-gcc wird in keinem Workflow gebaut; jeder Job, der sendspin-cli oder die Pakete baut, holt vorher den
# vorgebauten (toolchain-fetch prüft ihn gegen den SHA-256 im Repository), mit dem Token des Laufs (kein Secret).
R="Release ohne Actions-Cache (fresh in jedem aufgerufenen Workflow, Cache-Schritte mit !inputs.fresh, Artefakte nur aus dem Lauf); Cross-gcc nie gebaut, nur geprüft geholt"
python3 - "$W" <<'P' && echo "ok    $R" || { echo "FEHLER $R"; fail=1; }
import os, re, sys
W = sys.argv[1]
def rows(f):
    return [l for l in open(os.path.join(W, f), encoding="utf-8").read().split("\n") if l.strip() and not l.lstrip().startswith("#")]
def steps(r):
    starts = [i for i, l in enumerate(r) if l.startswith("      - ")] + [len(r)]
    return [r[a:b] for a, b in zip(starts, starts[1:])]
def calls(r):
    # (Workflow, Zeilen danach bis zum nächsten Job)
    out = []
    for i, l in enumerate(r):
        m = re.match(r"^    uses: \./\.github/workflows/([a-z0-9-]+\.yml)$", l)
        if m:
            rest = []
            for x in r[i + 1:]:
                if re.match(r"^  [a-z0-9-]+:$", x) or not x.startswith("    "):
                    break
                rest.append(x.strip())
            out.append((m.group(1), rest))
    return out
rel = rows("release.yml")
assert not any("actions/cache" in l for l in rel), "release.yml uses actions/cache"
assert not any(re.search(r"cache:\s*true", l) for l in rel)
for i in [i for i, l in enumerate(rel) if "uses: actions/setup-go@" in l]:
    assert any(l.strip() == "cache: false" for l in rel[i + 1:i + 5]), "setup-go in release.yml without cache: false"
seen, todo = set(), []
for wf, rest in calls(rel):
    assert "fresh: true" in rest, ("release.yml", wf, "without fresh: true")
    todo.append(wf)
assert {"ci.yml", "sendspin-cpp.yml"} <= set(todo), todo
while todo:
    wf = todo.pop()
    if wf in seen:
        continue
    seen.add(wf)
    r = rows(wf)
    for step in steps(r):
        if any("actions/cache" in l for l in step):
            assert any(l.strip().startswith("if:") and "!inputs.fresh" in l for l in step), (wf, step[:3])
    for sub, rest in calls(r):
        assert "fresh: ${{ inputs.fresh == true }}" in rest or "fresh: true" in rest, (wf, sub, "fresh not passed on")
        todo.append(sub)
for wf in sorted(seen | {"release.yml"}):
    r = rows(wf)
    for k, step in enumerate(steps(r)):
        if any("actions/download-artifact" in l for l in step):
            assert not any(re.match(r"^\s+(run-id|github-token|repository):", l) for l in step), (wf, "artifact from another run")
for wf in sorted(os.listdir(W)):
    r = rows(wf)
    for l in r:
        if re.match(r'^\s+- "[^"]+"$', l):
            continue  # Pfadfilter
        assert not re.search(r"ci-sendspin\.sh toolchain(\s|$|\")|build-cross-gcc\.sh", l), (wf, "builds the cross gcc", l)
    st = steps(r)
    for k, step in enumerate(st):
        if any(re.search(r"tools/ci-sendspin\.sh (build|test)\b|\./build\.sh\b", l) for l in step):
            fetch = [x for x in st[:k] if any(l.strip() == "run: tools/ci-sendspin.sh toolchain-fetch" for l in x)]
            assert fetch, (wf, step[0], "no toolchain-fetch before it")
            assert any(l.strip() == "GH_TOKEN: ${{ github.token }}" for l in fetch[-1]), (wf, "toolchain-fetch without the run's token")
P
J="Jobs mit Zeitlimit; CI-Matrix und fresh-Job = Gruppen von tests/run.sh; sendspin-cpp: gleiche Pfade für push und pull_request, Push nur main; CI-Push nur main und ci/**"
python3 - "$W" "$ROOT/tests/run.sh" <<'P' && echo "ok    $J" || { echo "FEHLER $J"; fail=1; }
# Blöcke nach Einrückung wie oben (ohne YAML-Bibliothek)
import os, re, sys
W, runsh = sys.argv[1:]
def rows(f):
    return [l for l in open(os.path.join(W, f), encoding="utf-8").read().split("\n") if l.strip() and not l.lstrip().startswith("#")]
def block(rows, head, indent):
    i = rows.index(" " * indent + head + ":")
    out = []
    for l in rows[i + 1:]:
        if len(l) - len(l.lstrip()) <= indent:
            break
        out.append(l)
    return out
for f in sorted(os.listdir(W)):
    jobs = block(rows(f), "jobs", 0)
    for n in [l.strip()[:-1] for l in jobs if re.match(r"^  [a-z0-9-]+:$", l)]:
        j = block(jobs, n, 2)
        assert any(l.startswith("    timeout-minutes:") or l.startswith("    uses: ./") for l in j), (f, n, "no timeout-minutes")
groups = re.search(r'^GROUPS_ALL="([^"]+)"', open(runsh, encoding="utf-8").read(), re.M).group(1).split()
ci = rows("ci.yml")
m = [l for l in ci if l.strip().startswith("group: [")]
assert len(m) == 1 and m[0].strip() == "group: [" + ", ".join(groups) + "]", (m, groups)
assert "        run: tools/ci-image.sh run " + " ".join(groups) in ci, "suite-fresh: not all groups"
assert '    branches: [main, "ci/**"]' in ci
ss = rows("sendspin-cpp.yml")
on = block(ss, "on", 0)
push, pr = block(on, "push", 2), block(on, "pull_request", 2)
assert "    branches: [main]" in push, "sendspin-cpp: push only on main (its cache must be main's)"
assert block(pr, "paths", 4) and block(push, "paths", 4) == block(pr, "paths", 4), "paths differ"
P
# Der öffentliche Schlüssel des Forks liegt bei (install.sh, verify-release.sh): genau eine Zeile, 32 Byte Ed25519
check "öffentlicher Update-Schlüssel veröffentlicht" 'python3 -c "
import base64, sys
lines = [l.strip() for l in open(sys.argv[1]) if l.strip() and not l.startswith(\"#\")]
assert len(lines) == 1 and len(base64.b64decode(lines[0], validate=True)) == 32
" "$ROOT/docs/release-key.pub"'
# Pins (Go-Toolchain, Aktionen, Basis-Images) stehen nur in tools/pins; tools/pins.sh apply schreibt sie überall hin
check "Pins: jede Stelle wie in tools/pins" 'sh "$ROOT/tools/pins.sh" check'
for m in "$ROOT"/src/*/go.mod; do
  check "toolchain aus tools/pins: ${m#$ROOT/}" 'grep -q "^toolchain go$(awk "\$1==\"go\"{print \$2}" "$ROOT/tools/pins")$" "$m"'
done
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
(cd "$ROOT" && tar -cf - tools/pins tools/pins.sh src/*/go.mod .github/workflows tools/docker 2>/dev/null) | tar -xf - -C "$T"
sed -i -e 's/^go .*/go 1.26.99/' -e 's#^image golang:[^ ]* .*#image golang:1.26.99 sha256:00000000000000000000000000000000000000000000000000000000000000bb#' -e 's#^action actions/checkout .*#action actions/checkout 0000000000000000000000000000000000000001 v9.9.9#' \
  -e 's#^image alpine:3.24 .*#image alpine:3.24 sha256:00000000000000000000000000000000000000000000000000000000000000aa#' "$T/tools/pins"
check "Pins: check merkt eine geänderte Zeile in tools/pins" '! sh "$T/tools/pins.sh" check >/dev/null 2>&1'
sh "$T/tools/pins.sh" apply >/dev/null
check "Pins: apply schreibt Go in jedes go.mod" '[ "$(grep -l "^toolchain go1.26.99$" "$T"/src/*/go.mod | wc -l)" = "$(ls "$T"/src/*/go.mod | wc -l)" ]'
check "Pins: apply schreibt die Aktion in jeden Workflow" '[ "$(grep -rh "uses: actions/checkout@" "$T/.github" | grep -c "@0000000000000000000000000000000000000001 # v9.9.9$")" = "$(grep -rh "uses: actions/checkout@" "$ROOT/.github" | wc -l)" ]'
check "Pins: apply schreibt das Image in jedes Dockerfile" 'grep -q "^FROM alpine:3.24@sha256:0*aa$" "$T/tools/docker/armv7-musl.Dockerfile"'
check "Pins: apply schreibt das Go des CI-Images" 'grep -q "^FROM golang:1.26.99@sha256:0*bb AS base$" "$T/tools/docker/ci.Dockerfile"'
check "Pins: danach stimmt check" 'sh "$T/tools/pins.sh" check'
sed -i 's/^snapshot apt .*/snapshot apt 20990101T000000Z/' "$T/tools/pins"
check "Pins: check merkt ein geändertes Snapshot-Datum" '! sh "$T/tools/pins.sh" check >/dev/null 2>&1'
sh "$T/tools/pins.sh" apply >/dev/null
check "Pins: apply schreibt das Snapshot-Datum" 'grep -qx "ARG APT_SNAPSHOT=20990101T000000Z" "$T/tools/docker/ci.Dockerfile"'
sed -i 's/^go .*/go 1.26.98/' "$T/tools/pins"
check "Pins: golang-Image und go-Zeile müssen gleich sein" '! sh "$T/tools/pins.sh" check >/dev/null 2>&1'
exit $fail
