#!/usr/bin/env bash
# Spike 001 probe: query public Ubiquiti update metadata for UniFi Network 11.x.
#
# Usage: bash spikes/001-unifi-os/updates.sh   (no arguments)
#
# Read-only: no sudo, installs, accounts, or package downloads (deb availability
# is an HTTP HEAD). Prints parsed, sanitized [updates] fields only; never raw
# bodies. Context: run 49588798035 found UniFi OS Server 6.0.24 ships unifi
# 10.6.109-36013-1 (core 6.0.132). Whole probe is bounded to 45 seconds.
set -Eeuo pipefail
command -v python3 >/dev/null || { echo '[updates] python3 missing'; exit 2; }
cd "$(mktemp -d)"
exec timeout 45 python3 -I -u - <<'PY'
import gzip, json, re, urllib.error, urllib.parse, urllib.request
OK_HOSTS = ("ubnt.com", "ui.com")
MAX = 4 << 20
FW = "https://fw-update.ubnt.com/api/firmware?limit=5&sort=-version"
def flt(**kw): return "".join(f"&filter=eq~~{k}~~{v}" for k, v in kw.items())

def safe(v): return re.sub(r"[^A-Za-z0-9 .:+~=_/,()-]", "?", str(v))[:120] or "none"
def out(*kv): print("[updates]", " ".join(f"{k}={safe(v)}" for k, v in kv))
def host_ok(u):
    p = urllib.parse.urlsplit(u)
    return p.scheme == "https" and any(p.hostname == h or p.hostname.endswith("." + h) for h in OK_HOSTS)

class Redirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        if not host_ok(newurl): return None
        return urllib.request.Request(newurl, method=req.get_method())
opener = urllib.request.build_opener(Redirect)
def get(url, method="GET"):
    if not host_ok(url): return "bad-host", None
    req = urllib.request.Request(url, method=method, headers={"User-Agent": "spike-probe/1"})
    try:
        with opener.open(req, timeout=3) as r:
            if not host_ok(r.geturl()): return "redirect-offsite", None
            return r.status, (r.read(MAX) if method == "GET" else None)
    except urllib.error.HTTPError as e: return e.code, None
    except Exception as e: return type(e).__name__, None

def fw_feed(label, **kw):
    st, body = get(FW + flt(**kw))
    try: items = json.loads(body)["_embedded"]["firmware"] if body else []
    except Exception: items, st = [], f"{st}/unparsed"
    out(("feed", label), ("http", st), ("count", len(items)))
    for f in items[:2]:
        prod = f.get("product", "")
        if prod != kw.get("product"):  # identity must match the filter exactly
            out(("skip", "identity-mismatch"), ("product", prod)); continue
        href = (f.get("_links", {}).get("data", {}) or {}).get("href", "")
        hst = get(href, "HEAD")[0] if href else "no-link"
        out(("product", prod), ("version", f.get("version")), ("platform", f.get("platform")),
            ("channel", f.get("channel")), ("sha256", f.get("sha256_checksum") or "none"),
            ("artifact_head", hst), ("is_deb", href.endswith(".deb")), ("major11", str(f.get("version", "")).startswith(("v11", "11"))))

def dl_feed(slug):
    st, body = get(f"https://download.svc.ui.com/v1/downloads/products/slugs/{slug}")
    hits = []
    def walk(o):
        if isinstance(o, dict):
            if "version" in o: hits.append(o)
            for v in o.values(): walk(v)
        elif isinstance(o, list):
            for v in o: walk(v)
    try: walk(json.loads(body)) if body else None
    except Exception: st = f"{st}/unparsed"
    out(("feed", f"download.svc/{slug}"), ("http", st), ("versions", len(hits)))
    for h in hits[:4]:
        out(("name", h.get("name") or h.get("slug") or "?"), ("version", h.get("version")),
            ("platform", h.get("platform") or h.get("architecture") or "?"),
            ("channel", h.get("channel") or h.get("releaseChannel") or "?"),
            ("sha256", h.get("sha256") or h.get("sha256Checksum") or "none"))

def apt_feed():
    base = "https://dl.ui.com/unifi/debian/dists/stable/ubiquiti/binary-amd64/Packages"
    for url, gz in ((base + ".gz", True), (base, False)):
        st, body = get(url)
        if body:
            try: text = (gzip.decompress(body) if gz else body).decode("utf-8", "replace")
            except Exception: st, text = f"{st}/unparsed", ""
            pk = [dict(re.findall(r"^([A-Za-z0-9-]+): ?(.*)$", s, re.M)) for s in text.split("\n\n")]
            pk = [p for p in pk if p.get("Package") == "unifi"]
            out(("feed", "apt-stable" + (".gz" if gz else "")), ("http", st), ("unifi_entries", len(pk)))
            for p in pk[-3:]:
                deb = "https://dl.ui.com/unifi/debian/" + p.get("Filename", "")
                out(("package", "unifi(legacy-standalone)"), ("version", p.get("Version")),
                    ("arch", p.get("Architecture")), ("sha256", p.get("SHA256") or "none"),
                    ("deb_head", get(deb, "HEAD")[0] if p.get("Filename") else "no-filename"))
            return
        out(("feed", "apt-stable" + (".gz" if gz else "")), ("http", st))

out(("note", "Network version and OS version are independent; unifi-os-server=OS host bundling Network"))
fw_feed("fw/unifi-controller/debian/release", product="unifi-controller", platform="debian", channel="release")
fw_feed("fw/unifi-controller/all", product="unifi-controller")
fw_feed("fw/unifi/all", product="unifi")
fw_feed("fw/unifi-os-server/linux-x64/release", product="unifi-os-server", platform="linux-x64", channel="release")
for s in ("unifi-network-server", "unifi-os-server"): dl_feed(s)
apt_feed()
fw_feed("matter", product="unifi-matter-controller", platform="uos-deb13-amd64")
PY