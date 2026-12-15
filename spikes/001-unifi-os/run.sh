#!/usr/bin/env bash
# Spike 001: install the pinned official UniFi OS Server on a fresh GitHub-hosted
# ubuntu-24.04 runner and report which UniFi Network package version it holds.
#
# Usage: bash spikes/001-unifi-os/run.sh   (no arguments; CI only, uses sudo)
#
# Evidence does not depend on `podman ps`: the host's root reads dpkg status
# through /proc/<pid>/root of the running UniFi OS namespace, and from image
# layers on disk. Prints parsed fields only: no raw HTTP bodies, logs, process
# command lines, or credentials. Read-only after the install.
set -Eeuo pipefail

# Official URL from Ubiquiti's download API. The API publishes no checksum, so
# the digest is trust-on-first-use from runs 49573029167 and 49573175557.
UOS_VERSION="6.0.24"
UOS_URL="https://fw-download.ubnt.com/data/unifi-os-server/e092-linux-x64-6.0.24-505c8a4f-4ea0-58f5-8d6b-51c934151388.24-x64"
UOS_SHA256="521b5ba4c627ad8a67e847a7bc935927db98892c2f93188a8f88f803df1cbcd4"
UOS_API_URL="https://download.svc.ui.com/v1/downloads/products/slugs/unifi-os-server"
INSTALL_TIMEOUT=150 # seconds
POST_BUDGET=50      # seconds for all post-install evidence

[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]] || exit 2
WORK="$(mktemp -d "${RUNNER_TEMP:?}/spike-001.XXXXXXXX")"
SUMMARY="${GITHUB_STEP_SUMMARY:-/dev/null}"

safe() { tr -c '[:alnum:] .:+~=_()|/,-' '?' | cut -c1-200; }
kv() {
  local v; v="$(printf '%s' "${2:-}" | safe)"; v="${v:-none}"
  printf '[spike] %-28s %s\n' "$1" "$v"
  printf '| %s | `%s` |\n' "$1" "${v//|/\\|}" >>"$SUMMARY"
}
end() { printf '[spike] RESULT: %s\n' "$1"; printf '\n**RESULT: %s**\n' "$1" >>"$SUMMARY"; exit "$2"; }
get() { curl --fail --silent --show-error --proto '=https' --max-redirs 0 --connect-timeout 10 "$@"; }

# Runs as root on the host. Reads /proc and dpkg status files only, prints
# key=value lines. Matches exact package names "unifi" and "unifi-core".
read -r -d '' PROBE <<'PY' || true
import glob, os, pwd

def pkgs(path):
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            text = f.read()
    except OSError:
        return None
    out = {}
    for stanza in text.split("\n\n"):
        d = {}
        for line in stanza.splitlines():
            k, sep, v = line.partition(":")
            if sep and not line[:1].isspace():
                d[k] = v.strip()
        name = d.get("Package")
        if name in ("unifi", "unifi-core"):
            v, s = d.get("Version", "?"), d.get("Status", "?")
            out[name] = v if s == "install ok installed" else f"{v} ({s})"
    return out

host = os.readlink("/proc/self/ns/mnt")
spaces = {}
for p in filter(str.isdigit, os.listdir("/proc")):
    try:
        mnt = os.readlink(f"/proc/{p}/ns/mnt")
        with open(f"/proc/{p}/comm") as f:
            comm = f.read().strip()
    except OSError:
        continue
    if mnt != host:
        spaces.setdefault(mnt, []).append((int(p), comm))

best = None
for procs in spaces.values():
    procs.sort()
    for pid, _ in procs:
        found = pkgs(f"/proc/{pid}/root/var/lib/dpkg/status")
        if found is not None:
            break
    if found and "unifi-core" in found:
        score = ("unifi" in found, any(c == "unifi-core" for _, c in procs), len(procs))
        if best is None or score > best[0]:
            best = (score, pid, procs, found)

print(f"ns_other_mount_namespaces={len(spaces)}")
if best:
    _, pid, procs, found = best
    comms = sorted({c for _, c in procs})
    lists = glob.glob(f"/proc/{pid}/root/var/lib/apt/lists/*_Packages")
    print(f"ns_pid={pid}")
    print(f"ns_lowest_comm={procs[0][1]}")
    print(f"ns_process_count={len(procs)}")
    print(f"ns_comms={' '.join(comms[:30])}")
    print(f"ns_unifi={found.get('unifi', '')}")
    print(f"ns_unifi_core={found.get('unifi-core', '')}")
    print(f"ns_apt_lists={len(lists)} " + " ".join(sorted({os.path.basename(l).split('_')[0] for l in lists})))

roots = ["/var/lib/containers/storage"]
try:
    roots.append(os.path.join(pwd.getpwnam("uosserver").pw_dir, ".local/share/containers/storage"))
except KeyError:
    pass
files = [f for r in roots for f in glob.glob(f"{r}/overlay/*/diff/var/lib/dpkg/status")]
seen = {"unifi": set(), "unifi-core": set()}
for f in files:
    for k, v in (pkgs(f) or {}).items():
        seen[k].add(v)
print(f"disk_status_files={len(files)}")
print(f"disk_unifi={' '.join(sorted(seen['unifi']))}")
print(f"disk_unifi_distinct={len(seen['unifi'])}")
print(f"disk_unifi_core={' '.join(sorted(seen['unifi-core']))}")
PY

# Prints "http=<code> up=<up> server_version=<v>" from a Network status URL.
net_status() {
  local out code body
  out="$("$@" 2>/dev/null)" || true
  code="${out##*$'\n'}"; body="${out%$'\n'*}"
  printf 'http=%s %s' "${code:-none}" \
    "$(jq -er '.meta | objects | "up=\(if has("up") then .up else "?" end) server_version=\(.server_version // "?")"' <<<"$body" 2>/dev/null || echo 'no-status-json')"
}

printf '\n### Spike 001\n\n| item | value |\n|---|---|\n' >>"$SUMMARY"
mkdir -p "$WORK/dl"; chmod -R 0700 "$WORK"

# --- Vendor API: latest official Linux x64 versions (parsed fields only) -----
if get --max-time 20 -o "$WORK/api.json" "$UOS_API_URL"; then
  kv "vendor latest linux-x64" "$(jq -r '[.downloads[]? | select((.file_url // "") | test("linux-x64")) | .version | strings] | unique | .[]' "$WORK/api.json" 2>/dev/null | sort -rV | head -3 | paste -sd' ' -)"
  kv "vendor version of pinned url" "$(jq -r --arg u "$UOS_URL" '[.downloads[]? | select(.file_url == $u) | .version] | first // "not listed"' "$WORK/api.json" 2>/dev/null)"
else
  kv "vendor api" "fetch failed"
fi

# --- Download, verify, install -----------------------------------------------
INSTALLER="$WORK/dl/uosserver-installer"
get --max-time 90 -o "$INSTALLER" "$UOS_URL" || end "NOT RUN: installer download failed" 1
sha="$(sha256sum "$INSTALLER" | cut -d' ' -f1)"
kv "installer pinned version" "$UOS_VERSION"
kv "installer sha256" "$sha"
[[ "$sha" == "$UOS_SHA256" ]] || end "NOT RUN: installer sha256 does not match the pin" 1
chmod 0700 "$INSTALLER"

missing=()
for p in podman slirp4netns uidmap; do
  dpkg-query -W -f='${Status}' "$p" 2>/dev/null | grep -q 'ok installed' || missing+=("$p")
done
if ((${#missing[@]})); then
  sudo DEBIAN_FRONTEND=noninteractive timeout 60 apt-get install -y -qq "${missing[@]}" >"$WORK/apt.log" 2>&1 \
    || end "NOT RUN: apt install ${missing[*]} failed" 1
fi
kv "apt installed" "${missing[*]:-nothing missing}"

start=$SECONDS rc=0
(cd "$WORK/dl" && sudo timeout "$INSTALL_TIMEOUT" ./uosserver-installer --non-interactive) \
  </dev/null >"$WORK/installer.log" 2>&1 || rc=$?
kv "installer exit|seconds" "$rc|$((SECONDS - start))"
kv "uosserver.service" "$(systemctl is-active uosserver.service 2>/dev/null || true)"

# --- Post-install evidence (bounded by POST_BUDGET) ----------------------------
post_start=$SECONDS
deadline=$((SECONDS + POST_BUDGET))
# Same login shell and container name as testing/hardware/unifi-os-server/logs.sh.
kv "login podman unifi" "$(cd / && sudo timeout 6 su -s /bin/bash -l uosserver -c 'podman exec uosserver dpkg-query -W unifi' 2>/dev/null | awk '$1=="unifi" {print $2}')"
probe=""
while :; do
  probe="$(cd / && sudo timeout 8 python3 -I -c "$PROBE" 2>/dev/null)" || true
  grep -q '^ns_unifi=.' <<<"$probe" && break
  ((SECONDS + 5 + 8 + 16 < deadline)) || break  # keep ~16s for the checks below
  sleep 5
done
declare -A P=()
while IFS='=' read -r k v; do [[ -n "$k" ]] && P[$k]="$v"; done <<<"$probe"
kv "probe seconds after install" "$((SECONDS - post_start))"
for k in ns_other_mount_namespaces ns_pid ns_lowest_comm ns_process_count ns_comms ns_unifi ns_unifi_core ns_apt_lists \
  disk_status_files disk_unifi disk_unifi_core; do
  kv "$k" "${P[$k]:-}"
done

pid="${P[ns_pid]:-}"
if [[ ${TRY_UPGRADE:-false} == true ]]; then
  [[ $rc == 0 && $pid =~ ^[0-9]+$ && ${P[ns_unifi]:-} == 10.6.109-36013-1 ]] || end "FAIL: unexpected baseline" 1
  exec timeout 175 bash spikes/001-unifi-os/upgrade.sh "$pid"
fi
if [[ -n "$pid" ]]; then
  # Read-only: the package cache is built in memory, nothing is fetched.
  kv "ns apt-cache policy unifi" "$(sudo timeout 6 nsenter --target "$pid" --mount --root -- \
    apt-cache -o Dir::Cache::pkgcache= -o Dir::Cache::srcpkgcache= policy unifi 2>/dev/null \
    | awk '$1 == "Installed:" || $1 == "Candidate:" { printf "%s %s ", $1, $2 }')"
  kv "ns runtime :8443/status" "$(net_status sudo timeout 5 nsenter --target "$pid" --net -- \
    curl -sk --max-time 4 -w '\n%{http_code}' https://127.0.0.1:8443/status)"
fi
kv "host runtime :11443 network" "$(net_status curl -sk --max-time 4 -w '\n%{http_code}' https://127.0.0.1:11443/proxy/network/status)"

# --- Result: a package version, not a claim that Network is up ---------------
ver='^[0-9][^ ]*$'
if [[ "${P[ns_unifi]:-}" =~ $ver ]]; then
  end "PASS: Network package ${P[ns_unifi]} (unifi-core ${P[ns_unifi_core]:-unknown}) in the running UniFi OS namespace; installer exit $rc; readiness not required" 0
elif [[ "${P[disk_unifi_distinct]:-0}" == 1 && "${P[disk_unifi]}" =~ $ver ]]; then
  end "PASS: Network package ${P[disk_unifi]} in on-disk image layers only (no running namespace found); installer exit $rc" 0
fi
end "FAIL: Network package version unknown (installer exit $rc)" 1