"""Install pinned UniFi OS Server with UniFi Network 11.1.61 on a GitHub-hosted runner (#306).

Stdlib port of the sequence verified in run 49591737272 (spikes/001-unifi-os run.sh and
upgrade.sh at 438863d). Run as root via `sudo python3 -I` on a fresh ubuntu-24.04 hosted
runner; no secrets. Every artifact matches a pinned sha256 before anything executes.
Logs only sanitized '[uos]' fields: no HTTP bodies, tool output, or command lines.
"""
import hashlib
import json
import os
import re
import secrets
import shutil
import subprocess
import tempfile
import time
import urllib.parse
import urllib.request

# Official URL from Ubiquiti's download API; digest pinned from runs 49573029167 and 49573175557.
INSTALLER = ("https://fw-download.ubnt.com/data/unifi-os-server/"
             "e092-linux-x64-6.0.24-505c8a4f-4ea0-58f5-8d6b-51c934151388.24-x64",
             "521b5ba4c627ad8a67e847a7bc935927db98892c2f93188a8f88f803df1cbcd4")
BASELINE = "10.6.109-36013-1"  # Network bundled with UniFi OS Server 6.0.24
# (product, dpkg version, sha256) in dpkg -i order; Network 11.1.61 requires this exact Matter.
DEBS = (("unifi-matter-controller", "1.0.3", "e13e0ec75340a0bcb56b900c55663382411915c57a89449677a1e1eb11b19186"),
        ("unifi", "11.1.61-38169-1", "3f83b641128fac9f8ef7516ad2d42cb7d329a5b88ce7cba7689bb0fd733ba1c2"))
PLATFORM, CHANNEL, FW_API = "uos-deb13-amd64", "release", "https://fw-update.ubnt.com/api/firmware"
PREREQS = ("podman", "slirp4netns", "uidmap")
NS_ENV = ("PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
_HOST = re.compile(r"([A-Za-z0-9-]+\.)*(ubnt|ui)\.com")
_DEB_URL = re.compile(r"https://([A-Za-z0-9-]+\.)*(ubnt|ui)\.com/[A-Za-z0-9._~/+-]+\.deb")

class InstallError(RuntimeError):
    """Refused or failed install; the message is safe to print."""

def log(key, value=""):
    v = re.sub(r"[^A-Za-z0-9 .:+~=_()|/,<>;-]", "?", str(value))[:200] or "none"
    print(f"[uos] {key:<28} {v}", flush=True)

def guard(env):
    if env.get("GITHUB_ACTIONS") != "true" or env.get("RUNNER_ENVIRONMENT") != "github-hosted":
        raise InstallError("refusing: not a GitHub-hosted runner")

def ubnt_https(url):
    try:
        p = urllib.parse.urlsplit(url)
        return p.scheme == "https" and p.username is None and p.port is None and bool(_HOST.fullmatch(p.hostname or ""))
    except (ValueError, TypeError, AttributeError):
        return False

class _Redirects(urllib.request.HTTPRedirectHandler):
    max_redirections = 3

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        if not ubnt_https(newurl):
            raise InstallError("refusing: redirect off Ubiquiti https hosts")
        return super().redirect_request(req, fp, code, msg, headers, newurl)

def _open(url):
    if not ubnt_https(url):
        raise InstallError("refusing: not an https Ubiquiti URL")
    return urllib.request.build_opener(_Redirects).open(url, timeout=15)

def copy_verified(src, out, digest, limit, deadline):
    h, n = hashlib.sha256(), 0
    while chunk := src.read(1 << 20):
        n += len(chunk)
        if n > limit or time.monotonic() > deadline:
            raise InstallError("download exceeded its size or time budget")
        h.update(chunk)
        out.write(chunk)
    if h.hexdigest() != digest:
        raise InstallError("downloaded sha256 differs from the pin")
    return n

def fetch(url, dest, digest, limit, seconds):
    t = time.monotonic()
    with _open(url) as r, open(dest, "xb") as out:
        n = copy_verified(r, out, digest, limit, t + seconds)
    log(f"verified {os.path.basename(dest)}", f"{n} bytes|{time.monotonic() - t:.0f}s")

def pick_href(meta, product, version, digest):
    rows = ((meta or {}).get("_embedded") or {}).get("firmware") or []
    want = (product, PLATFORM, CHANNEL, "v" + version)
    hits = [f for f in rows if isinstance(f, dict)
            and (f.get("product"), f.get("platform"), f.get("channel"), f.get("version")) == want]
    if not hits:
        raise InstallError(f"{product} v{version} not in official {PLATFORM} {CHANNEL} metadata")
    if hits[0].get("sha256_checksum") != digest:
        raise InstallError(f"refusing: {product} metadata sha256 differs from the pin")
    href = ((hits[0].get("_links") or {}).get("data") or {}).get("href")
    if not isinstance(href, str) or not _DEB_URL.fullmatch(href):
        raise InstallError(f"refusing: {product} artifact URL is not an https Ubiquiti .deb")
    return href

def fetch_deb(product, version, digest, dest):
    q = urllib.parse.urlencode([("limit", 5), ("sort", "-version"), ("filter", f"eq~~product~~{product}"),
                                ("filter", f"eq~~platform~~{PLATFORM}"), ("filter", f"eq~~channel~~{CHANNEL}")])
    with _open(f"{FW_API}?{q}") as r:
        body = r.read(1 << 20)  # a truncated body fails json.loads
    fetch(pick_href(json.loads(body), product, version, digest), dest, digest, 700 << 20, 35)

def installed(status_text):
    """Package -> Version for fully installed stanzas of a dpkg status file."""
    out = {}
    for stanza in status_text.split("\n\n"):
        d = {k: v.strip() for k, _, v in (l.partition(":") for l in stanza.splitlines() if not l[:1].isspace())}
        if d.get("Status") == "install ok installed" and "Package" in d:
            out[d["Package"]] = d.get("Version", "")
    return out

def _read(path):
    with open(path, encoding="utf-8", errors="replace") as f:
        return f.read()

def find_init(proc="/proc"):
    """Host pid of a separate namespace's pid-1 systemd whose root has unifi-core installed."""
    host = os.readlink(f"{proc}/self/ns/mnt")
    for p in sorted(filter(str.isdigit, os.listdir(proc)), key=int):
        d = f"{proc}/{p}"
        try:
            if os.readlink(f"{d}/ns/mnt") == host or _read(f"{d}/comm").strip() != "systemd":
                continue
            if [l.split()[-1] for l in _read(f"{d}/status").splitlines() if l.startswith("NSpid:")] != ["1"]:
                continue
            if "unifi-core" in installed(_read(f"{d}/root/var/lib/dpkg/status")):
                return int(p)
        except OSError:
            continue
    return None

def ns_prefix(pid, own_user):
    # --root/--wd without arguments take the target's root and cwd, never host paths.
    flags = ["--user"] * own_user + ["--mount", "--pid", "--net", "--ipc", "--uts", "--root", "--wd"]
    return ["nsenter", f"--target={pid}", *flags, "--", "/usr/bin/env", "-i", *NS_ENV]

def run(args, seconds, capture_output=True, text=True, **kw):
    kw.setdefault("stdin", subprocess.DEVNULL)
    try:
        return subprocess.run(["timeout", "-k", "5", str(seconds), *args], cwd=kw.pop("cwd", "/"),
                              timeout=seconds + 15, capture_output=capture_output, text=text, **kw)
    except subprocess.TimeoutExpired:
        raise InstallError(f"{args[0]} exceeded {seconds}s") from None

def server_version(body):
    try:
        meta = json.loads(body).get("meta")
    except (ValueError, AttributeError):
        return None
    v = meta.get("server_version") if isinstance(meta, dict) else None
    return v if isinstance(v, str) else None

def network_ready(version):
    want = re.escape(DEBS[1][1].split("-")[0])
    return isinstance(version, str) and re.match(rf"{want}(?![0-9.])", version) is not None

def wait(seconds, probe, interval=2):
    end = time.monotonic() + seconds
    while not (value := probe()) and time.monotonic() < end:
        time.sleep(interval)
    return value

def metrics(t0):
    mem = {k: v.strip() for k, _, v in (l.partition(":") for l in _read("/proc/meminfo").splitlines())}
    log("metrics seconds|load1", f"{time.monotonic() - t0:.0f}|{os.getloadavg()[0]:.2f}")
    log("metrics mem avail|total", f"{mem.get('MemAvailable')}|{mem.get('MemTotal')}")
    log("metrics disk free GiB", f"{shutil.disk_usage('/').free / 2**30:.1f}")

def install():
    """Install UniFi OS Server and Network 11.1.61; return the namespace init's host pid."""
    guard(os.environ)
    if os.geteuid() != 0:
        raise InstallError("refusing: must run as root (sudo python3 -I)")
    t0 = time.monotonic()
    work = tempfile.mkdtemp(prefix="uos-", dir=os.environ.get("RUNNER_TEMP"))
    try:
        dl, debs = os.path.join(work, "dl"), [os.path.join(work, f"{p}.deb") for p, _, _ in DEBS]
        os.mkdir(dl)
        installer = os.path.join(dl, "uosserver-installer")
        fetch(INSTALLER[0], installer, INSTALLER[1], 2 << 30, 90)
        for (product, version, digest), path in zip(DEBS, debs):
            fetch_deb(product, version, digest, path)
        os.chmod(installer, 0o700)

        missing = [p for p in PREREQS if "ok installed" not in run(["dpkg-query", "-W", "-f=${Status}", p], 10).stdout]
        if missing and run(["apt-get", "install", "-y", "-qq", *missing], 60,
                           env={**os.environ, "DEBIAN_FRONTEND": "noninteractive"}).returncode:
            raise InstallError(f"apt-get install {' '.join(missing)} failed")
        log("apt installed", " ".join(missing) or "nothing missing")

        t = time.monotonic()
        with open(os.path.join(work, "installer.log"), "w") as out:
            rc = run(["./uosserver-installer", "--non-interactive"], 150, False, cwd=dl,
                     stdout=out, stderr=subprocess.STDOUT).returncode
        log("installer exit|seconds", f"{rc}|{time.monotonic() - t:.0f}")
        if rc or not (pid := wait(50, find_init, interval=5)):
            raise InstallError(f"installer exited {rc} or no UniFi OS namespace init with unifi-core found")
        own_user = os.readlink(f"/proc/{pid}/ns/user") != os.readlink("/proc/self/ns/user")
        pre = ns_prefix(pid, own_user)

        def ns(args, seconds=5, *a, **kw):
            return run([*pre, "timeout", "-k", "5", str(seconds), *args], seconds + 10, *a, **kw)

        def qver(pkg):
            return ns(["dpkg-query", "-W", "-f=${Version} ${db:Status-Abbrev}", pkg]).stdout.strip()

        def svc():
            out = ns(["systemctl", "show", "unifi", "-p", "ActiveState", "-p", "SubState", "-p", "NRestarts"]).stdout
            return " ".join(sorted(out.split()))

        base = qver("unifi")
        log("namespace pid|userns", f"{pid}|{'own' if own_user else 'host'}")
        log("baseline unifi|unifi-core", f"{base}|{qver('unifi-core')}")
        if base != f"{BASELINE} ii":
            raise InstallError(f"unexpected baseline Network {base}")

        cdebs = [f"/tmp/terrifi-{p}.deb" for p, _, _ in DEBS]
        for (product, _, digest), src, dst in zip(DEBS, debs, cdebs):
            with open(src, "rb") as f:
                ns(["tee", dst], 20, False, False, stdin=f, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            if ns(["sha256sum", dst], 10).stdout.split()[:1] != [digest]:
                raise InstallError(f"in-namespace sha256 of {product} differs from the pin")

        # Run 49591125430 raced the initial Java startup and stalled in stop-sigterm.
        t = time.monotonic()
        active = wait(60, lambda: "ActiveState=active" in svc().split())
        log("pre-stop service", f"{svc()} after {time.monotonic() - t:.0f}s")
        if not active or ns(["systemctl", "stop", "unifi"], 35).returncode:
            raise InstallError("unifi.service did not reach active or stop cleanly")

        t = time.monotonic()
        # confdef/confold only answer conffile prompts; dependency checks stay enforced.
        r = ns(["dpkg", "--force-confdef", "--force-confold", "-i", *cdebs], 90)
        errors = sum(l.startswith("dpkg: error") for l in (r.stdout + r.stderr).splitlines())
        log("dpkg -i exit|seconds|errors", f"{r.returncode}|{time.monotonic() - t:.0f}|{errors}")
        for product, version, _ in DEBS:
            log(f"package {product}", got := qver(product))
            if r.returncode or got != f"{version} ii":
                raise InstallError(f"{product} {version} not installed")

        def runtime():  # meta.up is absent on 11.x; server_version is the runtime signal.
            out = run(["nsenter", f"--target={pid}", "--net", "--", "curl", "-s", "--max-time", "2",
                       "http://127.0.0.1:8081/status"], 4).stdout
            return "ActiveState=active" in svc().split() and network_ready(server_version(out))

        t = time.monotonic()
        ready = wait(90, runtime)
        log("service|runtime :8081", f"{svc()}|{'ready' if ready else 'not ready'} after {time.monotonic() - t:.0f}s")
        if not ready:
            raise InstallError(f"Network {DEBS[1][1]} service or runtime not ready")
        log("RESULT", f"PASS Network {DEBS[1][1]} active and serving, namespace pid {pid}")
        return pid
    finally:
        shutil.rmtree(work, ignore_errors=True)
        metrics(t0)

# First-run API contract: https://github.com/oddparts/unifi-containers
# src/unifi_runtime/unifi/{ucore,ulp}.py
API = "https://127.0.0.1:11443"


def request(path, *, pid=None, payload=None, key=None):
    # The console's identity service listens only inside its network namespace.
    prefix = ["nsenter", "--target", str(pid), "--net", "--"] if pid else []
    base = "http://127.0.0.1:9080" if pid else API
    args = ["curl", "-q", "-ksS", "--noproxy", "*", "--max-time", "95" if payload else "6",
            "-w", "\n%{http_code}", base + path]
    stdin = ""
    if payload:
        args += ["--json", "@-"]
        stdin = json.dumps(payload)
    elif key:
        args += ["-H", "@-"]
        stdin = f"X-API-Key: {key}\n"
    result = subprocess.run(prefix + args, input=stdin, capture_output=True, text=True, timeout=100)
    raw, _, status = result.stdout.rpartition("\n")
    if result.returncode or not status.startswith("2"):
        return status, {}
    try:
        body = json.loads(raw)
    except ValueError:  # nginx can return a 200 HTML shell during startup
        return status, {}
    return status, body if isinstance(body, dict) else {}


def wait_api(label, path, accept, **kwargs):
    deadline = time.monotonic() + 150
    while time.monotonic() < deadline:
        status, body = request(path, **kwargs)
        if accept(body):
            print(f"[uos] {label} ready")
            return body
        time.sleep(4)
    raise RuntimeError(f"{label} not ready (last HTTP {status})")


def ready(body):
    return body.get("meta", {}).get("rc") == "ok" and any(
        site.get("name") == "default" for site in body.get("data", [])
    )


def environment(key):
    if not isinstance(key, str) or not re.fullmatch(r"[A-Za-z0-9_-]{32,128}", key):
        raise ValueError("invalid console API key")
    return f"UNIFI_API={API}\nUNIFI_API_KEY={key}\n"


def setup(pid):
    system = wait_api("console", "/api/system", lambda b: "isSetup" in b or "hardware" in b)
    if system.get("isSetup"):
        raise RuntimeError("expected a fresh console")
    # A client timeout need not mean setup failed. Check for the owner instead
    # of replaying the mutation while the console finishes provisioning.
    status, _ = request("/api/setup", payload={
        "name": "Terrifi", "username": "terrifi", "password": secrets.token_urlsafe(24) + "A1!",
        "country": 840, "timezone": "UTC", "updateFirmware": False, "sendDiagnostics": False,
    })
    print(f"[uos] owner setup HTTP {status}")
    info = wait_api("owner", "/api/v2/info", lambda b: (b.get("data", {}).get("owner") or {}).get("unique_id"), pid=pid)
    owner = info["data"]["owner"]["unique_id"]
    if not re.fullmatch(r"[a-zA-Z0-9_-]+", owner):
        raise ValueError("invalid owner id")
    status, response = request(f"/api/v2/user/{owner}/keys", pid=pid, payload={"name": "terrifi-ci"})
    print(f"[uos] create job key HTTP {status}")
    key = response.get("data", {}).get("full_api_key")
    env = environment(key)
    print(f"::add-mask::{key}", flush=True)
    wait_api("authenticated default site", "/proxy/network/api/self/sites", ready, key=key)
    return env

if __name__ == "__main__":
    guard(os.environ)
    output = os.environ.pop("GITHUB_OUTPUT")
    values = setup(install())
    with open(output, "a", encoding="utf-8") as stream:
        stream.write(values)
