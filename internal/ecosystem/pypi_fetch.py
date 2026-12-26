"""Downloads a PyPI release and its dependencies. Runs with network access, so
it must never run code from a package: wheels are unpacked by uv, and sdists
are only read as data. pypi_build.py builds the sdists later, without network.

Runs as: python -I pypi_fetch.py request.json
"""
import ast
import configparser
import csv
import hashlib
import io
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import time
import tomllib
import urllib.error
import urllib.parse
import urllib.request
import zipfile

from pip._vendor.packaging.requirements import Requirement
from pip._vendor.packaging.specifiers import SpecifierSet
from pip._vendor.packaging.tags import compatible_tags, cpython_tags
from pip._vendor.packaging.utils import canonicalize_name, parse_wheel_filename
from pip._vendor.packaging.version import Version

SITE = "/work/site-packages"
STATE = "/work/build"
CACHE = "/cache/sdists"
SDIST_EXT = (".tar.gz", ".tgz", ".tar.bz2", ".tar.xz", ".tar", ".zip")
MAX_SDIST = 300 << 20
MAX_MEMBER = 2 << 20
MAX_SDISTS = 40


def fail(msg):
    sys.stderr.write("error: %s\n" % msg)
    sys.exit(1)


def get(url, limit, accept=None):
    if not url.startswith(("https://pypi.org/", "https://files.pythonhosted.org/")):
        raise ValueError("unexpected download address")
    req = urllib.request.Request(url, headers={"User-Agent": "whichver", **({"Accept": accept} if accept else {})})
    for attempt in range(4):
        try:
            with urllib.request.urlopen(req, timeout=60) as r:
                data = r.read(limit + 1)
            if len(data) > limit:
                raise ValueError("download is too large")
            return data
        except urllib.error.HTTPError as e:
            if e.code < 500 and e.code != 429 or attempt == 3:
                raise
        except OSError:
            if attempt == 3:
                raise
        time.sleep(attempt + 1)


class Index:
    """What PyPI has of one project, as of the cut-off date."""

    cache = {}

    def __init__(self, name):
        self.files = []  # (Version, file dict, is wheel)
        try:
            raw = get("https://pypi.org/simple/%s/" % urllib.parse.quote(name), 128 << 20,
                      "application/vnd.pypi.simple.v1+json")
        except urllib.error.HTTPError as e:
            if e.code != 404:
                raise
            return
        for f in json.loads(raw).get("files", []):
            fn = f["filename"]
            # The release under test may have got more files later on.
            if BEFORE and f.get("upload-time", "") > BEFORE and canonicalize_name(name) != TARGET:
                continue
            try:
                if fn.endswith(".whl"):
                    self.files.append((parse_wheel_filename(fn)[1], f, True))
                    continue
                ext = next((e for e in SDIST_EXT if fn.lower().endswith(e)), None)
                if ext:
                    self.files.append((sdist_version(name, fn[:-len(ext)]), f, False))
            except ValueError:
                continue

    @classmethod
    def of(cls, name):
        name = canonicalize_name(name)
        if name not in cls.cache:
            cls.cache[name] = cls(name)
        return cls.cache[name]

    def sdist(self, spec):
        """Newest sdist that satisfies spec and this Python."""
        best = None
        for v, f, wheel in self.files:
            if wheel or not spec.contains(v, prereleases=True):
                continue
            exact = any(s.operator in ("==", "===") for s in spec)
            if not exact and (f.get("yanked") or v.is_prerelease):
                continue
            try:
                if f.get("requires-python") and not SpecifierSet(f["requires-python"]).contains(PY + ".99"):
                    continue
            except ValueError:
                pass
            # Prefer .tar.gz over other formats of the same version.
            key = (v, f["filename"].endswith(".tar.gz"))
            if best is None or key > best[0]:
                best = (key, f)
        return best and (best[0][0], best[1])

    def has_wheel(self, spec):
        return any(wheel and spec.contains(v, prereleases=True) and
                   parse_wheel_filename(f["filename"])[3] & TAGS for v, f, wheel in self.files)


def sdist_version(name, stem):
    want = canonicalize_name(name)
    for m in re.finditer("-", stem):
        if canonicalize_name(stem[:m.start()]) == want:
            return Version(stem[m.end():])
    raise ValueError(stem)


def download(f):
    want = f["hashes"]["sha256"]
    if not re.fullmatch("[0-9a-f]{64}", want):
        raise ValueError("bad hash")
    path = os.path.join(CACHE, want)
    try:
        with open(path, "rb") as h:
            data = h.read()
        if hashlib.sha256(data).hexdigest() == want:
            return data
    except OSError:
        pass
    data = get(f["url"], MAX_SDIST)
    if hashlib.sha256(data).hexdigest() != want:
        raise ValueError("the hash of %s does not match" % f["filename"])
    os.makedirs(CACHE, exist_ok=True)
    tmp = "%s.%d.%d" % (path, os.getpid(), time.time_ns())
    with open(tmp, "wb") as h:
        h.write(data)
    os.replace(tmp, path)
    return data


def members(data):
    """Small text files of an sdist that describe its needs, by path below the top directory."""
    out = {}

    def want(name):
        parts = name.replace("\\", "/").removeprefix("./").split("/")
        rel = "/".join(parts[1:])
        if rel in ("setup.py", "setup.cfg", "pyproject.toml", "PKG-INFO", "requirements.txt") or \
                rel.endswith(".egg-info/requires.txt") and rel.count("/") <= 2:
            return rel

    if data[:2] == b"PK":
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            for i in z.infolist():
                rel = want(i.filename)
                if rel and i.file_size <= MAX_MEMBER:
                    out[rel] = z.read(i)
    else:
        with tarfile.open(fileobj=io.BytesIO(data)) as t:
            for i in t:
                rel = want(i.name)
                if rel and i.isfile() and i.size <= MAX_MEMBER:
                    out[rel] = t.extractfile(i).read()
    return {k: v.decode("utf-8", "replace") for k, v in out.items()}


def reqs(items):
    """Parses requirements and drops everything that is not a plain name."""
    out = []
    for s in items:
        if not isinstance(s, str):
            continue
        s = re.sub(r"\s#.*", "", s).strip()
        try:
            r = Requirement(s)
        except ValueError:
            m = re.match(r"([A-Za-z0-9][\w.-]*)\s*(?:[<>=!~(]|$)", s)
            if not m:
                continue
            r = Requirement(m[1])  # a specifier of its time that no longer parses
        if not r.url:
            out.append(r)
    return out


def setup_py(src):
    """Reads literal requirement lists out of a setup.py without running it."""
    found = {"install_requires": [], "setup_requires": []}
    try:
        tree = ast.parse(src)
    except (SyntaxError, ValueError, RecursionError, MemoryError):  # Python 2, usually
        for key in found:
            for m in re.finditer(key + r"['\"]?\s*[=:]\s*\[(.*?)\]", src, re.S):
                found[key] += [a or b for a, b in re.findall(r"'([^'\n]*)'|\"([^\"\n]*)\"", m[1])]
        return found
    lists = {}

    def literal(node):
        if isinstance(node, ast.Name):
            return lists.get(node.id, [])
        if isinstance(node, ast.BinOp):
            return literal(node.left) + literal(node.right)
        if isinstance(node, (ast.List, ast.Tuple)):
            return [e.value for e in node.elts if isinstance(e, ast.Constant) and isinstance(e.value, str)]
        if isinstance(node, ast.Constant) and isinstance(node.value, str):
            return node.value.splitlines()
        return []

    nodes = list(ast.walk(tree))
    for n in nodes:
        if isinstance(n, ast.Assign) and isinstance(n.value, (ast.List, ast.Tuple, ast.BinOp)):
            for t in n.targets:
                if isinstance(t, ast.Name):
                    lists[t.id] = literal(n.value)
                    if t.id in found:
                        found[t.id] += lists[t.id]
                elif isinstance(t, ast.Subscript) and isinstance(t.slice, ast.Constant) and t.slice.value in found:
                    found[t.slice.value] += literal(n.value)
    for n in nodes:
        if isinstance(n, ast.keyword) and n.arg in found:
            found[n.arg] += literal(n.value)
        elif isinstance(n, ast.Dict):
            for k, v in zip(n.keys, n.values):
                if isinstance(k, ast.Constant) and k.value in found:
                    found[k.value] += literal(v)
    return found


def needs(files, extras):
    """(run-time requirements, build requirements) of an sdist."""
    run, build = [], []
    cfg = configparser.RawConfigParser(strict=False)
    try:
        cfg.read_string(files.get("setup.cfg", ""))
    except configparser.Error:
        pass
    opt = lambda k: cfg.get("options", k, fallback="").splitlines()
    try:
        project = tomllib.loads(files.get("pyproject.toml", ""))
    except (ValueError, RecursionError):
        project = {}
    get_ = lambda d, k, t: d.get(k) if isinstance(d.get(k), t) else t()
    build += get_(get_(project, "build-system", dict), "requires", list)
    static = setup_py(files.get("setup.py", ""))
    build += static["setup_requires"] + opt("setup_requires")
    if "cython" in files.get("setup.py", "").lower() and "pyproject.toml" not in files:
        build.append("cython")

    meta = files.get("PKG-INFO", "").split("\n\n")[0]
    requires = [k for k in files if k.endswith("requires.txt")]
    if re.search("(?m)^Requires-Dist:", meta):
        run += [m.strip() for m in re.findall("(?m)^Requires-Dist:(.*)$", meta)]
    elif requires:
        extra = marker = ""
        for line in files[min(requires, key=len)].splitlines():
            line = line.strip()
            if line.startswith("["):
                extra, _, marker = line.strip("[]").partition(":")
            elif line and not line.startswith("#") and (not extra or canonicalize_name(extra) in extras):
                run.append("%s; %s" % (line, marker) if marker else line)
    else:
        run += static["install_requires"] + opt("install_requires")
        run += get_(get_(project, "project", dict), "dependencies", list)
        if not run and "requirements.txt" in files.get("setup.py", ""):
            run += [x for x in files.get("requirements.txt", "").splitlines() if not x.lstrip().startswith(("#", "-"))]
    env = {"python_version": PY, "python_full_version": PY + ".9", "platform_python_implementation": "CPython",
           "implementation_name": "cpython" if PY != "2.7" else "", "sys_platform": "linux" if PY != "2.7" else "linux2",
           "platform_system": "Linux", "os_name": "posix"}
    keep = []
    for r in reqs(run):
        try:
            if r.marker and not any(r.marker.evaluate({**env, "extra": e}) for e in extras | {""}):
                continue
        except Exception:
            pass
        r.marker = None
        keep.append(r)
    return keep, [r for r in reqs(build) if not r.marker or r.marker.evaluate({**env, "extra": ""})]


def uv(target, requirements, excludes, before):
    """Installs wheels only. Returns the error text, or None."""
    lines = {"req": requirements, "exc": excludes}
    for k, v in lines.items():
        with open("/tmp/" + k, "w") as h:
            h.write("".join("%s\n" % x for x in v))
    argv = ["/usr/local/bin/uv", "pip", "install", "--no-config", "--no-progress", "--color=never",
            "--only-binary=:all:", "--link-mode=copy", "--cache-dir=/cache/uv",
            "--python=/usr/local/bin/python3", "--no-python-downloads", "--index-strategy=first-index",
            "--default-index=https://pypi.org/simple", "--python-version=" + PY,
            "--python-platform=" + PLATFORM, "--target=" + target, "--requirements=/tmp/req", "--excludes=/tmp/exc"]
    if before:
        argv += ["--exclude-newer=" + before, "--exclude-newer-package=%s=2100-01-01T00:00:00Z" % TARGET]
    p = subprocess.run(argv, cwd="/tmp", capture_output=True, text=True, errors="replace")
    sys.stdout.write(p.stdout + p.stderr)
    return p.stderr if p.returncode else None


def wheelless(err):
    """Names of packages that uv could not use because they have no fitting wheel."""
    text = re.sub(r"\s+", " ", err)
    names = re.findall(r"Wheels are required for `([\w.-]+)`", text)
    names += re.findall(r"([A-Za-z0-9][\w.-]*?)(?:\[[\w,.-]*\])?(?:[=<>!~][^ ]*)? (?:has|have) no (?:usable )?wheels?", text)
    names += re.findall(r"no (?:usable )?wheels? (?:for|of) `?([A-Za-z0-9][\w.-]*)", text)
    if not names:  # an unfamiliar message: consider every name in it
        names = re.findall(r"([A-Za-z0-9][\w.-]*)(?:\[[\w,.-]*\])?[=<>!~]=?", text)[:20]
    return list(dict.fromkeys(canonicalize_name(n) for n in names))


def trim_record(info):
    """Drops paths outside of SITE from the list of files that a wheel brought
    along. uv deletes whatever is on it, and /cache is within reach."""
    path = os.path.join(info, "RECORD")
    with open(path, newline="", errors="replace") as h:
        rows = [r for r in csv.reader(h) if r]
    with open(path, "w", newline="", errors="replace") as h:
        csv.writer(h).writerows(
            r for r in rows if os.path.realpath(os.path.join(SITE, r[0])).startswith(SITE + "/"))


def swap_narrow():
    """uv takes narrow-unicode wheels for Python 2.7, but the images have a wide build."""
    bad = []
    for d in sorted(os.listdir(SITE)) if os.path.isdir(SITE) else []:
        try:
            with open(os.path.join(SITE, d, "WHEEL")) as h:
                tags = re.findall(r"(?m)^Tag: *cp27-(cp27mu?)-", h.read())
        except OSError:
            continue
        if tags and "cp27mu" not in tags:
            name, version = d.removesuffix(".dist-info").rsplit("-", 1)
            trim_record(os.path.join(SITE, d))
            subprocess.run(["/usr/local/bin/uv", "pip", "uninstall", "--no-config", "--target=" + SITE,
                            "--cache-dir=/cache/uv", "--python=/usr/local/bin/python3", name],
                           cwd="/tmp", check=True)
            argv = [sys.executable, "-I", "-m", "pip", "install", "--isolated", "--no-deps", "--only-binary=:all:",
                    "--cache-dir=/cache/pip", "--index-url=https://pypi.org/simple", "--implementation=cp",
                    "--python-version=27", "--abi=cp27mu", "--target=" + SITE, "--disable-pip-version-check",
                    "--root-user-action=ignore", "--no-compile", "%s==%s" % (name, version)]
            argv += ["--platform=%s_%s" % (p, platform.machine()) for p in ("manylinux2014", "manylinux2010", "manylinux1")]
            if subprocess.run(argv, cwd="/tmp").returncode:
                bad.append((canonicalize_name(name), version))
    return bad


def main():
    roots = [Requirement("%s==%s" % (REQ["name"], REQ["version"]))] + [Requirement(w) for w in REQ["with"]]
    sdists, excluded, builds, build_reqs = {}, [], [], []

    def take(name):
        """Uses the sdist of name. Returns False if there is none."""
        nonlocal roots
        spec, extras = SpecifierSet(), set()
        for r in roots:
            if canonicalize_name(r.name) == name:
                spec &= r.specifier
                extras |= {canonicalize_name(e) for e in r.extras}
        got = Index.of(name).sdist(spec)
        if not got:
            return False
        version, f = got
        data = download(f)
        run, build = needs(members(data), extras)
        print("%s %s has no wheel for Python %s; its source needs: %s" % (
            name, version, PY, ", ".join(map(str, run)) or "nothing"))
        ext = next(e for e in SDIST_EXT if f["filename"].lower().endswith(e))
        fn = "%s-%s%s" % (re.sub(r"[^\w.]", "_", name), re.sub(r"[^\w.+!]", "_", str(version)), ext)
        os.makedirs(STATE + "/sdists", exist_ok=True)
        with open("%s/sdists/%s" % (STATE, fn), "wb") as h:
            h.write(data)
        sdists[name] = version
        excluded.append(name)
        builds.insert(0, fn)  # dependencies are found later and built earlier
        build_reqs.extend(build)
        roots += run
        return True

    # The usual case for old releases: it is clear from the start.
    if not Index.of(TARGET).has_wheel(roots[0].specifier) and not take(TARGET):
        kinds = {f["filename"].rsplit(".", 1)[-1] for v, f, _ in Index.of(TARGET).files if v in roots[0].specifier}
        fail("%s %s has no source archive and no wheel for Python %s on Linux" % (TARGET, REQ["version"], PY)
             if kinds else "PyPI has no file of %s %s that can be installed here" % (TARGET, REQ["version"]))
    while True:
        rest = [r for r in roots if canonicalize_name(r.name) not in sdists]
        err = uv(SITE, rest, excluded, BEFORE) if rest else None
        new = []
        if err is None:
            if PY != "2.7":
                break
            narrow = swap_narrow()
            if not narrow:
                break
            for name, version in narrow:
                roots.append(Requirement("%s==%s" % (name, version)))
                new.append(name)
        else:
            new = [n for n in wheelless(err) if n not in sdists]
        if len(sdists) + len(new) > MAX_SDISTS or not [n for n in new if take(n)]:
            lines = [x for x in (err or "a dependency has no wheel for wide Python 2.7").splitlines()
                     if x.strip() and not x.startswith("Using ")]
            fail("cannot resolve the dependencies: " + re.sub(r"[\s×╰─▶]+", " ", " ".join(lines)).strip()[:600])
        shutil.rmtree(SITE, ignore_errors=True)
    if not builds:
        return
    # Build tools: of the time, but never older than the last ones that build
    # everything of the setup.py era.
    base = ["setuptools", "wheel"]
    since = max(BEFORE, "2021-08-20T00:00:00Z") if BEFORE else ""
    if BEFORE and BEFORE < "2020-03-08":
        base = ["setuptools<46", "wheel"]  # 46 dropped Feature
    elif BEFORE and BEFORE < "2021-08-20":
        base = ["setuptools<58", "wheel"]  # 58 dropped use_2to3
    have = {canonicalize_name(r.name) for r in build_reqs}
    want = [r for r in build_reqs if canonicalize_name(r.name) not in ("setuptools", "distribute")] + \
           [Requirement(b) for b in base if b != "wheel" or "wheel" not in have]
    for date in dict.fromkeys((BEFORE, since)):
        # Tools other than setuptools are taken from the release date if possible.
        pins = want if date == since else [r for r in want if canonicalize_name(r.name) not in ("setuptools", "wheel")]
        err = uv(STATE + "/tools", pins, [], date) if pins else None
        while err is not None:
            lost = wheelless(err)
            rest = [r for r in pins if canonicalize_name(r.name) not in lost]
            if len(rest) == len(pins):
                break
            pins = rest
            err = uv(STATE + "/tools", pins, [], date) if pins else None
        if err is None and date != since:
            want = [Requirement(b) for b in base]
    if err is not None and uv(STATE + "/tools", base, [], since) is not None:
        print("no build tools could be installed; using those of the image")
    with open(STATE + "/order.json", "w") as h:
        json.dump(builds, h)


if __name__ == "__main__":
    with open(sys.argv[1]) as h:
        REQ = json.load(h)
    PY = REQ["python"]
    BEFORE = REQ["before"]
    TARGET = canonicalize_name(REQ["name"])
    glibc = {"2.7": 28, "3.6": 31}.get(PY, 36)
    PLATFORM = "%s-manylinux_2_%d" % (platform.machine().replace("arm64", "aarch64"), glibc)
    PLATS = ["manylinux_2_%d_%s" % (n, platform.machine()) for n in range(glibc, 4, -1)] + \
            ["manylinux%s_%s" % (n, platform.machine()) for n in ("2014", "2010", "1")] + ["linux_" + platform.machine()]
    ver = tuple(map(int, PY.split(".")))
    TAGS = set(cpython_tags(ver, ["cp27mu"] if PY == "2.7" else ["cp36m"] if PY == "3.6" else ["cp37m"] if PY == "3.7" else None, PLATS))
    TAGS |= set(compatible_tags(ver, "cp" + "".join(PY.split(".")), PLATS))
    try:
        main()
    except (OSError, ValueError, KeyError, zipfile.BadZipFile, tarfile.TarError, EOFError) as e:
        fail("%s: %s" % (type(e).__name__, str(e)[:300]))
