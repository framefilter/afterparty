#!/bin/sh
# Der Fork gibt sich als Fork zu erkennen: Hinweis mit Dank an das Original in beiden READMEs, kein Besucherzähler
# des Originals auf der Projektseite, keine Formulierungen über eigene Lautsprecher in FORK_NOTES.md.
#   sh tests/fork_identity_test.sh
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
fail=0
check(){ if eval "$2"; then echo "ok    $1"; else echo "FEHLER $1"; fail=1; fi; }
# Dank an das Original oben im README (vor dem ersten Abschnitt über das Programm), freundlich, ohne Kritik
check "README: Abschnitt über die Herkunft mit Link, oben" 'awk "/^## /{n++} /^## Where this comes from/{w=n} END{exit !(w==1)}" "$ROOT/README.md" && grep -q "started from \[Leuchtfeuer\](https://github.com/shrippen/leuchtfeuer) by shrippen" "$ROOT/README.md" && grep -q "If you want the original, use Leuchtfeuer" "$ROOT/README.md"'
# Nachprüfbar: beide READMEs zeigen, wie man die Basis (v1.0.4 des Originals) prüft und jede Änderung liest
check "READMEs: Basis und Änderungen nachprüfbar" 'for f in README.md docs/README.de.md; do for c in "git remote add upstream https://github.com/shrippen/leuchtfeuer" "git fetch upstream --tags" "git merge-base --is-ancestor v1.0.4 main" "git log --reverse v1.0.4..main" "git diff v1.0.4 main --stat"; do grep -qF "$c" "$ROOT/$f" || exit 1; done; done'
check "README.de: Abschnitt über die Herkunft, oben" 'awk "/^## /{n++} /^## Woher das kommt/{w=n} END{exit !(w==1)}" "$ROOT/docs/README.de.md" && grep -q "Wer das Original möchte, nimmt Leuchtfeuer" "$ROOT/docs/README.de.md"'
# keine Darstellung als Behebung fremder Fehler: Änderungen heißen, was dieser Fork tut
check "keine Formulierung über Fehler des Originals" '! grep -n -i -E "(upstream|original|leuchtfeuer)(.s)? (bugs?|flaws?|mistakes?|faults?|vulnerabilit)|fix(ed|es)? (the |their |its )?(upstream|original)|security review" "$ROOT/README.md" "$ROOT/docs/README.de.md" "$ROOT/FORK_NOTES.md" "$ROOT/docs/index.html"'
check "Projektseite ohne Besucherzähler" '! grep -q -i -e "umami" -e "data-website-id" -e "googletagmanager" -e "plausible" "$ROOT/docs/index.html"'
check "Notizen und Anleitungen ohne eigenen Lautsprecher" '! grep -n -i -E "\bour speakers?\b" "$ROOT/FORK_NOTES.md" "$ROOT/README.md" "$ROOT"/docs/*.md'
# Projektseite: keine Anfrage an Dritte (Schriften, Skripte, Styles, Bilder nur von hier), strenge CSP nur für "self",
# nichts Eingebettetes, das sie aufweichen müsste (style-Attribute, <style>, Skript im Dokument)
check "Projektseite: nur eigene Dateien" 'python3 - "$ROOT/docs" <<"P2"
import re, sys, os
d = sys.argv[1]; h = open(os.path.join(d, "index.html"), encoding="utf-8").read()
loads = re.findall(r"<(?:link|script|img|source|iframe)\b[^>]*?\b(?:href|src|srcset)=\"([^\"]+)\"", h)
assert loads and not [u for u in loads if re.match(r"(?i)(https?:)?//", u)], "fremde Quelle"
for f in re.findall(r"<link\b[^>]*rel=\"stylesheet\"[^>]*href=\"([^\"]+)\"", h):
    css = open(os.path.join(d, f), encoding="utf-8").read()
    assert not re.search(r"(?i)@import|url\(\s*[\"\x27]?(https?:)?//", css), "fremde Quelle im CSS"
assert not re.search(r"(?i)\sstyle=\"|<style\b|<script\b(?![^>]*\bsrc=)", h), "Eingebettetes"
m = re.search(r"<meta http-equiv=\"Content-Security-Policy\" content=\"([^\"]+)\"", h)
assert m, "keine CSP"
csp = dict((p.split()[0], p.split()[1:]) for p in m.group(1).split(";") if p.strip())
assert csp.get("default-src") == ["\x27none\x27"], csp
for k in ("script-src", "style-src", "img-src"):
    assert csp.get(k) == ["\x27self\x27"], (k, csp.get(k))
assert not re.search(r"(?i)googleapis|gstatic|shrippen\.github\.io", h)
P2'
# .gitignore: lokale Umgebungen, Geheimnisse, Archive, Abbilder und Protokolle bleiben außen vor (ohne Dateien
# anzulegen: git check-ignore --no-index prüft nur die Pfade)
for f in .venv/x venv/bin/python tools/x.venv/y .env .env.local a.key b.pem c.p12 id_ed25519 x.tar r.tar.gz \
         x.tgz repo.bundle mtd.img nand.raw part.dump fs.yaffs2 root.squashfs run.log nohup.out; do
  check ".gitignore: $f" 'git -C "$ROOT" check-ignore -q --no-index "$f"'
done
# Der Signierschlüssel gehört nie in CI (FORK_NOTES, "No signing in CI"): keine Anleitung nennt das Secret dafür.
# CHANGELOG.md bleibt die Geschichte des Originals.
check "Anleitungen: kein Signierschlüssel als Secret" '! git -C "$ROOT" grep -n "SIGNING_KEY" -- "*.md" "docs/*" ":!CHANGELOG.md" | grep -q .'
check ".gitignore: Zielgerät-Dateien bleiben" '! git -C "$ROOT" check-ignore -q --no-index targets/invoke/target.env'
# Adresse des Projekts (B1): Links auf dieses Projekt zeigen auf den Fork. Das Original steht nur im Dank und im
# Nachprüfen (erster Abschnitt beider READMEs), in seiner Geschichte (CHANGELOG.md, Änderungen auf der Projektseite) und im Hinweis auf seine Projektseite.
check "Links aufs Original nur im Dank und in der Geschichte" 'python3 - "$ROOT" <<"P2"
import re, subprocess, sys
root = sys.argv[1]
pat = r"github\.com/shrippen/leuchtfeuer|api\.github\.com/repos/shrippen/leuchtfeuer|shrippen\.github\.io/leuchtfeuer"
out = subprocess.run(["git", "-C", root, "grep", "-n", "-I", "-E", pat, "--", ".", ":!CHANGELOG.md",
                      ":!tests/fork_identity_test.sh"], capture_output=True, text=True).stdout
html = open(root + "/docs/index.html", encoding="utf-8").read().split("\n")
a = next(i for i, l in enumerate(html) if "<ol class=\"changelog\">" in l) + 1
b = next(i for i in range(a, len(html)) if "</ol>" in html[i]) + 1
credit = {"README.md": "started from [Leuchtfeuer](https://github.com/shrippen/leuchtfeuer) by shrippen",
          "docs/README.de.md": "ist aus [Leuchtfeuer](https://github.com/shrippen/leuchtfeuer) von shrippen"}
# im ersten Abschnitt beider READMEs (Herkunft und Nachprüfen) darf das Original stehen
first = {}
for f in credit:
    lines = open(root + "/" + f, encoding="utf-8").read().split("\n")
    a1 = next(i for i, l in enumerate(lines) if l.startswith("## ")) + 1
    b1 = next(i for i in range(a1, len(lines)) if lines[i].startswith("## ")) + 1
    first[f] = (a1, b1)
bad = []
for line in out.splitlines():
    f, n, text = line.split(":", 2)
    if f in credit and (credit[f] in text or first[f][0] <= int(n) < first[f][1]):
        continue
    if f == "docs/index.html" and (a <= int(n) <= b or "class=\"foot-meta\"" in text):
        continue
    bad.append(line[:160])
assert not bad, "\n".join(bad)
P2'
check "Links auf dieses Projekt zeigen auf den Fork" 'grep -q "https://github.com/framefilter/afterparty/issues" "$ROOT/custom_components/afterparty/manifest.json" && grep -q "api.github.com/repos/framefilter/afterparty/releases" "$ROOT/install.sh" && grep -q "api.github.com/repos/framefilter/afterparty/releases/latest" "$ROOT/src/afterpartyd/update.go"'
# Installation im README (beide Sprachen): Klonen vom Fork, jede genannte Datei gibt es, jede Option kennt das
# Skript, das sie bekommt; der ungetestete Weg (Erstinstallation auf einem Invoke ab Werk) steht offen da.
check "README: Installation nennt nur, was es gibt" 'python3 - "$ROOT" <<"P2"
import os, re, sys
root = sys.argv[1]
paths = re.compile(r"(?<![\w/.-])(?:\./)?((?:scripts|tools|docs|device|targets|custom_components)/[\w.-]+(?:/[\w.-]+)*|install\.sh|build\.sh|uninstall\.sh|[\w-]+/setup\.sh)")
for readme, head in (("README.md", "## Install"), ("docs/README.de.md", "## Installation")):
    text = open(os.path.join(root, readme), encoding="utf-8").read()
    m = re.search(r"^" + re.escape(head) + r"\n(.*?)(?=^## )", text, re.S | re.M)
    assert m, (readme, "kein Abschnitt " + head)
    sec = m.group(1)
    assert "git clone https://github.com/framefilter/afterparty.git && cd afterparty" in sec, (readme, "Klonen")
    assert "shrippen/leuchtfeuer.git" not in sec, (readme, "klont das Original")
    for link in re.findall(r"\]\(([^)#]+)(?:#[^)]*)?\)", sec):
        if not re.match(r"(?i)https?:", link):
            assert os.path.exists(os.path.join(root, os.path.dirname(readme), link)), (readme, link)
    blocks = re.findall(r"```sh\n(.*?)```", sec, re.S) + re.findall(r"`([^`\n]+)`", sec)
    for block in blocks:
        for line in block.split("\n"):
            line = re.sub(r"\s#\s.*$", "", line)
            for cmd in re.split(r"&&|\|\||[|;]", line):
                found = paths.findall(cmd)
                for p in found:
                    q = "targets/generic/setup.sh" if p.endswith("/setup.sh") and not p.startswith("targets/") else p
                    q = q.rstrip(".")
                    assert os.path.exists(os.path.join(root, q)), (readme, "fehlt: " + p)
                scripts = [p for p in found if re.search(r"\.(sh|py)$", p)]
                if not scripts:
                    continue
                s = "targets/generic/setup.sh" if scripts[0].endswith("/setup.sh") and not scripts[0].startswith("targets/") else scripts[0]
                src = open(os.path.join(root, s), encoding="utf-8").read()
                for opt in re.findall(r"(?<![\w-])--[a-z][a-z-]*", cmd.split(scripts[0], 1)[1]):
                    assert opt in src, (readme, s + " kennt " + opt + " nicht")
P2'
check "README: Erstinstallation ab Werk als ungetestet genannt" 'grep -q "The first install on a factory-fresh Invoke has not been run yet" "$ROOT/README.md" && grep -q "noch nicht auf einem Invoke ab Werk gelaufen" "$ROOT/docs/README.de.md"'
# erster Schritt aus einem frischen Klon: firmware/ ist nicht im Git, scripts/fetch.sh legt es an
check "scripts/fetch.sh in einem frischen Klon" 'T=$(mktemp -d) && mkdir -p "$T/r/scripts" "$T/bin" && cp "$ROOT/scripts/fetch.sh" "$T/r/scripts/" && printf "#!/bin/sh\nwhile [ \$# -gt 0 ]; do [ \"\$1\" = -O ] && : > \"\$2\"; shift; done\n" > "$T/bin/gh" && printf "#!/bin/sh\nexit 0\n" > "$T/bin/unzip" && chmod +x "$T/bin/gh" "$T/bin/unzip" && PATH="$T/bin:$PATH" bash "$T/r/scripts/fetch.sh" > /dev/null 2>&1 && [ -f "$T/r/firmware/83_IMAGE" ]; r=$?; rm -rf "$T"; [ $r = 0 ]'
exit $fail
