#!/usr/bin/env python3
"""Compares every pin with upstream and reports what is behind (weekly: .github/workflows/maintenance.yml).

    python3 tools/pin-check.py            Markdown report on stdout; exit 0 all current, 3 something behind or unknown

Checked: tools/pins (Go, actions, base images and their digests, the package snapshot date), the cross-gcc tool lines
of tools/sendspin-cpp.versions (binutils, gcc, gmp, mpfr, mpc, cmake), the top-level Python pins in
tools/ci/requirements-*.in and the CLDR release in tools/third-party.list (Windows time zones, tools/gen-windows-zones.py). sendspin-cpp itself has its own weekly check (sendspin-cpp-update.yml). Nothing is
changed; bumping is a pull request (FORK_NOTES.md, "Version pins"). Only the standard library.
PIN_CHECK_FIXTURES=<file.json> answers every request from that file (tests/pin_check_test.sh).
"""
import datetime
import json
import os
import re
import sys
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
IMAGE_PYTHON = (3, 13)  # Python of the CI image (its distribution package)
SNAPSHOT_MAX_DAYS = 90
FIXTURES = None
if os.environ.get("PIN_CHECK_FIXTURES"):
    with open(os.environ["PIN_CHECK_FIXTURES"], encoding="utf-8") as fh:
        FIXTURES = json.load(fh)


def fetch(url, headers=None, method="GET"):
    """Body (or for HEAD the Docker-Content-Digest) of url."""
    if FIXTURES is not None:
        if url not in FIXTURES:
            raise OSError(f"no fixture for {url}")
        return FIXTURES[url]
    req = urllib.request.Request(url, headers={"User-Agent": "pin-check", **(headers or {})}, method=method)
    with urllib.request.urlopen(req, timeout=30) as r:
        if method == "HEAD":
            return r.headers.get("Docker-Content-Digest", "")
        return r.read().decode("utf-8", "replace")


def github(path):
    tok = os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
    h = {"Accept": "application/vnd.github+json"}
    if tok:
        h["Authorization"] = f"Bearer {tok}"
    return json.loads(fetch(f"https://api.github.com/{path}", h))


def vkey(v):
    return tuple(int(x) for x in re.findall(r"\d+", v))


def newest(versions):
    return max(versions, key=vkey) if versions else None


def registry_digest(ref):
    """Index digest of name:tag on Docker Hub or ghcr.io."""
    name, tag = ref.rsplit(":", 1)
    if name.startswith("ghcr.io/"):
        repo, reg = name[len("ghcr.io/"):], "https://ghcr.io"
        tok = json.loads(fetch(f"https://ghcr.io/token?scope=repository:{repo}:pull"))["token"]
    else:
        repo = name if "/" in name else f"library/{name}"
        reg = "https://registry-1.docker.io"
        tok = json.loads(fetch("https://auth.docker.io/token?service=registry.docker.io"
                               f"&scope=repository:{repo}:pull"))["token"]
    accept = ("application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, "
              "application/vnd.docker.distribution.manifest.v2+json")
    return fetch(f"{reg}/v2/{repo}/manifests/{tag}", {"Authorization": f"Bearer {tok}", "Accept": accept}, "HEAD")


class Report:
    def __init__(self):
        self.behind, self.unknown, self.current = [], [], []

    def check(self, what, fn):
        try:
            res = fn()
        except Exception as e:  # network, format: listed, the other checks go on
            self.unknown.append(f"{what}: could not check ({type(e).__name__}: {e})")
            return
        if res:
            self.behind.append(f"{what}: {res}")
        else:
            self.current.append(what)


def read_pins():
    pins = []
    with open(os.path.join(ROOT, "tools/pins"), encoding="utf-8") as fh:
        for line in fh:
            if line.strip() and not line.startswith("#"):
                pins.append(line.split())
    return pins


def go_check(pinned):
    def f():
        rel = json.loads(fetch("https://go.dev/dl/?mode=json&include=all"))
        stable = [r["version"][2:] for r in rel if r.get("stable")]
        minor = ".".join(pinned.split(".")[:2])
        same = newest([v for v in stable if v.startswith(minor + ".")])
        top = newest(stable)
        notes = []
        if same and vkey(same) > vkey(pinned):
            notes.append(f"{pinned} -> {same} (go line and the golang image tag in tools/pins)")
        if top and vkey(top)[:2] > vkey(pinned)[:2]:
            notes.append(f"newer minor release {top} exists")
        return "; ".join(notes)
    return f


def action_check(name, tag):
    repo = "/".join(name.split("/")[:2])

    def f():
        latest = github(f"repos/{repo}/releases/latest")["tag_name"]
        return f"{tag} -> {latest}" if vkey(latest) > vkey(tag) else ""
    return f


def image_check(ref, digest):
    def f():
        notes = []
        name, tag = ref.rsplit(":", 1)
        if name == "node":
            major = tag.split(".")[0]
            idx = json.loads(fetch("https://nodejs.org/dist/index.json"))
            same = newest([r["version"][1:] for r in idx if r["version"].startswith(f"v{major}.")])
            cur = tag.split("-")[0]
            if same and vkey(same) > vkey(cur):
                notes.append(f"node {cur} -> {same} (tag {same}{tag[len(cur):]})")
        if name.endswith("astral-sh/uv"):
            latest = github("repos/astral-sh/uv/releases/latest")["tag_name"]
            if vkey(latest) > vkey(tag):
                notes.append(f"uv {tag} -> {latest}")
        now = registry_digest(ref)
        if now and now != digest:
            notes.append(f"the tag {tag} now points to a new image ({now[:19]}…; rebuilt upstream, e.g. security fixes)")
        return "; ".join(notes)
    return f


def snapshot_check(stamp, today):
    def f():
        d = datetime.datetime.strptime(stamp[:8], "%Y%m%d").date()
        age = (today - d).days
        return f"distribution packages of the CI image are from {d} ({age} days old)" if age > SNAPSHOT_MAX_DAYS else ""
    return f


GNU_LISTINGS = {
    "binutils": ("https://ftp.gnu.org/gnu/binutils/", r"binutils-(\d+\.\d+(?:\.\d+)?)\.tar\.xz"),
    "gcc": ("https://ftp.gnu.org/gnu/gcc/", r"gcc-(\d+\.\d+\.\d+)/"),
    "gmp": ("https://gcc.gnu.org/pub/gcc/infrastructure/", r"gmp-(\d+\.\d+\.\d+)\.tar\.bz2"),
    "mpfr": ("https://gcc.gnu.org/pub/gcc/infrastructure/", r"mpfr-(\d+\.\d+\.\d+)\.tar\.bz2"),
    "mpc": ("https://gcc.gnu.org/pub/gcc/infrastructure/", r"mpc-(\d+\.\d+\.\d+)\.tar\.gz"),
}


def tool_check(name, pinned):
    def f():
        if name == "cmake":
            latest = github("repos/Kitware/CMake/releases/latest")["tag_name"].lstrip("v")
            return f"{pinned} -> {latest}" if vkey(latest) > vkey(pinned) else ""
        url, rx = GNU_LISTINGS[name]
        found = sorted(set(re.findall(rx, fetch(url))), key=vkey)
        if not found:
            raise ValueError(f"no versions in {url}")
        top = found[-1]
        if vkey(top) <= vkey(pinned):
            return ""
        if name == "gcc":
            same = newest([v for v in found if v.split(".")[0] == pinned.split(".")[0]])
            parts = []
            if vkey(same) > vkey(pinned):
                parts.append(f"{pinned} -> {same} (same major)")
            parts.append(f"newest {top}")
            return "; ".join(parts)
        return f"{pinned} -> {top}"
    return f


def pypi_check(pkg, pinned):
    def f():
        info = json.loads(fetch(f"https://pypi.org/pypi/{pkg}/json"))["info"]
        latest = info["version"]
        if vkey(latest) <= vkey(pinned):
            return ""
        note = f"{pinned} -> {latest}"
        m = re.search(r">=\s*(\d+)\.(\d+)", info.get("requires_python") or "")
        if m and (int(m.group(1)), int(m.group(2))) > IMAGE_PYTHON:
            note += (f" (needs Python {m.group(1)}.{m.group(2)}; the CI image has "
                     f"{IMAGE_PYTHON[0]}.{IMAGE_PYTHON[1]}: newest that fits is not looked up)")
        return note
    return f


def check_pins(rep, today):
    for p in read_pins():
        kind = p[0]
        if kind == "go":
            rep.check(f"Go {p[1]}", go_check(p[1]))
        elif kind == "action":
            rep.check(f"action {p[1]} {p[3]}", action_check(p[1], p[3]))
        elif kind == "image":
            rep.check(f"image {p[1]}", image_check(p[1], p[2]))
        elif kind == "snapshot":
            rep.check(f"package snapshot {p[2]}", snapshot_check(p[2], today))


def check_tools(rep):
    with open(os.path.join(ROOT, "tools/sendspin-cpp.versions"), encoding="utf-8") as fh:
        rows = [line.split() for line in fh]
    for f in rows:
        if len(f) >= 3 and f[0] == "tool":
            rep.check(f"cross-gcc tool {f[1]} {f[2]} (tools/sendspin-cpp.versions)", tool_check(f[1], f[2]))


def check_python(rep):
    cidir = os.path.join(ROOT, "tools/ci")
    for fn in sorted(x for x in os.listdir(cidir) if x.startswith("requirements-") and x.endswith(".in")):
        with open(os.path.join(cidir, fn), encoding="utf-8") as fh:
            pins = [re.match(r"^([A-Za-z0-9_.-]+)==(\S+)", line) for line in fh]
        for m in filter(None, pins):
            rep.check(f"Python {m.group(1)} {m.group(2)} (tools/ci/{fn})", pypi_check(m.group(1), m.group(2)))


def cldr_check(url):
    def f():
        m = re.search(r"/releases/download/(release-[0-9-]+)/", url)
        if not m:
            raise ValueError(f"no release tag in {url}")
        latest = github("repos/unicode-org/cldr/releases/latest")["tag_name"]
        if vkey(latest) <= vkey(m.group(1)):
            return ""
        return f"{m.group(1)} -> {latest} (cldr line in tools/third-party.list, then tools/gen-windows-zones.py)"
    return f


def check_cldr(rep):
    path = os.path.join(ROOT, "tools/third-party.list")
    if not os.path.isfile(path):
        return
    with open(path, encoding="utf-8") as fh:
        rows = [line.split() for line in fh if line.startswith("cldr ")]
    for f in rows:
        rep.check(f"CLDR {f[3].rsplit('/', 1)[-1]} (tools/third-party.list)", cldr_check(f[3]))


def render(rep):
    out = ["Weekly comparison of the pins with upstream (`tools/pin-check.py`). Bump in a pull request: "
           "FORK_NOTES.md, section \"Version pins\"; CI checks the PR, then merge.", ""]
    if rep.behind:
        out += ["## Behind upstream", ""] + [f"- [ ] {b}" for b in rep.behind] + [""]
    if rep.unknown:
        out += ["## Could not be checked", ""] + [f"- {u}" for u in rep.unknown] + [""]
    out += [f"Current: {len(rep.current)} of {len(rep.current) + len(rep.behind) + len(rep.unknown)} pins."]
    return "\n".join(out)


def main():
    t = os.environ.get("PIN_CHECK_TODAY")
    today = datetime.date.fromisoformat(t) if t else datetime.date.today()
    rep = Report()
    check_pins(rep, today)
    check_tools(rep)
    check_python(rep)
    check_cldr(rep)
    print(render(rep))
    return 3 if rep.behind or rep.unknown else 0


if __name__ == "__main__":
    sys.exit(main())
