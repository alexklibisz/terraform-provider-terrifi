# HIL Security Model

The hardware-in-the-loop (HIL) tests run code from pull requests on a self-hosted GitHub Actions runner.
That runner lives on a home lab network and holds credentials for a real UniFi controller.
This document describes what needs protecting, which code can run on the runner, the controls that limit it, and the gaps that remain.

Read this before approving a fork PR's HIL run, changing the HIL workflows, changing the Dependabot configuration, or changing the runner.

## What Needs Protecting

| Asset | Where it lives | Impact if exposed |
|---|---|---|
| UniFi API key | Repository secret `TERRIFI_HIL_TEST_UNIFI_API_KEY` | Admin access to the HIL test controller |
| Terraform state credentials | Repository secrets `TERRIFI_HIL_STATE_*` | Read or corrupt the HIL baseline state in a private R2 bucket. The state describes the controller's configuration. |
| Heartbeat URL | Repository secret `TERRIFI_HIL_HEARTBEAT_URL` | Someone could send fake heartbeats, hiding a broken nightly run |
| Runner registration token | `.env` on the runner VM and the supervisor's environment, as `ACCESS_TOKEN` | Admin access to this repository, including settings and deletion |
| Runner VM and HIL network | A Proxmox VM on the HIL network | A foothold for reaching the controller and the HIL network |

## Which Code Runs on the Runner

| Trigger | Code that runs | Approval | Notes |
|---|---|---|---|
| Nightly cron | `main` | None | |
| Manual dispatch | The selected branch | None, requires write access | |
| PR from a branch in this repository, except Dependabot's | The PR head commit | None, requires write access | Only when the PR diff touches Go source, `go.mod`, `go.sum`, `.github/workflows/`, or `testing/hardware/terraform/`. |
| PR from a fork, including one authored by Dependabot | The PR head commit | Required, per push | Same path filter, so a docs-only fork PR never reaches the approval gate. Runs through `pull_request_target`; the `pull_request` event is skipped, because GitHub withholds secrets from it. |
| PR opened by Dependabot from a branch in this repository | The PR head commit, including unreviewed updated dependencies | None | Same path filter. Runs through `pull_request_target` with the same restrictions as a fork PR, minus the approval; the `pull_request` event is skipped, because GitHub gives it only Dependabot secrets. Pushing to the branch requires write access. See [Dependabot PR Flow](#dependabot-pr-flow). |
| Device-types site deploy (`deploy-site.yaml`), on a push to `main` that touches the site, or on manual dispatch | `main`, or the selected branch | None, requires write access | |

## How a Run Works

[`ci-hil.yaml`](../../.github/workflows/ci-hil.yaml) decides who may run and routes every event to the reusable [`ci-hil-run.yaml`](../../.github/workflows/ci-hil-run.yaml), which does the work in three jobs on the hardware runner. Each job gets a fresh runner container (see [Runner Hardening](#runner-hardening)).

```mermaid
flowchart TD
    trusted["Cron, manual dispatch, or same-repo PR<br/>not opened by Dependabot<br/><i>job HIL</i>"]
    fork["Fork PR, any author"]
    dependabot["Same-repo PR opened by Dependabot<br/><i>job Dependabot PR</i><br/>no approval, baseline from main"]
    banner["<b>Approval 1</b><br/>maintainer approves<br/>workflows on the PR"]
    gate["<b>Approval 2</b><br/>maintainer approves the<br/>hil-fork-approval deployment<br/><i>job Fork PR approval</i>"]
    forkrun["<i>job Fork PR</i><br/>baseline from main"]
    fork --> banner --> gate --> forkrun
    forkrun --> run
    dependabot --> run
    trusted --> run

    subgraph run["ci-hil-run.yaml, on the hardware runner"]
        direction LR
        before["<b>Cleanup before</b><br/>code: baseline<br/>secrets: UniFi key, state"]
        tests["<b>HIL tests</b><br/>code: the commit under test<br/>secrets: UniFi key"]
        after["<b>Cleanup after</b><br/>code: same baseline commit<br/>secrets: UniFi key, state"]
        before --> tests --> after
    end
```

- **Cleanup before** checks out the baseline, builds the Terrifi CLI from it, and runs `terrifi-tests reset`. That restores the [Terraform baseline](./terraform/) from the R2 state and deletes any extra resources left on the controller. For same-repository runs other than Dependabot's, the baseline is the commit under test, so baseline changes can be tested. For fork and Dependabot runs it is always `main`.
- **HIL tests** checks out the commit under test, which for a PR is the head SHA the event was created for, and runs the acceptance tests against the controller. It receives the UniFi key and nothing else. For fork and Dependabot runs, this is the only job that runs PR code.
- **Cleanup after** repeats the reset, pinned to the same baseline commit as the first cleanup. It runs after test failures and cancellations too, but only if the first cleanup succeeded.

Each PR event matches at most one of these jobs, so a PR never gets two hardware runs for one push:

| Event | Same-repo PR, not Dependabot | Same-repo PR, opened by Dependabot | Fork PR, any author |
|---|---|---|---|
| `pull_request` | `HIL` | skipped | skipped |
| `pull_request_target` | skipped | `Dependabot PR` | `Fork PR approval`, then `Fork PR` |

The `Dependabot PR` job requires both a head repository equal to this repository and the PR author `dependabot[bot]`, so a missing head repository or any other author skips it. The `Fork PR approval` job matches every head repository other than this one, including a missing one. `Fork PR` needs `Fork PR approval` with no status function in its condition, so a skipped, failed, or cancelled approval skips it.

The `HIL`, `Fork PR`, and `Dependabot PR` jobs share the `terrifi-hil-hardware` concurrency group, which serializes whole runs. Nothing else touches the controller between the cleanups. A fork run joins the group only after approval, so a run waiting for a maintainer never holds the hardware.

Workflow-level concurrency cancels an older run when a new push arrives for the same PR and event, for same-repository, Dependabot, and fork PRs. Scheduled and manual runs remain independent. The shared hardware concurrency group keeps cancellation disabled, so a different PR cannot interrupt the run using the hardware. Cleanup after cancellation remains enabled.

## Fork and Dependabot PR Flow

Two kinds of PR run code that no maintainer has reviewed:

- **Fork PRs**, from outside contributors. Every push waits for a maintainer's approval, including fork PRs authored by Dependabot.
- **Dependabot PRs** from branches in this repository. The dependency updates they bring are unreviewed code, and they run on the hardware automatically. See [Dependabot PR Flow](#dependabot-pr-flow).

Both run HIL through `pull_request_target`, which GitHub always loads from `main`. The PR cannot change the workflow, the approval gate, which secrets are passed, or the reset code. Both use the reusable workflow's untrusted mode, so both cleanups reset from `main` and PR code never receives the state credentials.

### Fork PR Flow

1. Opening, reopening, or pushing to the PR starts a run.
2. A maintainer approves workflows with the banner on the PR. The repository requires this for every external contributor. It also lets `CI - Simulated` run the fork's code on GitHub-hosted runners, with no secrets and a read-only token.
3. The `Fork PR approval` job runs on a GitHub-hosted runner and waits on the `hil-fork-approval` environment. It holds no secrets.
4. A maintainer reviews the PR, as described below, and approves the deployment with **Review deployments**. The job logs the PR number, head repository, and head commit SHA.
5. The `Fork PR` job enters the hardware queue. Cleanup resets the controller using `main`, the tests job checks out the approved SHA and runs it with the UniFi key, and cleanup resets the controller again. The result appears as a check on the PR.
6. A new push to the PR cancels the older run, whether it is waiting for approval or already running. The new run needs its own approvals.

### Dependabot PR Flow

1. Dependabot opening, reopening, or pushing to a PR from a branch in this repository starts a run, if the diff matches the path filter. A push by a maintainer to that branch does too, because the workflow checks the PR author rather than the actor.
2. The `Dependabot PR` job enters the hardware queue without an approval. Cleanup resets the controller using `main`, the tests job checks out the PR head SHA the event was created for and runs it with the UniFi key, and cleanup resets the controller again. The result appears as a check on the PR.
3. A new push to the PR cancels the older run.

The risk is in the dependencies.
A Go module update, or a Go toolchain update in `go.mod`, runs third-party code during the build and tests with the UniFi key and network access to the HIL controller, before any maintainer has read it.
A compromised or malicious upstream release that Dependabot proposes therefore runs on the runner automatically.
`go.sum` and the checksum database guarantee that every machine gets the same module content, not that the content is safe.
Dependabot's other ecosystems carry less risk here: GitHub Actions and Terraform baseline updates do not take effect, because the workflow and the baseline come from `main`, and runner image and Compose updates take effect only when a maintainer redeploys the runner.
The controls listed in [Other Controls on These Runs](#other-controls-on-these-runs) and [Runner Hardening](#runner-hardening) limit what that code can reach, and [Known Gaps](#known-gaps) lists what they do not cover.

Review a Dependabot PR before merging it as you would before approving a fork run, using the checklist below.

### Before Approving a Fork Run

Approving lets the PR's code run on the runner as the `runner` user, with the UniFi key and network access to the HIL controller. Only approve code you have read.

1. Open the waiting run. Confirm that the head SHA matches the commit you reviewed.
2. Read the whole diff at that commit. Pay extra attention to anything that executes during the build or tests:
   - Go code, including `init()` functions, `TestMain`, and test helpers.
   - `go.mod` and `go.sum` changes, which can pull in new code.
   - `Taskfile.yml`, shell scripts, and anything under `cmd/terrifi-tests`.
   - For a fork PR that updates dependencies, the new code is in the updated modules, not the PR diff. Check their release notes and upstream changes. The same applies when reviewing a Dependabot PR before merging it.
   - Changes under `.github/` and `testing/hardware/terraform/` do not take effect for fork and Dependabot runs, because the workflow and the baseline come from `main`. Still review them in case the PR is merged.
3. Approve with **Review deployments**. Do not use **Start all waiting jobs**, which is the administrator bypass rather than a review.

### Other Controls on These Runs

- **Read-only token:** the workflow sets `permissions: contents: read`. By default, `pull_request_target` would grant a write token.
- **No stored git credentials:** checkout uses `persist-credentials: false`.
- **Explicit opt-in to fork checkout:** `actions/checkout` refuses fork code under `pull_request_target` unless `allow-unsafe-pr-checkout` is set. Only fork and Dependabot runs set it, and a fork run reaches the checkout only after approval. Dependabot branches are in this repository, so the opt-in has no effect for them.
- **Exact commit:** the tests job checks out the PR head SHA the event was created for, never the branch tip, so a later push cannot change the code of a run already approved or queued.
- **Minimal secrets:** the tests job receives the UniFi key. Fork and Dependabot runs never receive the heartbeat URL. The state credentials go only to the reset step of the cleanup jobs, which use `main`, so PR code never sees them.
- **Pinned actions:** every action is pinned to a full commit SHA, so a moved tag cannot change the code that runs next to the UniFi key. `actions/checkout` is the only action the HIL jobs use. Dependabot updates the pins.
- **No Actions caches:** the HIL jobs use no cache actions. Go, Task, and OpenTofu come from the runner image, so PR code cannot write a cache that a trusted run restores.

## Runner Hardening

The runner is defined in [`github-runner/`](./github-runner/). It is three Compose services on the runner VM.

```mermaid
flowchart TB
    subgraph vm["Runner VM"]
        sock[("Docker socket")]
        supervisor["<b>supervisor</b><br/>supervise.sh<br/>holds ACCESS_TOKEN"]
        runner["<b>runner</b><br/>one fresh container per job<br/>gets only a single-use JIT config<br/>jobs run as user <code>runner</code>, no sudo"]
        goproxy["<b>goproxy</b><br/>nginx cache of proxy.golang.org"]
        sock --- supervisor
        supervisor -->|docker run --rm| runner
        runner -->|GOPROXY| goproxy
    end
    runner -->|"UniFi API, verified TLS<br/>to unifi.local"| controller["UniFi OS Server"]
    runner <-->|jobs| github["GitHub Actions"]
```

- **One fresh container per job:** the runner is ephemeral and exits after a single job. The supervisor then deletes its container with `docker run --rm` and starts a new one from the image. Nothing a job writes, such as Go caches or files under `/home/runner`, reaches the next job. A Docker restart policy would have reused the old container's filesystem.
- **Token only in the supervisor:** before each job, the supervisor uses the registration token to request a just-in-time (JIT) runner configuration, which registers one ephemeral runner. The runner container gets only that configuration and starts the runner directly as the `runner` user, bypassing the base image's root entrypoint, so the token never enters the container where PR code runs. After the job, the supervisor deletes the runner in case it never ran one.
- **Docker socket only for the supervisor:** the socket is equivalent to root on the runner VM. The supervisor runs nothing but `supervise.sh`, exposes no ports, and is not on the runner's network. Job containers never get the socket. HIL tests do not need Docker; Docker-based tests run on GitHub-hosted runners.
- **Non-root jobs without sudo:** the runner and its jobs run as the unprivileged `runner` user. The base image gives that user passwordless sudo, so the Dockerfile removes it and fails the build if it comes back. Root in the container would widen a job's reach toward the runner VM's kernel.
- **Verified TLS to the controller:** the controller's certificate is self-signed for `unifi.local`. `rsync.sh` fetches it on the maintainer's workstation over Tailscale, which authenticates the controller VM, and `run.sh` builds it into the image as a trusted certificate. The supervisor maps `unifi.local` to the controller's LAN address with `--add-host`, so jobs verify TLS without depending on DNS on the HIL gateway, which the tests change. Something on the HIL network that impersonates the controller cannot get the UniFi key.
- **Runner VM off the tailnet:** the runner VM does not run Tailscale, so job code cannot reach other tailnet devices. Maintainers reach the VM over SSH through the Proxmox host as a jump host.
- **Tools from the image:** Go, Task, and OpenTofu are installed in the image, pinned by version. Jobs do not download tools, so no download can be swapped at job time. Dependabot bumps the Go and OpenTofu images.
- **Shared Go module cache:** runner containers fetch modules through the `goproxy` service, which caches `proxy.golang.org`. Jobs can make it fetch and cache modules, but cannot change what it serves, and Go verifies every module against `go.sum` and the checksum database.
- **Fine-grained registration token:** the runner uses a fine-grained personal access token scoped to this repository. Its only permission is Administration read and write, plus the required Metadata read. Registering a repository-level runner requires Administration write. GitHub offers a narrower "Self-hosted runners" permission, but only for organization runners.

## Repository Settings

These controls live in GitHub settings rather than in code. If any of them change, update this list.

- **Environment `hil-fork-approval`** (Settings, then Environments):
  - Required reviewers: the maintainer.
  - Deployment branches: `main` only. Fork runs deploy from `main`, so they still pass, and no other branch can use the environment.
  - Environment secrets: none. All secrets are repository secrets, passed only to the jobs that call `ci-hil-run.yaml`. The approval job holds none.
  - Used only by fork runs. Dependabot runs from branches in this repository do not use it.
- **Actions policy "HIL workflow events"** (Settings, then Actions, then Policies):
  - Target: `.github/workflows/ci-hil.yaml` only.
  - Restrict events: on, with every event allowed.
  - Restrict actors: off. Fork authors and Dependabot trigger the runs, so restricting actors would block exactly the runs this flow exists for.
  - Purpose: starting November 2, 2026, GitHub blocks `pull_request_target` on public repositories unless a policy allows it. Without this policy, fork and Dependabot PRs would get no HIL check at all.
- **Actions settings** (Settings, then Actions, then General):
  - Approval for running fork pull request workflows: require approval for all external contributors.
  - Workflow permissions: read repository contents and packages. Workflows that need more must request it.
  - Allow GitHub Actions to create and approve pull requests: off.
  - Actions permissions: all actions and reusable workflows are allowed, and actions must be pinned to a full-length commit SHA.
- **Repository secrets:** `TERRIFI_HIL_TEST_UNIFI_API_KEY`, `TERRIFI_HIL_HEARTBEAT_URL`, and the four `TERRIFI_HIL_STATE_*` secrets listed in [`terraform/README.md`](./terraform/README.md).
- **Dependabot secrets:** none. Dependabot's `pull_request` runs receive these without approval, so never store HIL secrets here. Dependabot HIL runs get the repository secrets through `pull_request_target` instead, with the restrictions of the untrusted path.
- **Rulesets:** no ruleset requires the HIL check. Fork and Dependabot PRs can merge without it, at the maintainer's discretion.

## Known Gaps

These are accepted for now. Each one notes what would close it.

1. **Code that runs is fully trusted.** Approved fork code and Dependabot PR code can read and send out the UniFi key, and can reach the HIL network, including the Proxmox host's SSH and web interface. Review is the only control for forks. Rotate the key if a run looks suspicious.
2. **Dependabot updates run without review.** A same-repository Dependabot PR runs its updated Go modules on the runner with the UniFi key before any maintainer reads them, so a compromised upstream release reaches the runner as soon as Dependabot proposes it. The untrusted path keeps the state credentials, the heartbeat URL, the workflow, and the reset code out of reach, but not the UniFi key or the HIL network. Delaying updates with a Dependabot `cooldown`, so that compromised releases are more likely to be found and withdrawn first, would narrow this. Gating Dependabot PRs on `hil-fork-approval` again would close it.
3. **The registration token is on the runner VM.** It is in `.env` and the supervisor's environment, never in a runner container. A container escape or a compromised VM can still read it, and its Administration permission includes deleting this repository. Repository-level runners cannot register with anything narrower. Keeping the token off the VM entirely, for example by registering runners from an external service, would close this.
4. **Jobs can read the runner's credentials.** This includes the JIT configuration and the session it opens. They are scoped to this one runner and stop working when GitHub removes it after the job.
5. **Jobs can reach the module cache.** A job can fill the `goproxy` cache and evict other modules, which only slows later jobs. It cannot change what the cache serves.
6. **Admins can bypass the environment.** The environment allows administrator bypass. Leave it on only while the maintainer is the only administrator.

## Maintenance

The runner files live in `~/github-runner` on the runner VM.

### Rotating the Registration Token

1. Create a fine-grained token at https://github.com/settings/personal-access-tokens/new:
   - Resource owner: the repository owner.
   - Expiration: about a year. Set a reminder to rotate it before then.
   - Repository access: only `terraform-provider-terrifi`.
   - Repository permissions: Administration, read and write. Nothing else.
2. Wait until no HIL job is running, because `run.sh` recreates the supervisor, which kills an in-flight job.
3. On the runner VM, replace `ACCESS_TOKEN` in `~/github-runner/.env`, then run `./run.sh` there.
4. Under Settings, then Actions, then Runners, confirm the runner is listed as Idle.
5. Run a short manual HIL run twice, starting the second after the first finishes. The second run proves the runner can register again after a job:

   ```sh
   gh workflow run ci-hil.yaml --ref main -f test_filter='^TestAccFirewallGroup_portGroup$'
   ```

6. Revoke the old token.

### When the Controller Certificate Changes

UniFi OS Server can replace its certificate, for example on an upgrade. HIL jobs then fail with `x509: certificate signed by unknown authority`. Run `./rsync.sh` on the workstation to fetch the new certificate, which prints its subject, expiry, and SHA-256 fingerprint. Then run `./run.sh` on the runner VM to trust it.

### Testing Changes to the Routing

GitHub loads `pull_request_target` workflows from `main`, so changes to the approval gate and the Dependabot path only take effect, and can only be tested, after they merge.
On each PR, check both `CI - HIL` runs, one per event.

- **Same-repository PR:** open a PR from a branch in this repository that changes a Go file. Expect `HIL` to run in the `pull_request` run, and every job in the `pull_request_target` run to be skipped.
- **Dependabot:** comment `@dependabot recreate` on a Dependabot PR that changes Go files. Expect `HIL` to be skipped in the `pull_request` run. In the `pull_request_target` run, expect `Dependabot PR` to run without waiting for review, and `Fork PR approval` and `Fork PR` to be skipped. Confirm that the tests job's checkout logs the PR head SHA and that both cleanups check out `main`. This starts a hardware run, so wait until no other HIL run is using the hardware if you need a quick result.
- **Forks:** open a PR from a fork that changes a Go file. Expect `HIL` and `Dependabot PR` to be skipped and `Fork PR approval` to wait for review. Push another commit and expect the waiting run to be cancelled and a new one to wait for its own approval. Do not approve the run unless you also want to test the hardware run.
- **Docs-only PR:** open a PR that changes only Markdown outside `testing/hardware/terraform/`. Expect no `CI - HIL` run.

### Rotating the State Credentials

1. Create a new R2 API token in Cloudflare, scoped to the state bucket.
2. Update `TERRIFI_HIL_STATE_ACCESS_KEY_ID` and `TERRIFI_HIL_STATE_SECRET_ACCESS_KEY` in the repository secrets, and your local `testing/hardware/terraform/.env`.
3. Run a short manual HIL run to confirm the reset still works, then revoke the old token.

### If a Run Looks Malicious

1. Cancel the run. Stop the runner with `docker compose down` in `~/github-runner` on the runner VM.
2. Revoke the registration token, and create a new one.
3. Rotate the UniFi API key on the UniFi OS Server, and update `TERRIFI_HIL_TEST_UNIFI_API_KEY`.
4. Rotate the state credentials.
5. Rotate the heartbeat URL if a trusted run may have been affected.
6. Rebuild the runner from a clean state. Restore a Proxmox snapshot of the VM if one exists. Otherwise, remove the module cache with `docker volume rm terrifi-github-runner_goproxy-cache` and rebuild with `./run.sh`.
7. Review the repository's audit log, Actions runs, environments, policies, and runner list for changes. Check the UniFi controller's configuration and the Terraform state in R2 as well.