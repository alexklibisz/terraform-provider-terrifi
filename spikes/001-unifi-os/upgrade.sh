#!/usr/bin/env bash
# Spike 001 trial: upgrade UniFi Network inside the running UniFi OS Server
# namespace to one pinned official 11.x .deb, then check package, service, and
# runtime separately.
#
# Usage: bash spikes/001-unifi-os/upgrade.sh <pid>
#   <pid>: host pid of the UOS container init (systemd), as found by run.sh.
# CI only (GitHub-hosted runner, sudo). Exit 0 = Network 11.1.61 answered
# /status with up=true; 1 = trial ran and failed; 2 = refused or not run.
#
# The .deb is accepted only if the official metadata lists the exact product,
# platform, channel, and version, the URL is an https Ubiquiti .deb, and the
# digest equals the pin observed in run 49589439045. Install is plain dpkg -i
# (no apt, no forced dependencies). Prints parsed, sanitized [upgrade] fields
# only: no logs, HTTP bodies, or credentials. Bounded to about 160 seconds.
set -Eeuo pipefail

TARGET="11.1.61-38169-1" # dpkg version; the API lists it as v$TARGET
EXPECT_START="10.6.109-36013-1"
CHANNEL="release"
declare -A PIN=([uos-deb13-amd64]=3f83b641128fac9f8ef7516ad2d42cb7d329a5b88ce7cba7689bb0fd733ba1c2)
FW_API="https://fw-update.ubnt.com/api/firmware"
BUDGET=155 POLL=55 DPKG_TIMEOUT=90 # seconds
CDEB="/tmp/unifi_${TARGET}_amd64.deb" # path inside the container

SUMMARY="${GITHUB_STEP_SUMMARY:-/dev/null}"
safe() { tr -c '[:alnum:] .:+~=_()|/,<>;-' '?' | cut -c1-200; }
kv() {
  local v; v="$(printf '%s' "${2:-}" | safe)"; v="${v:-none}"
  printf '[upgrade] %-26s %s\n' "$1" "$v"
  printf '| upgrade: %s | `%s` |\n' "$1" "${v//|/\\|}" >>"$SUMMARY"
}
end() {
  kv "total seconds" "$((SECONDS - t0))"
  printf '[upgrade] RESULT: %s\n' "$1"; printf '| upgrade: RESULT | **%s** |\n' "$1" >>"$SUMMARY"; exit "$2"
}
t0=$SECONDS

[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]] || end "NOT RUN: not a GitHub-hosted runner" 2
pid="${1:-}"
[[ $pid =~ ^[1-9][0-9]{0,9}$ ]] || end "NOT RUN: usage: upgrade.sh <pid>" 2
for c in curl jq dpkg dpkg-deb nsenter sha256sum; do command -v "$c" >/dev/null || end "NOT RUN: $c missing" 2; done
WORK="$(mktemp -d "${RUNNER_TEMP:?}/spike-001-upgrade.XXXXXXXX")"; chmod 0700 "$WORK"
DEB="$WORK/unifi.deb"

# --- Confirm pid is the init of a separate UniFi OS namespace -----------------
rd() { sudo timeout 3 cat "/proc/$pid/$1" 2>/dev/null || true; }
ns_mnt="$(sudo readlink "/proc/$pid/ns/mnt" 2>/dev/null || true)"
comm="$(rd comm)"
nspid="$(rd status | awk '$1 == "NSpid:" { print $NF }')"
NSF=(--mount --pid --net --ipc --uts)
userns=host
if [[ "$(sudo readlink "/proc/$pid/ns/user" 2>/dev/null || true)" != "$(readlink /proc/self/ns/user)" ]]; then
  NSF=(--user "${NSF[@]}"); userns=own # nsenter then runs as uid/gid 0 of that namespace
fi
kv "target comm|nspid|userns" "$comm|$nspid|$userns"
[[ -n $ns_mnt && $ns_mnt != "$(readlink /proc/self/ns/mnt)" && $nspid == 1 && $comm == systemd ]] \
  || end "NOT RUN: pid $pid is not systemd init of a separate namespace" 2

# Run a command in all target namespaces with the target root, cwd /, clean env.
# --wd without an argument takes the target's cwd, never a host directory.
ns() {
  (cd / && sudo nsenter --target "$pid" "${NSF[@]}" --root --wd -- \
    /usr/bin/env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin HOME=/root LC_ALL=C DEBIAN_FRONTEND=noninteractive \
    /bin/sh -c 'cd / && exec "$@"' ns-sh "$@")
}
qver() { ns timeout 5 dpkg-query -W -f='${Version} ${db:Status-Abbrev}' "$1" 2>/dev/null || true; }
svc() { ns timeout 5 systemctl show unifi -p ActiveState -p SubState -p NRestarts 2>/dev/null | sort | paste -sd' ' - || true; }
start="$(qver unifi)" core="$(qver unifi-core)"
sys="$(ns timeout 5 systemctl is-system-running 2>/dev/null || true)"
kv "before unifi" "$start (expected $EXPECT_START)"
kv "before unifi-core" "$core"
kv "before systemd|unifi.service" "$sys|$(svc)"
[[ $core == *" ii"* && $start == *" ii"* ]] || end "NOT RUN: unifi/unifi-core not installed in namespace" 2
[[ $sys == running || $sys == degraded || $sys == starting ]] || end "NOT RUN: namespace systemd is '$sys'" 2
dpkg --compare-versions "${start%% *}" lt "$TARGET" || end "NOT RUN: unifi ${start%% *} is not older than $TARGET" 2

# --- Platform from the container's Debian major --------------------------------
debv="$(rd root/etc/debian_version | head -c 32)"
arch="$(ns timeout 5 dpkg --print-architecture 2>/dev/null || true)"
kv "container debian|arch" "$debv|$arch"
major="${debv%%.*}"
[[ $major =~ ^[0-9]{1,3}$ && $arch == amd64 ]] || end "NOT RUN: unrecognized Debian version or arch" 2
platform="uos-deb${major}-amd64"

# --- Official metadata: exact product/platform/channel/version ----------------
[[ $platform == uos-deb13-amd64 ]] || end "NOT RUN: unknown platform" 2
stage() {
  local product=$1 TARGET=$2 digest=$3 CDEB=$4
url="$FW_API?limit=5&sort=-version&filter=eq~~product~~$product&filter=eq~~platform~~$platform&filter=eq~~channel~~$CHANNEL"
code="$(curl -sS --proto '=https' --max-redirs 0 --connect-timeout 5 --max-time 10 --max-filesize 1048576 \
  -o "$WORK/meta.json" -w '%{http_code}' "$url" 2>/dev/null || true)"
IFS=$'\t' read -r n msha href < <(jq -r --arg product "$product" --arg p "$platform" --arg c "$CHANNEL" --arg v "v$TARGET" '
  [._embedded.firmware[]? | select(.product == $product and .platform == $p and .channel == $c and .version == $v)]
  | [length, (.[0].sha256_checksum // "-"), (.[0]._links.data.href // "-")] | @tsv' "$WORK/meta.json" 2>/dev/null || echo $'0\t-\t-')
kv "metadata http|matches" "${code:-none}|$n ($platform $CHANNEL v$TARGET)"
[[ $n =~ ^[1-9] ]] || end "NOT RUN: $product v$TARGET unavailable for $platform in official metadata" 2
kv "metadata sha256" "$msha"

[[ $msha == "$digest" ]] || end "REFUSED: metadata sha256 differs from the pin" 2
url_re='^https://([A-Za-z0-9-]+\.)*(ubnt|ui)\.com/[A-Za-z0-9._~/+-]+\.deb$'
[[ $href =~ $url_re ]] || end "REFUSED: artifact URL is not an https Ubiquiti .deb" 2
h="${href#https://}"; kv "artifact host" "${h%%/*}"

# --- Download and verify on the host --------------------------------------------
t=$SECONDS
dl="$(curl -sS --fail --proto '=https' --proto-redir '=https' --max-redirs 3 --connect-timeout 5 --max-time 35 \
  --max-filesize 734003200 -o "$DEB" -w '%{http_code} %{size_download} %{url_effective}' "$href" 2>/dev/null || true)"
read -r dcode dsize eff <<<"$dl"
eh="${eff#https://}"; eh="${eh%%[/?#]*}"
kv "download http|bytes|seconds" "${dcode:-none}|${dsize:-0}|$((SECONDS - t))"
[[ ${dcode:-} == 200 ]] || end "NOT RUN: download failed" 2
[[ $eh =~ ^([A-Za-z0-9-]+\.)*(ubnt|ui)\.com$ ]] || end "REFUSED: download redirected off Ubiquiti hosts" 2
[[ "$(sha256sum "$DEB" | cut -d' ' -f1)" == "$digest" ]] || end "REFUSED: downloaded sha256 differs from the pin" 2

fld() { dpkg-deb -f "$DEB" "$1" 2>/dev/null | tr '\n' ' ' | sed 's/ *$//' || true; }
dpkg_pkg="$(fld Package)" dpkg_ver="$(fld Version)" dpkg_arch="$(fld Architecture)"
deps="$(fld Pre-Depends), $(fld Depends)"
kv "deb package|version|arch" "$dpkg_pkg|$dpkg_ver|$dpkg_arch"
kv "deb depends" "${deps#, }"
[[ $dpkg_pkg == "$product" && $dpkg_ver == "$TARGET" && ($dpkg_arch == amd64 || $dpkg_arch == all) ]] \
  || end "REFUSED: deb control fields do not match $product $TARGET amd64" 2

# --- Copy into the container via stdin and install ------------------------------
ns timeout 20 /bin/sh -c 'umask 077; rm -f "$1" && cat >"$1"' ns-cp "$CDEB" <"$DEB" || end "FAIL: copy into namespace failed" 1
[[ "$(ns timeout 10 sha256sum "$CDEB" 2>/dev/null | cut -d' ' -f1)" == "$digest" ]] \
  || end "FAIL: in-namespace sha256 differs from the pin" 1
}
# Official digest from run 49590981742; Network requires this exact version.
matter=/tmp/terrifi-matter.deb
stage unifi-matter-controller 1.0.3 e13e0ec75340a0bcb56b900c55663382411915c57a89449677a1e1eb11b19186 "$matter"
stage unifi "$TARGET" "${PIN[$platform]}" "$CDEB"
# Run 49591125430 raced the initial Java startup and stalled in stop-sigterm.
t=$SECONDS
while [[ $(svc) == *ActiveState=activating* ]] && ((SECONDS - t < 40)); do sleep 2; done
kv "pre-stop service" "$(svc)"
ns timeout 35 systemctl stop unifi >/dev/null 2>&1 || end "FAIL: clean stop timed out: $(svc)" 1
kv "clean stop incl startup" "$((SECONDS - t)) seconds"
t=$SECONDS rc=0
# confdef/confold only answer conffile prompts; dependency checks stay enforced.
ns timeout -k 5 "$DPKG_TIMEOUT" dpkg --force-confdef --force-confold -i "$matter" "$CDEB" </dev/null >"$WORK/dpkg.out" 2>&1 || rc=$?
g() { grep -oE "$1" "$WORK/dpkg.out" | sort -u | paste -sd';' - || true; }
kv "dpkg -i exit|seconds" "$rc|$((SECONDS - t))$( ((rc == 124 || rc == 137)) && echo ' (timeout)')"
kv "dpkg dependency problems" "$(g '(pre-)?depends on [a-z0-9][a-z0-9+.-]*( \([<>=]+ [^)]*\))?|Package [a-z0-9+.-]+ is not installed|Version of [a-z0-9+.-]+ on system is [^ ]+')"
kv "dpkg script errors" "$(g '(pre|post)-(installation|removal) script subprocess (returned error exit status|was killed by signal) [0-9A-Za-z ]+')"
kv "dpkg error lines" "$(grep -c '^dpkg: error' "$WORK/dpkg.out" || true)"

# --- Package vs service vs runtime -------------------------------------------------
t=$SECONDS pend=$((SECONDS + POLL)); ((pend > t0 + BUDGET)) && pend=$((t0 + BUDGET))
st() { # port scheme -> "up=.. server_version=.." or a reason
  local b; b="$(cd / && sudo timeout 4 nsenter --target "$pid" --net -- curl -sk --max-time 2 "$2://127.0.0.1:$1/status" 2>/dev/null || true)"
  [[ -n $b ]] || { echo no-response; return; }
  jq -er '.meta | objects | "up=\(.up) server_version=\(.server_version // "?")"' <<<"$b" 2>/dev/null || echo no-status-json
}
up_re='^up=true server_version=11\.1\.61([^0-9]|$)'
rt="not polled" up=""
while ((rc == 0 && SECONDS < pend)); do
  a="$(st 8443 https)"; b="$(st 8081 http)"; rt="8443 $a; 8081 $b"
  [[ $a =~ $up_re || $b =~ $up_re ]] && { up=1; break; }
  sleep 2
done
pkg="$(qver unifi)" service="$(svc)"
kv "after package unifi" "$pkg"
kv "after unifi-core" "$(qver unifi-core)"
kv "after service unifi" "$service"
kv "after runtime /status" "$rt (after $((SECONDS - t))s)"
pk=no; [[ $pkg == "$TARGET ii"* ]] && pk=yes
sv=no; [[ $service == *ActiveState=active* ]] && sv=yes
[[ -n $up && $pk == yes && $rc == 0 ]] && end "PASS: package $TARGET installed, unifi.service active=$sv, Network 11.1.61 up=true" 0
end "FAIL: package installed=$pk, service active=$sv, runtime not up 11.1.61 (dpkg exit $rc)" 1