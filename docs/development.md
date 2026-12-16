# Development

## Prerequisites

- [Go](https://go.dev/) (see `go.mod` for the required version)
- [Task](https://taskfile.dev/) (build runner)
- [OpenTofu](https://opentofu.org/) or [Terraform](https://www.terraform.io/)

## Building

Build the provider and CLI binaries:

```sh
task build
```

This does three things:

1. Builds the `terraform-provider-terrifi` binary and installs it to your `GOBIN`
2. Builds the `terrifi` CLI binary and installs it to your `GOBIN`
3. Generates a `.terraformrc` file with `dev_overrides` pointing at the locally-built provider

## Testing the provider locally with a Terraform/OpenTofu project

After running `task build`, you can use the locally-built provider in any Terraform/OpenTofu project:

1. Build the provider:

    ```sh
    cd /path/to/terrifi
    task build
    ```

2. In the terminal where you run your Terraform/OpenTofu commands, point at the generated `.terraformrc`:

    ```sh
    export TF_CLI_CONFIG_FILE=/path/to/terrifi/.terraformrc
    ```

3. Run your plan/apply as usual:

    ```sh
    cd /path/to/your/terraform/project
    tofu apply
    ```

The `dev_overrides` in `.terraformrc` tell Terraform/OpenTofu to use the locally-built binary instead of downloading from the registry. No `terraform init` or `tofu init` is needed.

## Testing the CLI locally

1. Build the CLI:

    ```sh
    $ cd /path/to/terrifi
    $ task build:cli
    ```

2. Run it with `--version` to verify the install:

    ```sh
    $ terrifi --version
    terrifi version v0.9.2-0.20260430142350-658b70734fe1
    ```

You should see a version that ends with a Git hash.

### Switch back to the released CLI

```sh
$ go install github.com/alexklibisz/terrifi/cmd/terrifi@latest
$ terrifi --version
terrifi version v0.9.1
```

### Troubleshooting

The `task build:cli` puts the binary ont
If you don't, that means `task build:cli` wasn't able to get the binary onto your `$GOBIN`, or that your `$GOBIN` is not on your `$PATH`.

```sh
$ echo $GOBIN
/Users/alex/.asdf/installs/golang/1.26.1/bin
$ which terrifi
/Users/alex/.asdf/installs/golang/1.26.1/bin/terrifi
```

## Running tests

Resource and data-source pages use the shared [validation coverage](guides/validation-coverage.md) convention. Update their tables when adding settings or changing test coverage. Track Simulated and Hardware-in-the-loop coverage separately, accounting for target-specific skips and opt-in tests. Applying settings and checking controller readback is sufficient for coverage on either target.

Unit tests (fast, no network needed):

```sh
task test:unit
```

Run a single test:

```sh
task test:unit -- -run TestCheckV1Meta
```

**CI - Simulated** runs the provider acceptance suite on a fresh GitHub-hosted Ubuntu 24.04 VM.
`testing/simulated/simulated.py` verifies and installs UniFi OS Server, then installs the pinned Network and Matter Controller packages inside the vendor's Podman container. The versions and SHA-256 checksums live in [`testing/simulated/versions.json`](https://github.com/alexklibisz/terraform-provider-terrifi/blob/main/testing/simulated/versions.json). Keep test versions there, not in workflow labels or documentation.
The installer creates a local owner, generates a job-only API key, and checks the default site through the same proxy used by the provider before `task test:acc:uos` runs.
The runner and its controller are discarded together. No HIL credentials or UI account are needed.

Use the workflow's `test_filter` input for a targeted run (for example `^TestAccNetwork_vlanOnly$`).
Nightly runs, manual runs and PRs that change the installer show pinned and available stable versions in the GitHub Actions summary. This report is advisory. To check locally without installing anything or using sudo:

```sh
python3 testing/simulated/simulated.py --check-versions
```

**Update simulated UniFi versions** runs nightly at 05:17 UTC or manually from `main`. If OS Server and Network are current, it skips installation. Otherwise `simulated.py --update-versions` verifies the downloads on a disposable GitHub-hosted runner, installs OS Server, records the bundled Network version, and performs the same upgrade as simulated CI. Only after the expected packages are installed and Network is serving does a separate runner open or refresh a manifest-only PR from `automation/simulated-unifi`. Network determines the required Matter version, so a newer Matter release alone does not trigger a bump.

The built-in `GITHUB_TOKEN` requires **Settings → Actions → General → Workflow permissions → Allow GitHub Actions to create and approve pull requests**. The workflow never approves or merges a PR. Review the diff, select **Approve workflows to run**, and check the full simulated suite before merging. Regular CI checks the measured baseline against the committed manifest. Do not accept a new checksum for an unchanged release without investigating.

Test the installer logic locally with `python3 -B -m unittest discover -s testing/simulated`. Do not run the installer on a development machine.

Run simulated acceptance tests on GitHub Actions rather than on your development machine:

```sh
gh workflow run ci-simulated.yaml
```

Acceptance tests against real hardware (requires `UNIFI_*` env vars):

```sh
task test:acc:hardware
```

Run a single simulated acceptance test on a pushed branch:

```sh
gh workflow run ci-simulated.yaml --ref "$(git branch --show-current)" -f test_filter=TestAccDNSRecord_basic
```

## Linting

```sh
task lint
```

## Installing a pre-release version

If a release is available on GitHub but has not appeared in the OpenTofu/Terraform registry yet, use the [prerelease installation example](../examples/using-pre-release/README.md). Its installer downloads the release into a local filesystem mirror, so normal initialization, version selection, and dependency locking work without registry publication.

Run the installer from your infrastructure configuration directory:

```sh
/path/to/terraform-provider-terrifi/examples/using-pre-release/install.sh v0.11.0-RC0
```

Then pin `version = "= 0.11.0-RC0"` with `source = "alexklibisz/terrifi"` in your `required_providers` block, and run `tofu init -upgrade` followed by `tofu plan`. The example covers explicit CLI installation settings, Terraform compatibility, and switching back to registry installation.

The installer uses an unpacked mirror to preserve uppercase prerelease suffixes such as `RC0`; OpenTofu lowercases ZIP filenames when discovering packed mirrors. Remove any Terrifi `dev_overrides` entry from your active CLI configuration before using the release. In particular, the provider repository's development environment selects its generated `.terraformrc` through `TF_CLI_CONFIG_FILE`; use your infrastructure project's CLI configuration when testing a release.

## Releasing

1. Go to the [Release workflow](https://github.com/alexklibisz/terraform-provider-terrifi/actions/workflows/release.yml) in GitHub Actions.
2. Click "Run workflow", select the branch or ref to release (normally `main`), and enter the version tag (e.g., `v0.11.0`).
3. Run the workflow. It creates and pushes the tag at the selected ref, then builds provider and CLI binaries for Linux and macOS (amd64/arm64).
4. Confirm the workflow succeeds and the GitHub Release contains the archives, checksums, detached checksum signature, and registry manifest. The signed release can then be indexed by the Terraform/OpenTofu registries.

## On-demand CodeRabbit PR reviews

CodeRabbit reviews run through its GitHub App.

The root `.coderabbit.yaml` disables automatic reviews and automatic incremental reviews on pushes.
CodeRabbit therefore reviews nothing on its own: not when a PR opens, and not when commits are pushed to it.
To request a complete review, post a comment on the PR:

```text
@coderabbitai full review
```

For an incremental review of changes since the previous review:

```text
@coderabbitai review
```

Manual review commands also work for PRs targeting a branch other than `main`, including stacked PRs.
Re-requesting a review from CodeRabbit through the GitHub UI starts a full review as well.
Review progress and findings appear on the PR from `coderabbitai[bot]`.
Leave **Autofix** unchecked when you only want feedback.
