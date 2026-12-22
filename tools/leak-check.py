#!/usr/bin/env python3
"""Keine Angaben über ein bestimmtes Netz, einen Haushalt oder eine Person im Repository (tools/leak-check.sh).

Regeln (Inhalt, Dateinamen, Commit- und Tag-Texte):
  ip      private IPv4-Adressen außer den Beispielnetzen 192.168.1.x, 10.0.0.x und dem Einrichtungs-AP 192.168.43.1
  home    Home-Verzeichnisse von Personen (/home/<name>, /Users/<name>; nicht root, user)
  mac     MAC-Adressen außer offensichtlichen Beispielen
  email   E-Mail-Adressen außer reservierten Domains und den erlaubten Adressen (Identität, Co-Autor)
  ssid    WLAN-Namen, die einer ssid zugewiesen werden, außer Platzhaltern
  coord   Koordinaten (Breite/Länge-Paare, lat/lon-Zuweisungen)
  token   Schlüssel und Tokens (JWT, GitHub, AWS, sk-, private Schlüssel, Sendspin-Pairing, Passwort-Zuweisungen)
  local   Muster aus privaten Dateien außerhalb des Repositorys (eine PCRE-ähnliche Zeile je Muster)
  link    Symlinks, die aus dem Repository hinaus zeigen (absolut oder über ".."); ihr Ziel prüfen die Regeln oben
Geprüft wird, was git veröffentlicht: die Blobs im Index und in dem, was "git add -A" dazunähme (bei einem Symlink
also sein Ziel), nie die Dateien der Arbeitskopie.
Nur mit --history (Metadaten jedes Commits und Tags im Bereich):
  identity  Autor, Committer und Tagger genau die erlaubte Identität (tools/leak-check.allow: "identity <Name> <<Mail>>")
  date      Zeitzone +0000

Ausnahmen für private Muster (local) stehen privat (LEAK_ALLOW_FILE, sonst ~/.config/afterparty/leak-allow),
nie in der veröffentlichten Datei. Ausnahmen (tools/leak-check.allow): "<regel> <datei> <hash>", genau eine Zeile: <hash> sind die ersten 12 Hex-Zeichen
von SHA-256 über den Zeileninhalt (ausgeben mit --allow-entry <regel> <datei>:<zeile>). Ausgegeben werden nur Regel und
Ort, nie der gefundene Wert.
"""
import hashlib
import ipaddress
import os
import re
import subprocess
import sys

IP = re.compile(r"(?<![\d.])(10\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])|192\.168)\.\d{1,3}\.\d{1,3}(?![\d])")
IP_OK = re.compile(r"^((192\.168\.1|10\.0\.0)\.\d{1,3}|192\.168\.43\.1)$")
HOME = re.compile(r"(?<![\w.-])/(?:home|Users)/(?!(?:root|user)\b)[A-Za-z0-9._-]+")
MAC = re.compile(r"(?i)(?<![0-9a-f:-])[0-9a-f]{2}([:-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}(?![0-9a-f:-])")
# offensichtliche Beispiele: die ersten fünf Bytes ein Muster (aa:bb:cc:dd:ee:xx, 02:00:00:00:00:xx …) oder gleich
MAC_OK_PREFIX = {"aa:bb:cc:dd:ee", "00:11:22:33:44", "11:22:33:44:55", "01:23:45:67:89", "12:34:56:78:9a",
                 "02:00:00:00:00", "de:ad:be:ef:00"}
EMAIL = re.compile(r"[A-Za-z0-9._%+-]+@((?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,})\b")
EMAIL_OK_DOMAIN = re.compile(r"(?i)(^|\.)(example\.(com|org|net)|example|test|invalid|local|localhost)$")
SSID = re.compile(r"""(?i)\b(?:wifi_|wlan_)?ssid\b["']?\s*[:=]\s*["']([^"'\n]{1,32})["']""")
SSID_OK = re.compile(r"(?i)^(|\$.*|<.*>|\{.*\}|%.*|\.\.\.|x+|(my|your|example|test|demo|home|guest)[ _-]?"
                     r"(wifi|wlan|network|ssid|net)?|ssid|network|wlan|wifi|name)$")
COORD_PAIR = re.compile(r"(?<![\d.])(-?\d{1,2}\.\d{4,})\s*,\s*(-?\d{1,3}\.\d{4,})(?![\d.])")
COORD_KEY = re.compile(r"""(?i)\b(?:lat|latitude|lon|lng|longitude)\b["']?\s*[:=]\s*["']?(-?\d{1,3}\.\d{3,})""")
TOKEN = re.compile(r"\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}|\bgh[pousr]_[A-Za-z0-9]{30,}"
                   r"|\bgithub_pat_[A-Za-z0-9_]{40,}|\bAKIA[0-9A-Z]{16}\b|\bsk-[A-Za-z0-9_-]{20,}"
                   r"|-----BEGIN [A-Z ]*PRIVATE KEY-----|\bxox[bpas]-[A-Za-z0-9-]{10,}|\bSP:[0-9A-Za-z]{32,}"
                   r"""|(?i:\b(?:password|passwd|secret|api[_-]?key|token)\b["']?\s*[:=]\s*["']"""
                   r"""(?=[^"']*\d)(?=[^"']*[A-Za-z])[A-Za-z0-9+/_=.-]{16,}["'])""")
# Früherer Projektname (bis Dezember 2026): nur in Zeilen mit Ausnahme (Dank, Geschichte von upstream, Übergang)
NAME = re.compile("(?i)" + "leucht" + "feuer")  # aus Teilen: sonst träfe die Regel diese Zeile selbst
CO_AUTHOR = "noreply@anthropic.com"
RULES = ("ip", "home", "mac", "email", "ssid", "coord", "token", "local", "name", "link", "identity", "date")


def git(*args, data=None, env=None):
    return subprocess.run(["git", *args], input=data, capture_output=True, check=True,
                          env=None if env is None else {**os.environ, **env}).stdout


def link_outside(path, target):
    """Zeigt ein Symlink an path mit Ziel target aus dem Repository hinaus?"""
    if target.startswith("/"):
        return True
    full = os.path.normpath(os.path.join(os.path.dirname(path), target))
    return full == ".." or full.startswith("../")


def ip_hit(s):
    return any(not IP_OK.match(m.group(0)) and ipaddress.ip_address(m.group(0)).is_private for m in IP.finditer(s))


def mac_hit(s):
    for m in MAC.finditer(s):
        v = m.group(0).lower().replace("-", ":")
        if v[:14] not in MAC_OK_PREFIX and len(set(v.split(":")[:5])) > 1:
            return True
    return False


def email_hit(s, ok):
    return any(m.group(0).lower() not in ok and not EMAIL_OK_DOMAIN.search(m.group(1)) for m in EMAIL.finditer(s))


def coord_hit(s):
    for m in COORD_PAIR.finditer(s):
        if abs(float(m.group(1))) <= 90 and abs(float(m.group(2))) <= 180:
            return True
    return any(float(m.group(1)) != 0 for m in COORD_KEY.finditer(s))


class Checker:
    def __init__(self, local, allow, identity):
        self.local, self.allow, self.identity = local, allow, identity
        self.ok_emails = {CO_AUTHOR}
        if identity:
            self.ok_emails.add(identity.split("<")[-1].rstrip(">").lower())
        self.found = set()

    def rules(self, s):
        """Regeln, die auf den Text s anschlagen."""
        hits = []
        checks = (("ip", ip_hit), ("home", HOME.search), ("mac", mac_hit),
                  ("email", lambda x: email_hit(x, self.ok_emails)),
                  ("ssid", lambda x: any(not SSID_OK.match(m.group(1).strip()) for m in SSID.finditer(x))),
                  ("coord", coord_hit), ("token", TOKEN.search),
                  ("local", lambda x: self.local is not None and self.local.search(x)), ("name", NAME.search))
        for name, fn in checks:
            if fn(s):
                hits.append(name)
        return hits

    def line(self, path, loc, text):
        """Eine Zeile Inhalt (oder ein Name) an path, gemeldet als loc."""
        if not text:
            return
        hits = self.rules(text)
        if hits:
            h = line_hash(text)
            for r in hits:
                if (r, path, h) not in self.allow and ("any", path, h) not in self.allow:
                    self.found.add((r, loc))

    def blob(self, path, loc, data):
        for i, raw in enumerate(data.split(b"\n"), 1):
            if len(raw) > 4:
                self.line(path, f"{loc}:{i}", raw.decode("utf-8", "surrogateescape"))

    def person(self, loc, header):
        """Autor-, Committer- oder Tagger-Zeile: "<Name> <<Mail>> <Zeit> <Zone>"."""
        m = re.match(r"^(.*) (\d+) ([+-]\d{4})$", header)
        if not m:
            self.found.add(("identity", loc))
            return
        if m.group(1) != self.identity:
            self.found.add(("identity", loc))
        if m.group(3) != "+0000":
            self.found.add(("date", loc))


def line_hash(text):
    return hashlib.sha256(text.encode("utf-8", "surrogateescape")).hexdigest()[:12]


def read_patterns(f):
    """Muster einer Datei; ein ungültiges wird mit Datei und Zeile gemeldet (ohne den Wert) und übergangen."""
    out = []
    with open(f, encoding="utf-8") as fh:
        for nr, line in enumerate(fh, 1):
            p = line.rstrip("\n")
            if not p.strip() or p.startswith("#"):
                continue
            p = p[4:] if p.startswith("(?i)") else p  # alle Muster gelten ohne Groß-/Kleinschreibung
            try:
                re.compile(p)
                out.append(p)
            except re.error:
                print(f"leak-check: WARNING: invalid pattern in {f}, line {nr}", file=sys.stderr)
    return out


def load_local():
    """Private Muster: LEAK_PATTERNS_FILE (Dateien, mit ":" getrennt) oder die beiden Dateien unter
    ~/.config/afterparty. Zweiter Wert: fehlt eine davon, obwohl die andere da ist (unvollständig)."""
    env = os.environ.get("LEAK_PATTERNS_FILE")
    base = os.path.expanduser("~/.config/afterparty")
    files = env.split(":") if env is not None else [f"{base}/leak-patterns", f"{base}/leak-patterns-extra"]
    pats, have = [], []
    for f in files:
        ok = bool(f) and os.path.isfile(f) and os.access(f, os.R_OK)
        have.append(ok)
        if ok:
            pats += read_patterns(f)
    missing = [f for f, ok in zip(files, have) if f and not ok and f != "/dev/null"] if any(have) else []
    return (re.compile("|".join(f"(?:{p})" for p in pats), re.I) if pats else None), missing


def read_allow(f, private):
    """Ausnahmen einer Datei: (Menge (Regel, Pfad, Hash), Identität). Die veröffentlichte Datei darf keine für local
    enthalten: die Zeile verriete, welche öffentliche Zeile auf ein privates Muster passt."""
    allow, identity = set(), None
    with open(f, encoding="utf-8") as fh:
        for nr, line in enumerate(fh, 1):
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            rule, rest = line.split(None, 1)
            if rule == "identity" and not private:
                identity = rest
            elif rule == "local" and not private:
                print(f"leak-check: WARNING: {f}, line {nr}: ignored, local exceptions belong in the private allow "
                      "file (LEAK_ALLOW_FILE)", file=sys.stderr)
            elif rule != "identity":
                path, h = rest.rsplit(None, 1)
                allow.add((rule, path, h))
    return allow, identity


def load_allow(with_private):
    """Veröffentlichte Ausnahmen (tools/leak-check.allow) und, nur mit den privaten Mustern, die privaten
    (LEAK_ALLOW_FILE oder ~/.config/afterparty/leak-allow)."""
    allow, identity = set(), None
    if os.path.isfile("tools/leak-check.allow"):
        allow, identity = read_allow("tools/leak-check.allow", False)
    priv = os.environ.get("LEAK_ALLOW_FILE", os.path.expanduser("~/.config/afterparty/leak-allow"))
    if with_private and priv and os.path.isfile(priv):
        allow |= read_allow(priv, True)[0]
    return allow, identity


def index_entries(env=None):
    """(Modus, Blob, Pfad) je Eintrag im Index (ohne Submodule)."""
    out = set()
    for e in git("ls-files", "-s", "-z", env=env).split(b"\0"):
        if e:
            head, _, path = e.decode("utf-8", "surrogateescape").partition("\t")
            mode, sha, _ = head.split()
            if mode != "160000":
                out.add((mode, sha, path))
    return out


def tree(ck):
    """Was ein Commit veröffentlichen würde: der Index und ein Index-Kopie nach "git add -A" (neue, geänderte und
    nicht ignorierte Dateien, so wie git sie speichern würde)."""
    import shutil
    import tempfile
    entries = index_entries()
    with tempfile.TemporaryDirectory() as d:
        idx = git("rev-parse", "--path-format=absolute", "--git-path", "index").decode().strip()
        if os.path.isfile(idx):
            shutil.copyfile(idx, f"{d}/index")
        git("add", "-A", env={"GIT_INDEX_FILE": f"{d}/index"})
        entries |= index_entries({"GIT_INDEX_FILE": f"{d}/index"})
    for path in sorted({e[2] for e in entries}):
        ck.line(path, f"{path} (name)", path)
    paths = {}
    for mode, sha, path in sorted(entries):
        paths.setdefault(sha, []).append((mode, path))
    shas = list(paths)
    for i in range(0, len(shas), 200):
        for sha, _, data in batch(shas[i:i + 200]):
            for mode, path in paths[sha]:
                ck.blob(path, f"{path}", data)
                if mode == "120000" and link_outside(path, data.decode("utf-8", "surrogateescape")):
                    ck.found.add(("link", path))


def batch(shas):
    """Rohe Objekte zu shas über git cat-file --batch: Liste (sha, typ, bytes)."""
    if not shas:
        return []
    out = git("cat-file", "--batch", data=("\n".join(shas) + "\n").encode())
    res, i = [], 0
    while i < len(out):
        nl = out.index(b"\n", i)
        sha, typ, size = out[i:nl].decode().split()
        start = nl + 1
        res.append((sha, typ, out[start:start + int(size)]))
        i = start + int(size) + 1
    return res


def meta(ck, kind, sha, raw):
    """Commit oder Tag: Kopfzeilen (Personen, Zeitzone) und der ganze Text."""
    head, _, msg = raw.decode("utf-8", "surrogateescape").partition("\n\n")
    for h in head.split("\n"):
        key, _, val = h.partition(" ")
        if key in ("author", "committer", "tagger"):
            ck.person(f"{kind} {sha[:7]} {key}", val)
    for i, line in enumerate(msg.split("\n"), 1):
        ck.line(f"{kind}-message", f"{kind} {sha[:7]} message:{i}", line)


def history(ck, revs):
    commits = git("rev-list", *revs).decode().split()
    for sha, _, raw in batch(commits):
        meta(ck, "commit", sha, raw)
    inset = set(commits)
    for line in git("for-each-ref", "refs/tags", "--format=%(objecttype) %(objectname) %(*objectname)").decode().splitlines():
        typ, obj, target = (line.split() + [""])[:3]
        if typ == "tag" and (revs == ["--all"] or target in inset):
            for sha, _, raw in batch([obj]):
                meta(ck, "tag", sha, raw)
    objs = {}
    for line in git("rev-list", "--objects", *revs).decode("utf-8", "surrogateescape").splitlines():
        sha, _, path = line.partition(" ")
        if path:
            ck.line(path, f"{path} (name)", path)
            objs.setdefault(sha, path)
    kinds = git("cat-file", "--batch-check", data=("\n".join(objs) + "\n").encode()).decode().splitlines()
    blobs = [k.split()[0] for k in kinds if k.split()[1:2] == ["blob"]]
    for i in range(0, len(blobs), 200):
        for sha, _, data in batch(blobs[i:i + 200]):
            ck.blob(objs[sha], f"{objs[sha]}@{sha[:7]}", data)
    history_links(ck, revs)


def history_links(ck, revs):
    """Symlinks, die ein Commit im Bereich anlegt oder ändert (auch in Merges), mit Ziel außerhalb."""
    links = {}
    raw = git("log", "--raw", "-z", "-m", "--root", "--no-abbrev", "--format=", *revs).split(b"\0")
    for i, f in enumerate(raw):
        parts = f.decode("utf-8", "surrogateescape").lstrip("\n").split()
        if len(parts) == 5 and parts[0].startswith(":") and parts[1] == "120000" and i + 1 < len(raw):
            links.setdefault(parts[3], raw[i + 1].decode("utf-8", "surrogateescape"))
    for sha, _, data in batch(list(links)):
        if link_outside(links[sha], data.decode("utf-8", "surrogateescape")):
            ck.found.add(("link", f"{links[sha]}@{sha[:7]}"))


def allow_entry(rule, spec):
    path, _, nr = spec.rpartition(":")
    with open(path, "rb") as fh:
        text = fh.read().split(b"\n")[int(nr) - 1].decode("utf-8", "surrogateescape")
    print(f"{rule} {path} {line_hash(text)}")


def main(argv):
    os.chdir(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
    if argv[:1] == ["--allow-entry"]:
        allow_entry(argv[1], argv[2])
        return 0
    local, missing = load_local()
    allow, identity = load_allow(local is not None)
    ck = Checker(local, allow, identity)
    if argv[:1] == ["--history"]:
        history(ck, argv[1:] or ["--all"])
    else:
        tree(ck)
    for rule, loc in sorted(ck.found, key=lambda x: (x[1], x[0])):
        print(f"{rule}\t{loc}")
    counts = {r: sum(1 for f in ck.found if f[0] == r) for r in RULES}
    summary = ", ".join(f"{r} {n}" for r, n in counts.items())
    if ck.found:
        print(f"leak-check: {len(ck.found)} findings ({summary}); values are not shown "
              "(rules: tools/leak-check.py, exceptions: tools/leak-check.allow)", file=sys.stderr)
        return 1
    if missing:
        print(f"leak-check: WARNING: pattern file missing, check incomplete: {', '.join(missing)}", file=sys.stderr)
        return 2
    print(f"leak-check: nothing found ({summary})")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
