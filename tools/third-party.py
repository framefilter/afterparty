#!/usr/bin/env python3
"""Programme anderer Projekte in den Paketen: Lizenztexte und Quellen (Liste: tools/third-party.list).

  tools/third-party.py licenses            Lizenztexte neu schreiben: device/afterparty/licenses/ und THIRD_PARTY.md
                                           (holt die Quellen, prüft Prüfsumme oder Commit; Rust-Crates, Go-Module)
  tools/third-party.py check-stage <dir>   jedes ELF-Programm im Paketbaum ist eigenes oder in der Liste
  tools/third-party.py sources <paket>...  Quellarchiv zu einem Release: dist/afterparty-<Version>-sources.tar mit
                                           dem Repository beim Commit der Version und jeder Quelle aus der Liste
                                           (Archiv, Git-Stand, Crates, Go-Module), die eines der Pakete enthält

Nur Standardbibliothek; braucht git, für Go-Module go. Zwischenablage: build/third-party/.
"""
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import urllib.request
import zipfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CACHE = os.path.join(ROOT, "build", "third-party")
OUT = os.path.join(ROOT, "device", "afterparty", "licenses")
# eigene Programme (Quellen in diesem Repository); Go-Laufzeit und Module stehen trotzdem in der Liste
OWN = {"bin/afterpartyd", "bin/btagent", "bin/castrecv", "bin/keeper", "lib/ladspa/afterparty-eq.so",
       "lib/ladspa/afterparty-viz-tap.so", "lib/afterparty-ssl3compat.so", "lib/avahi-user-shim.so"}
LICENSE_NAMES = re.compile(r"(?i)^(licen[cs]e|copying|notice|patents|unlicense|copyright)([-._].*)?$")
# Rust-Crates und Go-Module: welches Programm sie enthält, welcher Eintrag ihren Stand nennt
ECOSYSTEMS = {"librespot": ("crates", "bin/librespot"), "sendspin-go": ("gomod", "bin/sendspin-player")}
OWN_GO = {"src/afterpartyd": "bin/afterpartyd", "src/btagent": "bin/btagent", "src/castrecv": "bin/castrecv",
          "src/keeper": "bin/keeper"}


class Entry:
    def __init__(self, line):
        f = line.split()
        if len(f) != 7:
            raise ValueError(f"third-party.list: 7 fields expected: {line}")
        self.name, self.spdx, self.kind, self.src, self.ref = f[:5]
        self.files = [] if f[5] == "-" else f[5].split(",")
        self.ships = f[6].split(",")


def read_list(text=None):
    if text is None:
        with open(os.path.join(ROOT, "tools", "third-party.list"), encoding="utf-8") as fh:
            text = fh.read()
    return [Entry(l) for l in text.splitlines() if l.strip() and not l.startswith("#")]


def cpp_versions(root=ROOT):
    """tools/sendspin-cpp.versions: NAME -> (Art, URL, Stand)."""
    out = {}
    with open(os.path.join(root, "tools", "sendspin-cpp.versions"), encoding="utf-8") as fh:
        for line in fh:
            f = line.split()
            if f[:1] == ["src"]:
                out[f[1]] = ("git", f[2], f[4])
            elif f[:1] == ["tool"]:
                out[f[1]] = ("tar", f[4].replace("{v}", f[2]), f[3])
    return out


def resolve(e, records, root=ROOT):
    """(Art, URL, Stand) eines Eintrags; records: Pfad im Paket -> Inhalt (für rec)."""
    if e.kind == "cpp":
        return cpp_versions(root)[e.src]
    if e.kind == "rec":
        text = records.get(e.ref)
        if text is None:
            raise SystemExit(f"third-party: {e.name}: {e.ref} missing (record of the built commit)")
        m = re.search(r"\b[0-9a-f]{40}\b", text)
        if not m:
            raise SystemExit(f"third-party: {e.name}: no commit in {e.ref}")
        return "git", e.src, m.group(0)
    return e.kind, e.src, e.ref


def download(url, sha, dest):
    if os.path.isfile(dest) and sha256(dest) == sha:
        return dest
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    req = urllib.request.Request(url, headers={"User-Agent": "third-party-fetch"})
    with urllib.request.urlopen(req, timeout=300) as r, open(dest + ".part", "wb") as fh:
        shutil.copyfileobj(r, fh)
    if sha256(dest + ".part") != sha:
        os.unlink(dest + ".part")
        raise SystemExit(f"third-party: wrong checksum: {url}")
    os.replace(dest + ".part", dest)
    return dest


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def git_checkout(url, commit):
    """Git-Stand commit von url im Zwischenspeicher, geprüft; Pfad des Arbeitsbaums."""
    d = os.path.join(CACHE, "git", re.sub(r"[^A-Za-z0-9]+", "_", url) + "-" + commit[:12])
    g = ["git", "-c", "advice.detachedHead=false", "-C", d]
    if not os.path.isdir(os.path.join(d, ".git")):
        os.makedirs(d, exist_ok=True)
        env = {**os.environ, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_TERMINAL_PROMPT": "0"}
        subprocess.run(g + ["init", "-q"], check=True, env=env)
        subprocess.run(g + ["fetch", "-q", "--depth", "1", url, commit], check=True, env=env)
        subprocess.run(g + ["checkout", "-q", "FETCH_HEAD"], check=True, env=env)
    head = subprocess.run(g + ["rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    if head != commit:
        raise SystemExit(f"third-party: {url} is at {head}, not {commit}")
    return d


def fetch(kind, url, ref):
    """Quelle holen: ("tar", Archiv) oder ("dir", Arbeitsbaum)."""
    if kind == "tar":
        return "tar", download(url, ref, os.path.join(CACHE, "dl", os.path.basename(url)))
    if kind == "git":
        return "dir", git_checkout(url, ref)
    if kind == "repo":
        return "dir", ROOT
    raise SystemExit(f"third-party: unknown kind {kind}")


def archive_members(path):
    """Dateien eines Archivs (tar oder zip) ohne die oberste Ebene: Pfad -> Leser."""
    out = {}
    if path.endswith((".zip", ".crate")) and zipfile.is_zipfile(path):
        z = zipfile.ZipFile(path)
        for n in z.namelist():
            out[n.split("/", 1)[-1]] = (lambda n=n: z.read(n))
        return out
    t = tarfile.open(path)
    for m in t.getmembers():
        if m.isfile():
            out[m.name.split("/", 1)[-1] if "/" in m.name else m.name] = (lambda m=m: t.extractfile(m).read())
    return out


def read_files(src, names):
    """Inhalt der Dateien names aus einer geholten Quelle; fehlt eine, Abbruch."""
    kind, path = src
    if kind == "tar":
        members = archive_members(path)
        got = {n: members[n]() for n in names if n in members}
    else:
        got = {}
        for n in names:
            p = os.path.join(path, n)
            if os.path.isfile(p):
                with open(p, "rb") as fh:
                    got[n] = fh.read()
    missing = [n for n in names if n not in got]
    if missing:
        raise SystemExit(f"third-party: {path}: licence file(s) missing: {', '.join(missing)}")
    return got


def text(data):
    return data.decode("utf-8", "replace").replace("\r\n", "\n").rstrip() + "\n"


def header(e, kind, url, ref):
    return (f"{e.name}\nLicence: {e.spdx}\nSource: {url} ({'sha256' if kind == 'tar' else 'commit'} {ref})\n"
            f"In the package: {', '.join(e.ships)}\n")


def write_entry(e, records):
    if e.kind == "rec" and e.ref not in records:
        # nur für die Lizenztexte: ohne Aufzeichnung des Baus der neueste Stand (das Quellarchiv braucht sie)
        head = subprocess.run(["git", "ls-remote", e.src, "HEAD"], check=True, capture_output=True, text=True)
        records = {**records, e.ref: head.stdout}
    kind, url, ref = resolve(e, records)
    texts = read_files(fetch(kind, url, ref), e.files)
    body = header(e, kind, url, ref) + "".join(f"\n===== {n} =====\n\n{text(d)}" for n, d in texts.items())
    with open(os.path.join(OUT, e.name + ".txt"), "w", encoding="utf-8") as fh:
        fh.write(body)


def cargo_crates(lock_dir):
    """Crates aus Cargo.lock (nur aus crates.io): Liste (Name, Version, SHA-256)."""
    with open(os.path.join(lock_dir, "Cargo.lock"), encoding="utf-8") as fh:
        blocks = fh.read().split("[[package]]")[1:]
    out = []
    for b in blocks:
        kv = dict(re.findall(r'^(\w+) = "([^"]*)"', b, re.M))
        if kv.get("source", "").startswith("registry+") and "checksum" in kv:
            out.append((kv["name"], kv["version"], kv["checksum"]))
    return out


def crate_file(name, ver, sha):
    url = f"https://static.crates.io/crates/{name}/{name}-{ver}.crate"
    return download(url, sha, os.path.join(CACHE, "crates", f"{name}-{ver}.crate"))


def licence_texts(members):
    """Lizenzdateien in der obersten Ebene eines Crates oder Moduls: Name -> Text."""
    return {n: text(read()) for n, read in sorted(members.items()) if "/" not in n and LICENSE_NAMES.match(n)}


def crate_licence(members):
    toml = text(members["Cargo.toml"]()) if "Cargo.toml" in members else ""
    m = re.search(r'^license\s*=\s*"([^"]+)"', toml, re.M)
    return m.group(1) if m else "see licence files"


def go_modules(moddir, env):
    """Go-Module, die in das Programm aus moddir eingehen: Liste (Pfad, Version, Verzeichnis)."""
    # ersetzte Module unter ihrem Ersatz; ein Ersatz durch ein Verzeichnis hat keine Version (eigener Code)
    fmt = ("{{with .Module}}{{if .Replace}}{{.Replace.Path}} {{.Replace.Version}}{{else}}{{.Path}} {{.Version}}{{end}}"
           " {{.Dir}}{{end}}")
    out = subprocess.run(["go", "list", "-deps", "-f", fmt, "./..."], cwd=moddir, env=env, check=True,
                         capture_output=True, text=True).stdout
    mods = set()
    for line in out.splitlines():
        f = line.split(" ", 2)
        if len(f) == 3 and f[1] and f[2]:
            mods.add((f[0], f[1], f[2]))
    return sorted(mods)


def go_env(cgo):
    return {**os.environ, "GOOS": "linux", "GOARCH": "arm", "GOARM": "7", "CGO_ENABLED": "1" if cgo else "0",
            "GOFLAGS": "-mod=mod", "GOWORK": "off"}


def dir_members(d):
    out = {}
    for n in os.listdir(d):
        p = os.path.join(d, n)
        if os.path.isfile(p):
            out[n] = (lambda p=p: open(p, "rb").read())
    return out


def dedup_write(path, title, items):
    """items: Liste (Bezeichnung, Lizenz, {Datei: Text}). Gleiche Texte stehen einmal, mit allen Bezeichnungen."""
    by_text = {}
    for label, lic, texts in items:
        for n, t in texts.items():
            by_text.setdefault(t, []).append(f"{label} ({lic}) {n}")
    lines = [title, "", "Components:"] + [f"  {label}: {lic}" for label, lic, _ in items]
    for t, users in by_text.items():
        lines += ["", "===== " + "; ".join(users) + " =====", "", t.rstrip()]
    with open(path, "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")


def write_crates(e):
    kind, url, ref = resolve(e, {})
    items = []
    for name, ver, sha in cargo_crates(fetch(kind, url, ref)[1]):
        members = archive_members(crate_file(name, ver, sha))
        items.append((f"{name} {ver}", crate_licence(members), licence_texts(members)))
    dedup_write(os.path.join(OUT, f"{e.name}-crates.txt"),
                f"Rust crates in {ECOSYSTEMS[e.name][1]} (Cargo.lock of {e.name} at {ref})", items)


def go_targets(entries, root, ships=None):
    """Go-Programme (Modulverzeichnis, Programm, cgo): die eigenen unter root und die aus der Liste."""
    targets = [(os.path.join(root, d), b, False) for d, b in OWN_GO.items() if os.path.isdir(os.path.join(root, d))]
    for e in entries:
        if ECOSYSTEMS.get(e.name, ("",))[0] == "gomod":
            targets.append((fetch(*resolve(e, {}, root))[1], ECOSYSTEMS[e.name][1], True))
    return [t for t in targets if ships is None or t[1] in ships]


def all_go_modules(targets):
    """(Pfad, Version, Verzeichnis) -> Programme, die das Modul enthalten."""
    seen = {}
    for moddir, binary, cgo in targets:
        for path, ver, d in go_modules(moddir, go_env(cgo)):
            seen.setdefault((path, ver, d), []).append(binary)
    return seen


def write_gomods():
    items = []
    seen = all_go_modules(go_targets(read_list(), ROOT))
    for (path, ver, d), bins in sorted(seen.items()):
        items.append((f"{path} {ver} [{', '.join(sorted(set(bins)))}]", "see licence files",
                      licence_texts(dir_members(d))))
    dedup_write(os.path.join(OUT, "go-modules.txt"), "Go modules in the Go programs", items)


def third_party_md(entries):
    rows = ["# Third-party software in the packages", "",
            "Generated by `tools/third-party.py licenses` from `tools/third-party.list`; the full licence texts are",
            "in `device/afterparty/licenses/` and in every package under `lib/licenses/`. The exact sources of a",
            "release (including the build scripts and patches of this repository at that version) come from",
            "`tools/third-party.py sources <package>`; for the GPL and LGPL components that archive is the",
            "corresponding source, available from the maintainer on request for three years after a release.", "",
            "| Component | Licence | In the package | Source |", "|---|---|---|---|"]
    for e in entries:
        src = e.src if e.kind != "cpp" else f"tools/sendspin-cpp.versions ({e.src})"
        rows.append(f"| {e.name} | {e.spdx} | {', '.join(f'`{s}`' for s in e.ships)} | {src} |")
    rows += ["", "Rust crates of librespot: `licenses/librespot-crates.txt`. Go modules of the Go programs:",
             "`licenses/go-modules.txt`. bluez-alsa is built without the fdk-aac codec (`BLUEALSA_AAC=1` adds it to a",
             "build of one's own; such a package must not be handed on)."]
    with open(os.path.join(ROOT, "THIRD_PARTY.md"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(rows) + "\n")


def build_records():
    """Aufzeichnungen der gebauten Stände für rec-Einträge, aus build/ (beim Schreiben der Lizenzen)."""
    rec = {}
    for pkg_path, build_path in (("lib/licenses/alac.commit", "build/shairport/alac.commit"),
                                 ("share/wake/SOURCE", "build/wake/SOURCE")):
        p = os.path.join(ROOT, build_path)
        if os.path.isfile(p):
            with open(p, encoding="utf-8") as fh:
                rec[pkg_path] = fh.read()
    return rec


def cmd_licenses():
    entries = read_list()
    os.makedirs(OUT, exist_ok=True)
    for f in os.listdir(OUT):
        os.unlink(os.path.join(OUT, f))
    records = build_records()
    for e in entries:
        write_entry(e, records)
        if ECOSYSTEMS.get(e.name, ("",))[0] == "crates":
            write_crates(e)
    write_gomods()
    third_party_md(entries)
    print(f"third-party: {len(entries)} components, licences in {os.path.relpath(OUT, ROOT)}")


def is_elf(path):
    with open(path, "rb") as fh:
        return fh.read(4) == b"\x7fELF"


def cmd_check_stage(stage):
    covered = {s for e in read_list() for s in e.ships} | OWN
    bad = []
    for d, _, files in os.walk(stage):
        for f in files:
            p = os.path.join(d, f)
            rel = os.path.relpath(p, stage)
            if not os.path.islink(p) and is_elf(p) and rel not in covered:
                bad.append(rel)
    for rel in sorted(bad):
        print(f"third-party: {rel}: program without an entry in tools/third-party.list (licence, source)",
              file=sys.stderr)
    return 1 if bad else 0


def read_package(path):
    """Version, Dateien und Aufzeichnungen (rec) eines Pakets."""
    with tarfile.open(path) as t:
        names = {m.name[2:] if m.name.startswith("./") else m.name for m in t.getmembers() if m.isfile()}
        def get(n):
            for cand in ("./" + n, n):
                try:
                    return t.extractfile(cand).read().decode()
                except KeyError:
                    continue
            return None
        version = (get("VERSION") or "").strip()
        records = {n: get(n) for n in ("lib/licenses/alac.commit", "share/wake/SOURCE") if n in names}
    if not re.fullmatch(r"v?\d+\.\d+\.\d+(-\d+-g[0-9a-f]+)?", version):
        raise SystemExit(f"third-party: {path}: version {version!r} names no commit")
    return version, names, records


def release_tree(version):
    """Commit der Version und ein entpackter Baum des Repositorys bei diesem Commit."""
    rev = version.rsplit("-g", 1)[1] if "-g" in version else version
    commit = subprocess.run(["git", "-C", ROOT, "rev-parse", "--verify", rev + "^{commit}"], check=True,
                            capture_output=True, text=True).stdout.strip()
    tree = os.path.join(CACHE, "release", commit)
    if not os.path.isdir(tree):
        os.makedirs(tree + ".part", exist_ok=True)
        data = subprocess.run(["git", "-C", ROOT, "archive", "--format=tar", commit], check=True,
                              capture_output=True).stdout
        tarfile.open(fileobj=io.BytesIO(data)).extractall(tree + ".part", filter="data")
        os.replace(tree + ".part", tree)
    return commit, tree


def add_bytes(out, name, data):
    info = tarfile.TarInfo(name)
    info.size, info.mtime, info.mode = len(data), 0, 0o644
    out.addfile(info, io.BytesIO(data))


def add_source(out, e, kind, url, ref, index):
    src = fetch(kind, url, ref)
    if src[0] == "tar":
        name = f"third-party/{e.name}/{os.path.basename(url)}"
        out.add(src[1], name, filter=lambda i: (setattr(i, "mtime", 0), i)[1])
    else:
        name = f"third-party/{e.name}/{e.name}-{ref[:12]}.tar.gz"
        add_bytes(out, name, subprocess.run(["git", "-C", src[1], "archive", "--format=tar.gz",
                                             f"--prefix={e.name}/", "HEAD"], check=True, capture_output=True).stdout)
    index.append(f"{e.name}\t{e.spdx}\t{url}\t{ref}\t{name}")


def add_ecosystems(out, entries, tree, ships, index):
    for e in entries:
        if ECOSYSTEMS.get(e.name, ("",))[0] == "crates" and ECOSYSTEMS[e.name][1] in ships:
            for name, ver, sha in cargo_crates(fetch(*resolve(e, {}, tree))[1]):
                arc = f"third-party/{e.name}-crates/{name}-{ver}.crate"
                out.add(crate_file(name, ver, sha), arc, filter=lambda i: (setattr(i, "mtime", 0), i)[1])
                index.append(f"{name} {ver}\tcrate\thttps://crates.io/crates/{name}\t{sha}\t{arc}")
    for (path, ver, d), _ in sorted(all_go_modules(go_targets(entries, tree, ships)).items()):
        esc = re.sub(r"[A-Z]", lambda m: "!" + m.group(0).lower(), path)
        z = os.path.join(go_modcache(), "cache", "download", esc, "@v", ver + ".zip")
        arc = f"third-party/go-modules/{esc.replace('/', '_')}@{ver}.zip"
        out.add(z, arc, filter=lambda i: (setattr(i, "mtime", 0), i)[1])
        index.append(f"{path} {ver}\tgo module\thttps://proxy.golang.org/{esc}/@v/{ver}.zip\t-\t{arc}")


def go_modcache():
    return subprocess.run(["go", "env", "GOMODCACHE"], check=True, capture_output=True, text=True).stdout.strip()


def cmd_sources(packages):
    pkgs = [read_package(p) for p in packages]
    versions = {v for v, _, _ in pkgs}
    if len(versions) != 1:
        raise SystemExit(f"third-party: packages of different versions: {', '.join(sorted(versions))}")
    version = versions.pop()
    ships = set().union(*(n for _, n, _ in pkgs))
    records = {k: v for _, _, r in pkgs for k, v in r.items()}
    commit, tree = release_tree(version)
    with open(os.path.join(tree, "tools", "third-party.list"), encoding="utf-8") as fh:
        entries = [e for e in read_list(fh.read()) if set(e.ships) & ships]
    os.makedirs(os.path.join(ROOT, "dist"), exist_ok=True)
    dest = os.path.join(ROOT, "dist", f"afterparty-{version}-sources.tar")
    index = []
    with tarfile.open(dest + ".part", "w", format=tarfile.PAX_FORMAT) as out:
        add_bytes(out, f"afterparty-{version}.tar.gz", subprocess.run(
            ["git", "-C", ROOT, "archive", "--format=tar.gz", f"--prefix=afterparty-{version}/", commit],
            check=True, capture_output=True).stdout)
        index.append(f"afterparty\tMIT\t(this repository)\t{commit}\tafterparty-{version}.tar.gz")
        for e in entries:
            add_source(out, e, *resolve(e, records, tree), index)
        add_ecosystems(out, entries, tree, ships, index)
        add_bytes(out, "SOURCES.tsv", ("name\tlicence\tsource\tref\tfile\n" + "\n".join(index) + "\n").encode())
    os.replace(dest + ".part", dest)
    print(f"third-party: {os.path.relpath(dest, ROOT)}: {len(index)} sources for {version}")
    return 0


if __name__ == "__main__":
    args = sys.argv[1:]
    if args[:1] == ["licenses"]:
        cmd_licenses()
    elif args[:1] == ["check-stage"] and len(args) == 2:
        sys.exit(cmd_check_stage(args[1]))
    elif args[:1] == ["sources"] and len(args) >= 2:
        sys.exit(cmd_sources(args[1:]))
    else:
        print(__doc__, file=sys.stderr)
        sys.exit(2)
