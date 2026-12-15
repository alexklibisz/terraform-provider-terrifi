#!/usr/bin/env bash
# Spike 001: can an ephemeral GitHub-hosted ubuntu-24.04 runner boot the
# official UniFi OS Server 6.x installer with native Podman and systemd, and
# observe a UniFi Network 11.x application inside it?
#
# Usage: run.sh probe   download + hash the installer, probe prerequisites
#        run.sh boot    verify the pinned hash, install, wait, observe versions
#
# Designed for a disposable CI runner (it uses sudo there). Do not run locally.
# Never prints raw HTTP bodies, installer logs, or credentials; only parsed
# version fields, status codes, and redacted error excerpts.
set -Eeuo pipefail

# --- Pinned inputs ------------------------------------------------------------
# Official Ubiquiti URL for UniFi OS Server 6.0.24 (linux x64), as resolved from
# https://download.svc.ui.com/v1/downloads/products/slugs/unifi-os-server by
# Gill-Bates/unifi-os-server run 49282279179 (2026-12-14).
UOS_VERSION="6.0.24"
UOS_URL="https://fw-download.ubnt.com/data/unifi-os-server/e092-linux-x64-6.0.24-505c8a4f-4ea0-58f5-8d6b-51c934151388.24-x64"
UOS_API_URL="https://download.svc.ui.com/v1/downloads/products/slugs/unifi-os-server"
# Fill in from a reviewed `probe` run before `boot` will execute anything.
# Empty means: never execute the installer.
# Trust on first use: run 49573029167 matched the official API URL and
# version. The vendor entry does not include an independent checksum.
UOS_SHA256="521b5ba4c627ad8a67e847a7bc935927db98892c2f93188a8f88f803df1cbcd4"
EXPECTED_NETWORK_MAJOR="11"
READY_TIMEOUT_SECONDS="${READY_TIMEOUT_SECONDS:-1200}"

WORK="${RUNNER_TEMP:-/tmp}/spike-001"
DL_DIR="$WORK/download"      # untrusted bytes only
LOG_DIR="$WORK/logs"         # never printed raw
INSTALLER="$DL_DIR/uosserver-installer"
SUMMARY="${GITHUB_STEP_SUMMARY:-/dev/null}"

log()  { printf '[spike] %s\n' "$*"; }
kv()   { printf '[spike] %-34s %s\n' "$1" "$2"; printf '| %s | `%s` |\n' "$1" "${2//|/\\|}" >> "$SUMMARY"; }
die()  { printf '[spike] RESULT: %s\n' "$*" >&2; printf '\n**RESULT: %s**\n' "$*" >> "$SUMMARY"; exit 1; }
# Redact anything that looks like a credential before showing log excerpts.
redact() { sed -E 's/((pass(word|wd)?|token|secret|api[_-]?key|cookie|authorization|bearer)[^:=]{0,20}[:=][[:space:]]*).*$/\1<redacted>/Ig'; }

curl_safe() {
  curl --fail --silent --show-error --location --max-redirs 0 \
    --proto '=https' --proto-redir '=https' --connect-timeout 15 --retry 3 --retry-all-errors "$@"
}

summary_header() { printf '\n### %s\n\n| item | value |\n|---|---|\n' "$1" >> "$SUMMARY"; }

# --- Download and hash (no execute bit, never run) ----------------------------
download_and_hash() {
  summary_header "Installer"
  if [[ -s "$INSTALLER" ]]; then
    log "reusing downloaded installer"
  else
    rm -rf "$DL_DIR"; mkdir -p "$DL_DIR"; chmod 0700 "$DL_DIR"
    local effective
    effective="$(curl_safe --max-time 900 --write-out '%{url_effective}' -o "$INSTALLER" "$UOS_URL")"
    [[ "$effective" == "$UOS_URL" ]] || die "download URL changed unexpectedly"
  fi
  chmod 0600 "$INSTALLER"
  ACTUAL_SHA256="$(sha256sum "$INSTALLER" | cut -d' ' -f1)"
  kv "uos version (pinned)" "$UOS_VERSION"
  kv "installer bytes" "$(stat -c %s "$INSTALLER")"
  kv "installer sha256 (observed)" "$ACTUAL_SHA256"
  kv "installer magic (first 4 bytes)" "$(od -An -tx1 -N4 "$INSTALLER" | tr -d ' ')"

  # Vendor metadata: print only key names and checksum-like fields of the
  # entry matching the pinned URL, never the raw response.
  VENDOR_SHA256=""
  local meta="$WORK/vendor-meta.json"
  if curl_safe --max-time 60 -o "$meta" "$UOS_API_URL"; then
    local entry
    entry="$(jq -c --arg u "$UOS_URL" '[.downloads[]? | select(.file_url == $u)] | first // empty' "$meta")"
    if [[ -z "$entry" ]]; then
      kv "vendor metadata" "no entry for pinned URL"
    else
      kv "vendor entry version" "$(jq -r '.version // "?"' <<<"$entry")"
      kv "vendor entry keys" "$(jq -r 'keys | join(",")' <<<"$entry")"
      kv "vendor checksum fields" "$(jq -r '[to_entries[] | select(.key | test("sha|md5|checksum|digest|hash"; "i")) | "\(.key)=\(.value)"] | join(" ") | if . == "" then "none" else . end' <<<"$entry")"
      VENDOR_SHA256="$(jq -r '[to_entries[] | select(.key | test("sha256|checksum"; "i")) | .value | strings | select(test("^[0-9a-fA-F]{64}$"))] | first // empty' <<<"$entry" | tr 'A-F' 'a-f')"
    fi
  else
    kv "vendor metadata" "fetch failed"
  fi
  if [[ -n "$VENDOR_SHA256" ]]; then
    if [[ "$VENDOR_SHA256" == "$ACTUAL_SHA256" ]]; then kv "vendor sha256 match" "yes"; else kv "vendor sha256 match" "NO"; fi
  else
    kv "vendor sha256 match" "unavailable (hash is trust-on-first-use)"
  fi
}

# --- Prerequisite probe (read-only) -------------------------------------------
probe_prereqs() {
  summary_header "Runner prerequisites"
  # shellcheck disable=SC1091
  kv "os" "$(. /etc/os-release && echo "$PRETTY_NAME")"
  kv "kernel" "$(uname -r)"
  kv "arch" "$(uname -m)"
  kv "pid 1" "$(ps -p 1 -o comm=)"
  kv "systemd" "$(systemctl --version | head -1)"
  kv "systemd state" "$(systemctl is-system-running 2>/dev/null || true)"
  kv "cgroup fs" "$(stat -fc %T /sys/fs/cgroup)"
  kv "cgroup controllers" "$(cat /sys/fs/cgroup/cgroup.controllers 2>/dev/null || echo n/a)"
  kv "podman" "$(podman --version 2>/dev/null || echo missing)"
  kv "conmon / crun / runc" "$(for b in conmon crun runc; do command -v "$b" >/dev/null && printf '%s ' "$b"; done)"
  kv "slirp4netns / pasta" "$(for b in slirp4netns pasta; do command -v "$b" >/dev/null && printf '%s ' "$b"; done; echo)"
  kv "newuidmap / newgidmap" "$(for b in newuidmap newgidmap; do command -v "$b" >/dev/null && printf '%s ' "$b"; done; echo)"
  kv "loginctl" "$(command -v loginctl || echo missing)"
  kv "userns_clone sysctl" "$(sysctl -n kernel.unprivileged_userns_clone 2>/dev/null || echo n/a)"
  kv "apparmor restrict userns" "$(sysctl -n kernel.apparmor_restrict_unprivileged_userns 2>/dev/null || echo n/a)"
  kv "passwordless sudo" "$(sudo -n true 2>/dev/null && echo yes || echo no)"
  kv "cpus" "$(nproc)"
  kv "avx (mongodb needs it)" "$(grep -qw avx /proc/cpuinfo && echo yes || echo no)"
  kv "mem total" "$(free -h | awk '/^Mem:/ {print $2}')"
  kv "disk free /" "$(df -h --output=avail / | tail -1 | tr -d ' ')"
  kv "disk free /mnt" "$(df -h --output=avail /mnt 2>/dev/null | tail -1 | tr -d ' ' || echo n/a)"
  local busy
  busy="$(ss -Hltnu 2>/dev/null | awk '{print $5}' | grep -oE '[0-9]+$' | sort -un \
    | grep -xE '11443|8080|8443|8444|8880|8881|8882|6789|5671|5005|9543|11084|3478|10001|10003|5514' | tr '\n' ' ' || true)"
  kv "uos ports already bound" "${busy:-none}"
}

# --- Boot ---------------------------------------------------------------------
uos_podman() {
  # The installer is expected to run the console container rootless as the
  # uosserver user; fall back to rootful podman if that user has none.
  local uid
  if uid="$(id -u uosserver 2>/dev/null)" && [[ -n "$(cd / && sudo -u uosserver XDG_RUNTIME_DIR="/run/user/$uid" podman ps -q 2>/dev/null)" ]]; then
    (cd / && sudo -u uosserver XDG_RUNTIME_DIR="/run/user/$uid" podman "$@")
  else
    sudo podman "$@"
  fi
}

find_container() { uos_podman ps --format '{{.Names}}' 2>/dev/null | grep -m1 -i uos || uos_podman ps --format '{{.Names}}' 2>/dev/null | head -1 || true; }

# Prints "<up>|<server_version>" from the first Network status endpoint that
# answers with JSON, or nothing. Only the two parsed fields leave this function.
network_status() {
  local c="$1" body
  for url in https://127.0.0.1:8443/status http://127.0.0.1:8081/status https://127.0.0.1:8443/proxy/network/status; do
    body="$(uos_podman exec "$c" curl -sk --max-time 5 "$url" 2>/dev/null || true)"
    if jq -e '.meta' >/dev/null 2>&1 <<<"$body"; then
      jq -r --arg u "$url" '"\(.meta.up // "?")|\(.meta.server_version // "?")|\($u)"' <<<"$body"
      return 0
    fi
  done
  body="$(curl -sk --max-time 5 https://127.0.0.1:11443/proxy/network/status 2>/dev/null || true)"
  if jq -e '.meta' >/dev/null 2>&1 <<<"$body"; then
    jq -r '"\(.meta.up // "?")|\(.meta.server_version // "?")|host:11443/proxy/network/status"' <<<"$body"
  fi
}

boot() {
  download_and_hash
  [[ -n "$UOS_SHA256" ]] || die "NOT RUN: UOS_SHA256 is not pinned; review the probe output and pin it first"
  [[ "$ACTUAL_SHA256" == "$UOS_SHA256" ]] || die "NOT RUN: installer sha256 does not match the pinned value"
  if [[ -n "$VENDOR_SHA256" && "$VENDOR_SHA256" != "$UOS_SHA256" ]]; then
    die "NOT RUN: pinned sha256 disagrees with vendor metadata"
  fi

  summary_header "Boot"
  mkdir -p "$LOG_DIR"
  # Upstream's documented prerequisites; podman is preinstalled on the image.
  sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq podman slirp4netns uidmap >"$LOG_DIR/apt.log" 2>&1 \
    || die "apt prerequisites failed"
  local exe="$WORK/exec/uosserver-installer"
  mkdir -p "$WORK/exec"; install -m 0700 "$INSTALLER" "$exe"
  [[ "$(sha256sum "$exe" | cut -d' ' -f1)" == "$UOS_SHA256" ]] || die "copied installer hash changed"

  local start=$SECONDS rc=0
  (cd "$WORK/exec" && sudo timeout 1500 "$exe" --non-interactive) >"$LOG_DIR/installer.log" 2>&1 || rc=$?
  kv "installer exit code" "$rc"
  kv "installer seconds" "$((SECONDS - start))"
  if (( rc != 0 )); then
    die "installer exited with status $rc"
  fi

  kv "uosserver user" "$(id uosserver >/dev/null 2>&1 && echo present || echo absent)"
  kv "uosserver linger" "$(loginctl show-user uosserver -p Linger --value 2>/dev/null || echo n/a)"
  kv "host uos units" "$( (systemctl list-unit-files --no-legend 'uos*' 2>/dev/null; sudo -u uosserver XDG_RUNTIME_DIR="/run/user/$(id -u uosserver 2>/dev/null || echo 0)" systemctl --user list-unit-files --no-legend 'uos*' 2>/dev/null) | awk '{print $1}' | sort -u | tr '\n' ' ')"

  # Readiness: container up, UI port answering, Network app reporting up.
  local deadline=$((SECONDS + READY_TIMEOUT_SECONDS)) c="" code="" st="" netpkg="" corepkg=""
  while (( SECONDS < deadline )); do
    c="$(find_container)"
    code="$(curl -sk -o /dev/null --max-time 5 -w '%{http_code}' https://127.0.0.1:11443/ 2>/dev/null || true)"
    if [[ -n "$c" ]]; then
      st="$(network_status "$c" || true)"
      [[ "${st%%|*}" == "true" ]] && break
    fi
    log "waiting: container=${c:-none} ui_http=${code:-none} network=${st:-none} t=$((SECONDS - start))s"
    sleep 20
  done
  if [[ -n "$c" ]]; then
    netpkg="$(uos_podman exec "$c" dpkg-query -W -f='${Version}' unifi 2>/dev/null || true)"
    corepkg="$(uos_podman exec "$c" dpkg-query -W -f='${Version}' unifi-core 2>/dev/null || true)"
    kv "container services" "$(uos_podman exec "$c" systemctl is-active unifi-core unifi postgresql mongodb rabbitmq-server nginx 2>/dev/null | tr '\n' ' ' || true)"
  fi
  kv "ready seconds" "$((SECONDS - start))"
  kv "container" "${c:-none}"
  kv "ui https 11443 status" "${code:-none}"
  kv "unifi-core package" "${corepkg:-unknown}"
  kv "unifi (Network) package" "${netpkg:-unknown}"
  kv "network status up|version|source" "${st:-none}"

  [[ -n "$c" ]] || die "FAIL: no UniFi OS container found"
  [[ "${st%%|*}" == "true" ]] || die "FAIL: Network application did not report up within ${READY_TIMEOUT_SECONDS}s"
  local ver="${st#*|}"; ver="${ver%%|*}"
  [[ "$ver" == "$EXPECTED_NETWORK_MAJOR".* ]] \
    || die "FAIL: booted, but Network is ${ver} (package ${netpkg:-?}), not ${EXPECTED_NETWORK_MAJOR}.x"
  printf '[spike] RESULT: PASS booted UniFi OS Server %s, Network %s up (unauthenticated status only; no account bootstrap or CRUD tested)\n' "$UOS_VERSION" "$ver"
  printf '\n**RESULT: PASS** UniFi OS Server %s, Network %s up. Account bootstrap and CRUD untested.\n' "$UOS_VERSION" "$ver" >> "$SUMMARY"
}

case "${1:-}" in
  probe) download_and_hash; probe_prereqs; log "probe complete (installer not executed)" ;;
  boot)  boot ;;
  *) echo "usage: $0 probe|boot" >&2; exit 2 ;;
esac
