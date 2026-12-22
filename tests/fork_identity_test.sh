# Dank an das Original oben im README (vor dem ersten Abschnitt über das Programm), freundlich, ohne Kritik
check "README: Abschnitt über die Herkunft mit Link, oben" 'awk "/^## /{n++} /^## Where this comes from/{w=n} END{exit !(w==1)}" "$ROOT/README.md" && grep -q "started from \[Leuchtfeuer\](https://github.com/shrippen/leuchtfeuer) by shrippen" "$ROOT/README.md" && grep -q "If you want the original, use Leuchtfeuer" "$ROOT/README.md"'
check "README.de: Abschnitt über die Herkunft, oben" 'awk "/^## /{n++} /^## Woher das kommt/{w=n} END{exit !(w==1)}" "$ROOT/docs/README.de.md" && grep -q "Wer das Original möchte, nimmt Leuchtfeuer" "$ROOT/docs/README.de.md"'
# keine Darstellung als Behebung fremder Fehler: Änderungen heißen, was dieser Fork tut
check "keine Formulierung über Fehler des Originals" '! grep -n -i -E "(upstream|original|leuchtfeuer)(.s)? (bugs?|flaws?|mistakes?|faults?|vulnerabilit)|fix(ed|es)? (the |their |its )?(upstream|original)|security review" "$ROOT/README.md" "$ROOT/docs/README.de.md" "$ROOT/FORK_NOTES.md" "$ROOT/docs/index.html"'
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
check ".gitignore: Zielgerät-Dateien bleiben" '! git -C "$ROOT" check-ignore -q --no-index targets/invoke/target.env'
# erster Schritt aus einem frischen Klon: firmware/ ist nicht im Git, scripts/fetch.sh legt es an
check "scripts/fetch.sh in einem frischen Klon" 'T=$(mktemp -d) && mkdir -p "$T/r/scripts" "$T/bin" && cp "$ROOT/scripts/fetch.sh" "$T/r/scripts/" && printf "#!/bin/sh\nwhile [ \$# -gt 0 ]; do [ \"\$1\" = -O ] && : > \"\$2\"; shift; done\n" > "$T/bin/gh" && printf "#!/bin/sh\nexit 0\n" > "$T/bin/unzip" && chmod +x "$T/bin/gh" "$T/bin/unzip" && PATH="$T/bin:$PATH" bash "$T/r/scripts/fetch.sh" > /dev/null 2>&1 && [ -f "$T/r/firmware/83_IMAGE" ]; r=$?; rm -rf "$T"; [ $r = 0 ]'
