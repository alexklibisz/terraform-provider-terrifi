# Spike 001: UniFi OS Server on a GitHub-hosted runner

Question: when the official UniFi OS Server installer runs on a fresh GitHub-hosted `ubuntu-24.04` runner, which UniFi Network package version does it install?

The workflow [`spike-unifi-os.yaml`](../../.github/workflows/spike-unifi-os.yaml) runs `bash spikes/001-unifi-os/run.sh` (no arguments).
It uses no secrets, no HIL hardware, and no UniFi or UI accounts, and its token is read-only.
Do not run the script locally: it uses sudo and installs UniFi OS Server.

## What It Does

1. Reports the three newest Linux x64 versions in Ubiquiti's download API, and the version the API lists for the pinned URL.
2. Downloads the pinned 6.0.24 installer from `fw-download.ubnt.com`, and stops with `NOT RUN` unless its SHA-256 matches `UOS_SHA256`.
   The firmware API confirmed the original pin in [run 49589439045](https://github.com/alexklibisz/terraform-provider-terrifi/actions/runs/49589439045). It also listed a separate `unifi` release for `uos-deb13-amd64`: 11.1.61-38169-1.
3. Installs missing `podman slirp4netns uidmap` packages, then runs the installer with `--non-interactive` under a 150-second timeout.
4. Spends at most 50 seconds collecting evidence. None of it relies on `podman ps`.
   - **Running namespace**: as root on the host, a Python script scans `/proc` for mount namespaces other than the host's, reading only each process's `comm`.
     It confirms a UniFi OS namespace by reading `/proc/<pid>/root/var/lib/dpkg/status`, and reports the exact `unifi` (Network) and `unifi-core` versions separately.
   - **Available update**: `apt-cache policy unifi` inside that namespace, read-only with the package cache in memory, reporting only the `Installed` and `Candidate` lines.
   - **On disk**: distinct `unifi` and `unifi-core` versions in Podman overlay image layers, rootful and for the `uosserver` user.
   - **Runtime**: the HTTP code, `up`, and `server_version` from Network's `/status` on `:8443` inside the namespace, and from `:11443/proxy/network/status` on the host.

## Running a single experiment

Push to `spike/unifi-os-hosted-runner` with one marker in the tip commit message:

- `[probe-upgrade]`: boot, check the baseline, attempt the pinned 11.1.61 app upgrade inside UniFi OS, then check readiness. Same five-minute job cap.
- `[probe-uos]`: install and inspect, five-minute job cap.
- `[probe-updates]`: read public metadata only, 45-second script cap. No installer.

Neither job runs without a marker. Keep the draft PR against `spike/unifi-os-base`, not `main`, to avoid triggering the acceptance suites.

## Baseline results

[Run 49588798035](https://github.com/alexklibisz/terraform-provider-terrifi/actions/runs/49588798035) finished in 77 seconds. The latest listed Linux x64 installer (6.0.24) bundled `unifi` 10.6.109-36013-1 and `unifi-core` 6.0.132. Both the image and live namespace agreed. Neither HTTP check established Network readiness. The cached candidate matched the installed package, which does not rule out a separate update from the control plane.

- **PASS** when the running namespace reports a `unifi` package version.
  Otherwise, PASS also when the on-disk layers contain exactly one `unifi` version, and the result says so.
- **FAIL** when the version is unknown.
- PASS means only that the package version was observed. It does not mean Network is up, or that it is 11.x.

The script prints parsed fields only, with each value restricted to a safe set of characters.
It never prints HTTP bodies, installer or apt logs, process command lines, or credentials.

## Known Risks and Open Questions

- Run 49573175557 installed 6.0.24 in 82 seconds, with HTTP 200 on 11443, but `podman ps` stayed empty for 20 minutes.
  If no namespace shows up within 50 seconds, only the on-disk and host-port evidence remains.
- UniFi OS Server 6.0.24's release notes list Network 10.6.109. Network 11 may need an in-app update, which may need internet access or a UI account.
- `apt-cache policy` shows a candidate only if the image ships apt lists. The `ns_apt_lists` line reports how many there are.
- Not covered: creating the first admin headlessly, API keys or local login, Terrifi CRUD through `:11443/proxy/network`, and repeated-run stability.