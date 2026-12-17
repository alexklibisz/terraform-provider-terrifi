# Hardware Testing

Terrifi's hardware-in-the-loop (HIL) tests run on a self-hosted GitHub Actions runner against a real UniFi network.
A self-hosted UniFi OS Server manages a Gateway Lite, a USW Flex Mini switch, and an AC Pro access point.
The lab hosts are maintained outside this repository.

The acceptance tests also run against a Simulated target: UniFi OS Server on a disposable GitHub-hosted runner, with no adopted devices.
The HIL target adds what needs real hardware, such as adopted devices and switch ports.
Neither target covers initial setup, such as factory resets and device adoption.

<img src="hardware.jpg" alt="The UniFi hardware used for acceptance tests" height="420">

The switch reserves ports 4 and 5 for port lifecycle tests.
It does not support custom port profiles, so profile-assignment tests skip on this model.
See [validation coverage](../../docs/guides/validation-coverage.md) for what each target tests.

## What This Repository Owns

- The [Terraform baseline](./terraform/) defines the controller configuration to restore before and after testing.
- [`ci-hil.yaml`](../../.github/workflows/ci-hil.yaml) selects and queues runs, and [`ci-hil-run.yaml`](../../.github/workflows/ci-hil-run.yaml) resets the controller, runs the tests, and resets it again.
- [`connection_check.sh`](./connection_check.sh) checks access to the controller before the tests run, through `task checkAPIConnection`.

## Running HIL Tests

`CI - HIL` runs nightly and on PRs targeting `main` that change Go source, either Go module's `go.mod` or `go.sum`, workflows, or the Terraform baseline.
The filter uses the whole PR diff, so a later documentation-only push to such a PR runs HIL again.
PRs that change none of these, such as documentation-only PRs, skip HIL; run it manually when such a change needs hardware validation.
Same-repository PRs run automatically, including Dependabot updates.
Forks require approval on every push.
Both fork and Dependabot runs reset the controller using the baseline from `main`.
Read the [security model and review checklist](./SECURITY.md) before approving a fork run.

With write access, select **Actions → CI - HIL → Run workflow** and choose a branch, or use the GitHub CLI:

```sh
gh workflow run ci-hil.yaml --ref main
gh workflow run ci-hil.yaml --ref main -f test_filter='^TestAccFirewallGroup_portGroup$'
```

The first command runs the full acceptance suite and the second selects one test by name.
Only one run uses the lab at a time.
