"""Resolves and downloads crates. Runs with network access in whichver's own
Rust image, so it must not build anything: Cargo only resolves here, and crates
are unpacked for a later step without network.

Cargo cannot resolve as of a date, but the registry index has the publishing
date of every version. So Cargo talks to a small registry in this process that
shows only what existed back then.
"""
import hashlib, http.server, io, json, os, re, shutil, subprocess, sys, tarfile, threading, time, tomllib
import urllib.error, urllib.request

REQ = json.load(open("/work/build/request.json"))
CACHE = "/cache"
NAME = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_-]{0,63}")
VERSION = re.compile(r"[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*")
MODE = {}


def download(url):
    for tries in range(1, 4):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "whichver"}), timeout=60) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            if e.code in (403, 404, 410):
                return None
            err = e
        except OSError as e:
            err = e
        time.sleep(tries)
    raise err


def store(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = f"{path}.{os.getpid()}.{threading.get_ident()}.{time.time_ns()}"
    with open(tmp, "wb") as f:
        f.write(data)
    os.replace(tmp, path)


def index(name):
    low = name.lower()
    path = f"{CACHE}/index/{low}"
    try:
        if time.time() - os.stat(path).st_mtime < 3600:
            return open(path, "rb").read()
    except OSError:
        pass
    where = {1: f"1/{low}", 2: f"2/{low}", 3: f"3/{low[0]}/{low}"}.get(len(low), f"{low[:2]}/{low[2:4]}/{low}")
    data = download("https://index.crates.io/" + where) or b""
    store(path, data)
    return data


def versions(name):
    """The index lines that Cargo gets to see."""
    out = []
    for line in index(name).splitlines():
        try:
            v = json.loads(line)
        except ValueError:
            continue
        if name.lower() == REQ["name"].lower():
            if v["vers"] != REQ["version"]:
                continue
            v["yanked"] = False
        else:
            if MODE["before"] and v.get("pubtime", "") > MODE["before"]:
                continue
            if MODE["yanked"]:
                v["yanked"] = False
        out.append(json.dumps(v))
    return "\n".join(out).encode()


def crate(name, version):
    if not NAME.fullmatch(name) or not VERSION.fullmatch(version):
        raise ValueError("bad crate name or version")
    path = f"{CACHE}/crates/{name}-{version}.crate"
    try:
        return open(path, "rb").read()
    except OSError:
        pass
    data = download(f"https://static.crates.io/crates/{name}/{name}-{version}.crate")
    if data is not None:
        store(path, data)
    return data


class Registry(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_GET(self):
        parts = self.path.strip("/").split("/")
        try:
            if parts == ["config.json"]:
                data = json.dumps({"dl": URL + "dl/{crate}/{version}"}).encode()
            elif parts[0] == "dl" and len(parts) == 3:
                data = crate(parts[1], parts[2])
            elif NAME.fullmatch(parts[-1]):
                data = versions(parts[-1])
            else:
                data = None
            code = 200 if data else 404
        except Exception as e:
            data, code = str(e).encode(), 502
        data = data or b""
        self.send_response(code)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *a):
        pass


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Registry)
URL = f"http://127.0.0.1:{server.server_port}/"
threading.Thread(target=server.serve_forever, daemon=True).start()

ENV = {k: v for k, v in os.environ.items() if not k.lower().endswith("_proxy")}


def cargo(*args):
    home = "/tmp/cargo"
    os.makedirs(home, exist_ok=True)
    with open(home + "/config.toml", "w") as f:
        f.write(f'[source.crates-io]\nreplace-with = "w"\n[source.w]\nregistry = "sparse+{URL}"\n'
                '[resolver]\nincompatible-rust-versions = "fallback"\n')
    return subprocess.run(["/usr/local/cargo/bin/cargo", *args], cwd="/work/project", capture_output=True, text=True,
                          env={**ENV, "CARGO_HOME": home, "CARGO_TERM_COLOR": "never"})


# Dates in the past can make a set impossible: then crates yanked since are let
# in, as an old lock file would, and as a last resort anything new.
failure = None
for mode in [dict(before=REQ["before"], yanked=False), dict(before=REQ["before"], yanked=True), dict(before="", yanked=False)]:
    MODE.update(mode)
    shutil.rmtree("/tmp/cargo", ignore_errors=True)
    r = cargo("generate-lockfile")
    if r.returncode == 0:
        if REQ["before"] and not mode["before"]:
            print("note: dependencies are not limited to the release date", file=sys.stderr)
        break
    failure = failure or r.stderr
else:
    sys.stderr.write(failure)
    sys.exit(1)

host = f"{REQ['cpu']}-unknown-linux-gnu"
r = cargo("metadata", "--locked", "--format-version=1", "--filter-platform", host)
if r.returncode:
    sys.stderr.write(r.stderr)
    sys.exit(1)
needed = {(n["id"]) for n in json.loads(r.stdout)["resolve"]["nodes"]}
needed = {(p["name"], p["version"]) for p in json.loads(r.stdout)["packages"] if p["id"] in needed}

# Like `cargo vendor`, but crates for other systems keep only their manifest.
lock = tomllib.load(open("/work/project/Cargo.lock", "rb"))
for p in lock["package"]:
    if "source" not in p:
        continue
    if "checksum" not in p:  # the format for Rust before 1.41
        p["checksum"] = lock["metadata"][f"checksum {p['name']} {p['version']} ({p['source']})"]
    name, version = p["name"], p["version"]
    data = crate(name, version)
    if data is None or hashlib.sha256(data).hexdigest() != p["checksum"]:
        sys.exit(f"error: {name} {version} cannot be downloaded, or has the wrong checksum")
    top = f"{name}-{version}"
    dest = f"/work/vendor/{top}"
    os.makedirs(dest, exist_ok=True)
    with tarfile.open(fileobj=io.BytesIO(data)) as t:
        members = [m for m in t if m.isfile() and m.name.startswith(top + "/")]
        if (name, version) not in needed:
            members = [m for m in members if m.name == top + "/Cargo.toml"]
        for m in members:
            m.name = m.name[len(top) + 1:]
            t.extract(m, dest, filter="data")
    if (name, version) not in needed:
        # Targets the manifest names must exist.
        toml = tomllib.load(open(dest + "/Cargo.toml", "rb"))
        files = [toml.get("lib", {}).get("path", "src/lib.rs"), toml.get("package", {}).get("build")]
        for f in files:
            if isinstance(f, str):
                f = os.path.realpath(os.path.join(dest, f))
                if f.startswith(dest + "/"):
                    os.makedirs(os.path.dirname(f), exist_ok=True)
                    open(f, "a").close()
    with open(dest + "/.cargo-checksum.json", "w") as f:
        json.dump({"files": {}, "package": p["checksum"]}, f)
