# Hardware Testing

> It works on my network.

## Overview

Terrifi uses hardware-in-the-loop (HIL) testing to exercise the provider against a real controller connected to UniFi hardware. Resource and data-source pages list their [validation coverage](../../docs/guides/validation-coverage.md) separately for Simulated and Hardware-in-the-loop targets: ✅ covered, ❌ not covered, ◻️ unavailable on this target, and ⚠️ conditional. Applying settings and checking controller readback is sufficient for coverage on either target.

The continuous integration suite has a series of acceptance tests (aka integration tests) which run against two targets:

1. Simulation Target: UniFi OS Server on a disposable GitHub-hosted runner with no adopted hardware.
2. Hardware-in-the-loop (HIL) Target: the [self-hosted UniFi OS Server](https://help.ui.com/hc/en-us/articles/220066768-Updating-and-Installing-Self-Hosted-UniFi-Network-Servers-Linux), running on an Ubuntu virtual machine, connected to a real UniFi network with real UniFi hardware.

The simulation target exposes some but not all functionality of a real UniFi network.
For example, device-port tests need an adopted switch.

The HIL mode is a real UniFi OS Server with real UniFi hardware.
It makes hardware-dependent APIs available and supplies adopted devices for configuration tests. Coverage depends on the assertions and skip conditions in each test. Initial setup, including factory reset and device adoption, is not covered.

## Background

To run a UniFi network, you need to run the UniFi server (essentially a controlplane for the network).

As far as I know, there are three options for running the server:

1. Some of the higher-end UniFi hardware includes the server. This is similar to many general-purpose routers.
2. UniFi has a hosted offering, i.e., they run it as a subscription.
3. UniFi offers a couple options for self-hosting the server, covered below.

The self-hosted server comes in two variants: UniFi Network Application and UniFi OS Server.

UniFi Network Application seems to be an older variant and seems to be slated for deprecation.
On startup it shows a notification about upgrading to UniFi OS Server.
As far as I can tell, this app can be Dockerized; that's what the [Linux Server image](https://docs.linuxserver.io/images/docker-unifi-network-application/) is doing.

UniFi OS Server is the newer variant.
Compared to Network Application, it adds some functionality, and also seems to be harder to Dockerize.
For example, I wasn't able to find a way to generate API Keys in the UniFi Network Application, but I can in UniFi OS Server.
I also didn't see an option to enable zone-based firewalls in the Network Application, but I can in UniFi OS Server.
The way it's packaged makes it harder to dockerize.
It seems that the installer contains an embedded Podman container (~800MB size), extracts the Podman container, and runs it on the host.
So I guess you could do some sort of container-in-container or parse out the Podman container and re-publish it as a standalone image.
But it seems the UniFi's intention is for this to be run directly on a full operating system.

## Hardware

Here's the hardware I'm using:

1. [A Gl.iNet Opal travel router](https://www.amazon.com/GL-iNet-GL-SFT1200-Secure-Travel-Router/dp/B09N72FMH5). I use this to connect the HIL setup to my home WiFi. It's analogous to an ISP modem in a typical home network. I did it this way so that the test harness is fully isolated from my actual UniFi network, and so I can place the test harness in the corner of my office where I don't have an Ethernet connection.
2. [A UniFi Gateway Lite](https://www.amazon.com/Ubiquiti-Networks-Gateway-Lite-UXG-Lite/dp/B0CW2DZZ3Z). I purchased this specifically for this project. I also happen to use a Gateway Lite for my home network.
3. A generic gigabit 5-port switch. This is analogous to an unmanaged switch in a typical network.
4. [A UniFi AC Pro access point](https://store.ui.com/us/en/products/uap-ac-pro). I purchased it used on eBay specifically for this project. I use some newer access points in my actual network, but this is good enough for testing.
5. A Beelink Mini PC running Proxmox. I run two VMs here: one for the self-hosted UniFi OS Server and one for the GitHub Actions runner that runs the HIL test suite.
6. A UniFi USW Flex Mini switch. Ports 4 and 5 are reserved for inline port-configuration lifecycle tests. This model does not support custom port profiles, so profile-assignment tests skip on it.

And here's a photo:

<img src="hardware.jpg" alt="Image of the hardware-in-the-loop testing setup" height="420">

## Software

The Beelink Mini PC runs [Proxmox](https://www.proxmox.com/) as the hypervisor, hosting two Ubuntu VMs:

1. UniFi OS Server VM: runs [UniFi OS Server](https://ui.com/download/releases/unifi-os-server), installed via [`unifi-os-server/install.sh`](./unifi-os-server/install.sh). UniFi OS Server is a single binary that downloads an embedded Podman container and registers it as a `systemd` service. It exposes the full UniFi API (including zone-based firewall) at `https://<host>:11443`.

2. GitHub Actions Runner VM: runs a self-hosted GitHub Actions runner via Docker Compose ([`github-runner/`](./github-runner/)). The runner uses the [myoung34/github-runner](https://github.com/myoung34/docker-github-actions-runner) base image and runs one fresh container per job. It carries the labels `self-hosted` and `terrifi-hardware-test`, which the HIL CI workflow uses to target it specifically.

When I run the Github Actions CI, the HIL workflow executes in the runner container on the runner VM.
It's on the same LAN as the UniFi OS Server VM, so it can communcate with it through the UniFi Gateway Lite.

I also run [Tailscale](https://tailscale.com/) on the Proxmox host and the UniFi OS Server VM.
This lets me communicate with them from my laptop, which is on my primary UniFi network.
The runner VM is not on the tailnet, so I reach it over SSH through the Proxmox host.

See the subdirectory READMEs for setup instructions:
- [`terraform/`](./terraform/) — persistent UniFi baseline and private R2 state
- [`unifi-os-server/`](./unifi-os-server/) — install and manage UOS Server
- [`github-runner/`](./github-runner/) — set up the self-hosted Actions runner

## Running HIL tests on pull requests

The `CI - HIL` workflow runs nightly, on manual dispatch, and on pull requests
that target `main` and change at least one `.go` file anywhere in the repository,
`go.mod` or `go.sum` in the root or `unifi/`, any file under `.github/workflows/`, or any file
under `testing/hardware/terraform/`. This includes Go test files, deleted Go
files, dependency-only changes, workflow changes, and HIL baseline changes.
Documentation-only PRs skip HIL, including the approval gate, unless they change
documentation under `testing/hardware/terraform/`. Use manual dispatch when
skipped changes need hardware validation; nightly runs remain unconditional.

The path filter uses the whole PR diff, not just the latest commit. A docs-only
push to a PR that already changes Go source, dependencies, or workflows can
therefore start another HIL run.

PRs from branches in this repository run the HIL tests automatically, including PRs opened by Dependabot.
Dependabot PRs run through a restricted path: the workflow and the controller reset come from `main`, and the updated dependencies run without review.
PRs from forks wait for a maintainer to review the code and approve every push, even when Dependabot authored the PR.
The result appears as a check on the PR.

Each run is three jobs on the hardware runner:

1. Reset the controller to the [Terraform baseline](./terraform/).
2. Run the tests.
3. Reset the controller again.

A concurrency group serializes whole runs, so only one touches the controller at
a time. For fork and Dependabot PRs, both resets use code from `main`, and the R2 state
credentials go only to the reset steps. A Dependabot PR that changes the
[Terraform baseline](./terraform/) is therefore not applied until it merges.

See [SECURITY.md](./SECURITY.md) for the full security model, the review checklist for approving fork runs, the risks of automatic Dependabot runs, and the GitHub settings this depends on.
