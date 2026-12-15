# Spike 001: UniFi OS Server on a GitHub-hosted runner

Question: can an ephemeral GitHub-hosted `ubuntu-24.04` runner use its native Podman and systemd to boot the official UniFi OS Server 6.x installer and observe a UniFi Network 11.x application?

The workflow [`spike-unifi-os.yaml`](../../.github/workflows/spike-unifi-os.yaml) runs [`run.sh`](./run.sh) on every push to `spike/unifi-os-hosted-runner`.
It uses no secrets, no HIL hardware, and no UniFi or UI accounts, and its token is read-only.

## Steps

1. **Probe** downloads the pinned official installer from `fw-download.ubnt.com`, without setting the execute bit.
   It reports the file's size, magic bytes, and SHA-256, any checksum fields in Ubiquiti's download API entry for that URL, and runner prerequisites: systemd, cgroup v2, Podman, rootless networking, user namespaces, sudo, AVX, memory, disk, and ports.
2. **Boot** runs only when `UOS_SHA256` in `run.sh` is pinned and matches the downloaded file, and matches Ubiquiti's checksum when the API publishes one.
   It installs `podman slirp4netns uidmap`, runs the installer with `--non-interactive`, then waits up to 20 minutes for the Network application's unauthenticated `/status` endpoint to report `up`.
   It reports the `unifi-core` and `unifi` package versions from inside the console container.

## Results

The job passes only when the Network application reports `up` with major version 11.
Every other outcome fails with a `RESULT:` line, and a step summary lists every observed value.
`NOT RUN` means the installer was never executed.

The script prints parsed fields and HTTP status codes only.
Installer and apt logs stay on the runner, and failure excerpts are redacted.

## Using It

1. Push with `UOS_SHA256` empty. Probe reports the hash, and boot fails with `NOT RUN`.
2. Check the hash. If Ubiquiti's API publishes a checksum, it must match. If not, the pin is trust-on-first-use, so decide whether that is acceptable.
3. Pin `UOS_SHA256`, push again, and read the boot result.

## Known Risks and Open Questions

- UniFi OS Server 6.0.24 is the newest 6.x release. Its release notes list UniFi Network 10.6.109 as the bundled version, so a FAIL at the Network 11 check is the expected result unless the console updates the application during boot.
  Getting Network 11 may require an in-app update, which may in turn need internet access or a UI account.
- The pinned URL came from a third-party build log (Gill-Bates/unifi-os-server), not from Ubiquiti directly. That project does not verify checksums either.
- Whether `--non-interactive` alone works on a native systemd host is untested. Gill-Bates also passes `--force-install`, but only inside a container.
- The installer runs as root on the runner. The runner is ephemeral, and the job token is read-only and is not persisted to disk.
- Not covered yet:
  - creating the first local admin on UniFi OS Server without a UI account, and whether this can be scripted headlessly
  - creating an API key or a local-login session
  - whether Terrifi's client and acceptance tests can do CRUD through `https://127.0.0.1:11443/proxy/network`
  - boot time and stability across repeated runs
  - adopted or simulated devices
