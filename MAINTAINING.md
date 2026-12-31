# Maintaining LVX Deploy

Use this guide to manage the repository, decide which vLLM releases to recommend, and publish
reviewed changes. For development setup, local checks, and pull request scope, see
[CONTRIBUTING.md](CONTRIBUTING.md).

- **Repository administration**
  - [GitHub settings](#check-github-settings-and-workflows)
  - [Security reports](#handle-a-security-report)
- **Runtime qualification**
  - [vLLM release review](#review-a-vllm-release)
  - [AWS tests](#run-aws-qualification)
  - [Default selection](#decide-whether-to-change-the-default)
  - [New support](#expand-inference-support)
- **Releases and publishing**
  - [Community build fixes](#publish-community-build-fixes)
  - [CLI release](#prepare-a-cli-release)
  - [Website documentation](#publish-user-documentation)

## Repository administration

### Check GitHub settings and workflows

Check these settings when setting up the repository or handing it over to another maintainer.

- **Pull requests.** Verify that a pull request runs [go-test](.github/workflows/test.yml) and
  [docs](.github/workflows/docs.yml) before requiring both checks in the default branch rules. Keep
  live AWS tests disabled in pull request CI.
- **Security.** Enable private vulnerability reporting and verify the
  [reporting flow](SECURITY.md#report-a-vulnerability-privately).
- **vLLM notifications.** Enable Actions and Issues. Set the repository variable
  `LVX_VLLM_MAINTAINER` to a GitHub login or `org/team` without `@`. Follow the
  [notification setup](qualification/runbook.md#enable-github-notifications) to preview issues and
  enable email. Update the variable when ownership changes or remove it to pause the watcher.

### Handle a security report

Follow [SECURITY.md](SECURITY.md). If someone requests a security contact in a public issue, provide
a private channel before asking for details. Keep the investigation and reproduction details
private. Coordinate the fix and disclosure with the reporter.

## Runtime qualification

### Review a vLLM release

#### Why we track vLLM releases

vLLM
[aims to release every two weeks](https://docs.vllm.ai/en/latest/contributing/release_process/).
Users can select a new release with `--runtime vllm@latest` before we recommend it. Existing images
keep their pinned version and digest.

Review each stable release, including patches. Aim to detect releases within a day, assess them
within three days and start qualification within a week when justified. Aim to qualify one candidate
a month when upstream is active and keep the default within one stable release of upstream. These
are planning targets. They never override the checks or authorize spending.

If a newer release arrives during qualification, review it separately. Finish the current candidate
unless a relevant fix or regression changes the decision. If you skip a version, include its changes
in the comparison from the recommended default to the next candidate.

An upgrade can affect [version-specific serving settings](internal/catalog/inference-configs.yaml).
For example, [Qwen3.5 9B failed to start on an L4](docs/03-guides/supported-inference.md#runtime)
until we limited vLLM 0.34.0 to 128 active sequences. Changing only the default can leave a model
without a required setting or cause the CLI to reject it before the build.

#### From notification to local review

Once [configured](#check-github-settings-and-workflows), the
[GitHub Actions watcher](.github/workflows/vllm-releases.yml) checks daily for stable releases newer
than the [recommended default](internal/catalog/runtimes.yaml). Once the container digest is
available, it opens a tracking issue and mentions the maintainer.

To start the review in Codex, open the CLI checkout and enter this in **Codex chat**. Replace
`0.36.0` with the version from the tracking issue.

```text
$qualify-vllm 0.36.0
```

This invokes the [repository skill](.agents/skills/qualify-vllm/SKILL.md) for local review and
candidate preparation. Live AWS tests require separate approval. For other coding agents or manual
commands, see the [qualification runbook](qualification/runbook.md#prepare-a-candidate-locally).

Whichever method you use, check the following before deciding on live tests.

1. Compare upstream changes since the recommended version. Look for fixes users require, new models,
   and changes that could break a build or alter API responses. If you find a potential
   vulnerability, [handle it privately](#handle-a-security-report).
2. Verify that the campaign pins the requested version and that the offline checks ran.
3. Compare the resolved digest with the issue and review the results for each model family.

#### Decide whether to run live tests

**Would users benefit?** Prioritize a fix for a known deployment failure, a requested model or a
meaningful reduction in GPU requirements or cost. Several smaller improvements to startup,
reliability or performance on supported hardware can also justify testing. If deferring would put
the default more than one stable release behind, prioritize the newest suitable candidate. Document
the reason if you still defer. Changes limited to unrelated hardware or workloads rarely justify AWS
spending on their own. Assess security fixes immediately and
[handle sensitive details privately](#handle-a-security-report). Route new workloads through
[support expansion](#expand-inference-support).

**What could break?** Compare the entire change since the default, including LVX Deploy changes.
Check every model family offline. Use the
[runtime promotion policy](qualification/policy.md#runtime-promotions) to map affected behavior to
live tests. Record one recommendation.

| Recommendation     | When to use it                                                            | Next action                                                                             |
| ------------------ | ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| Defer              | Limited benefit, or a newer candidate covers the same need                | Explain why, link the successor if applicable and say what would reopen the review.     |
| Investigate        | A digest changed, a check failed or evidence is missing                   | Identify the blocker. Resolve it and repeat offline checks before requesting AWS tests. |
| Qualify            | Offline checks pass and the impact is understood                          | Propose the representative suite plus any affected configurations.                      |
| Full qualification | Offline checks pass and changes affect all families or cannot be isolated | Propose every configuration in the pinned campaign.                                     |

A failed offline check can justify **Investigate** with a provisional full suite. It cannot justify
starting that suite. A failed or blocked candidate can also be deferred if the reason is recorded.

#### Make each decision visible

Use the release tracking issue for the dated assessment. Include the user impact, offline results,
selected tests and reasons, cost estimate or missing inputs, and next action. Distinguish a proposal
from the maintainer's decision. If no issue exists, check the
[watcher setup](qualification/runbook.md#enable-github-notifications) and prepare the text locally.

Keep the [public release status](docs/03-guides/supported-inference.md#vllm-release-status) current
when a review starts, a version is deferred or the default changes. Link the corresponding issue
when available. Keep the default and newer versions visible. Older decisions stay in the issues.
When deferring, close the issue with a reason and a condition for reconsideration. For example,
“We're testing the newer release because it includes the same fixes. We'll revisit this version if
the newer one blocks a supported workload.”

### Run AWS qualification

**Live tests incur AWS charges.** Before any AWS work,
[freeze the scope](qualification/runbook.md#freeze-the-scope) and obtain explicit authorization for
the candidate, account, profile, region, resource limits, time, spending, and cleanup owner. A
tracking issue or previous run grants no authorization.

Start new shared campaigns with the
[maintainer command](qualification/runbook.md#run-a-supervised-campaign). Keep the release watcher
separate from the local campaign monitor.

1. Check the [credential locator](qualification/runbook.md#qualification-credentials). Keep
   credentials and project files private.
2. Follow [configuration and preflight](qualification/runbook.md#configure-and-preflight). Select
   the exact manifest and [test mode](qualification/policy.md#qualification-modes). Run the
   lifecycle regression in its own disposable project. For compatibility, approve a set of rows in
   order, a spending policy and a fresh project for the
   [shared campaign](qualification/runbook.md#shared-compatibility-campaign).
3. Approve worker limits and any shared CPU staging. Use automatic scheduling within the GPU and
   vCPU ceilings. Test one service at a time after the first batch verifies. A later build can run
   during single-instance checks. Verify worker termination before scaling.
   [Watch the run](qualification/runbook.md#watch-a-qualification) in a second terminal.
   [Capture results](qualification/runbook.md#execute-and-capture) and timings for each batch and
   row. Verify the shared network, model pins, runtime cache and exact remaining images after each
   reset. Keep isolated runs available for reproduction.
4. [Verify final cleanup](qualification/runbook.md#cleanup-and-disposition) for each project. A
   failed prerequisite blocks the group. Record unattempted rows as `NOT RUN`. Unverified teardown
   leaves the campaign open.
5. Update the [qualification records](qualification/README.md) using the
   [results template](qualification/result-template.md). Preserve failures, corrections, and cleanup
   exceptions. Keep raw evidence outside the checkout.

### Decide whether to change the default

[Review the completed qualification](qualification/runbook.md#review-a-completed-qualification).
Check earlier revisions and inherited workarounds against what a new image will actually use.

- **A required check failed, was blocked, or did not run.** Keep the current default. Record the
  gap, resolve outstanding cleanup, and decide whether to retry or defer. If deferring, explain what
  would prompt another review in the tracking issue.
- **All required checks and cleanup passed.** Link the results in the issue and request separate
  maintainer approval for the exact candidate. After approval, update the default, tests, CLI help,
  and user guides together.

### Expand inference support

A runtime upgrade can make new workloads possible. Each change to the
[public support contract](docs/03-guides/supported-inference.md) requires its own review. Follow the
[support expansion policy](qualification/policy.md#support-expansion) for a new workload, hardware
class, runtime, or API route. Record the approved scope and evidence. Add only successful
combinations to [tested deployments](docs/05-references/tested-deployments.md) and keep website
claims within that scope.

## Releases and publishing

### Publish Community build fixes

The [update source](internal/inferencefix/community.go) is intentionally unset before launch. Until
both the repository and public key are compiled into the CLI, image addition uses the bundled
catalog and `lvx ic update` reports that updates are unavailable.

#### Enable automatic catalog revisions

Revision management works offline and independently of the public update source. The local hook and
GitHub check are separate opt-ins. Neither signs or publishes a catalog.

1. To enable the [tracked hook](scripts/hooks/pre-commit) in one checkout, first check for custom
   hooks. Changing `core.hooksPath` redirects **all** hooks in this checkout. If you already use
   other hooks, integrate the catalog command into your existing pre-commit hook instead. The
   tracked hook retains the Go license check and requires `addlicense` for Go changes.

   ```bash
   git config --local core.hooksPath scripts/hooks
   ```

2. Once the first versioned catalog is on `main`, set the GitHub Actions repository variable
   `LVX_CATALOG_REVISION_CHECK` to `true`. The
   [read-only check](.github/workflows/catalog-revision.yml) compares a pull request's merge result
   with its base and a push to `main` with the previous tip. Verify a pull request runs
   `catalog-revision` before making it a required check.

Stage the changes you intend to commit. The hook compares the staged `build_fixes` with `HEAD`.
Adding, removing or changing a fix, including its automatic status, increments `catalog_revision`
once. Comments, formatting and model-rule changes alone leave it unchanged. The hook updates only
the revision line in the index and working copy. It preserves a higher revision, including when you
retry a commit. Review the staged diff if the commit is interrupted.

Without the hook, run these commands from the repository root after staging your edits.

```bash
go run ./scripts/catalog-revision bump
go run ./scripts/catalog-revision check
```

If another branch used the same revision, reconcile both sets of fixes against the latest
`origin/main` and stage the result. Keep at least the base revision, then run
`go run ./scripts/catalog-revision bump origin/main` and
`go run ./scripts/catalog-revision check origin/main`. The check rejects decreases and different
fixes at the same revision. It accepts a larger increase across several commits.

#### Set up the release channel once

1. Choose the public GitHub repository. Protect a dedicated `community-v1` branch and restrict who
   can publish to it. Clients request only `community-v1.yaml` from the root of that branch.
2. On the signing machine, choose a private, backed-up directory **outside the checkout**. On Unix,
   generate the Ed25519 key once with the command below. The tool creates a new owner-only seed file
   and prints the public key assignment. Never commit, upload or paste the seed.

   ```bash
   go run ./scripts/community-catalog keygen "$HOME/.config/lvx-deploy/community-signing.key"
   ```

3. Set `CommunityRepository` to `OWNER/REPO` and `CommunityPublicKey` to the printed public key in
   [the update source](internal/inferencefix/community.go). Review those values independently. Build
   and distribute the CLI with this trust anchor. Changing either value requires another CLI
   release.

#### Prepare each update

1. Review the fix and its evidence in [the catalog](internal/catalog/inference-configs.yaml). Pin
   the model revision, runtime digest and failed build instance. Keep one change per fix. Require
   explicit review for `automatic: true`. Hardware changes are always suggestions. Use the
   [revision hook or manual command](#enable-automatic-catalog-revisions) before committing. To
   revert a fix, publish the previous entries at a higher revision.
2. Run the [offline checks](CONTRIBUTING.md#working-locally) on the reviewed commit. From that
   checkout, sign a complete snapshot into a fresh directory outside the repository.

   ```bash
   output_dir=$(mktemp -d)
   go run ./scripts/community-catalog sign "$HOME/.config/lvx-deploy/community-signing.key" "$output_dir/community-v1.yaml"
   ```

3. Review the output. The tool verifies it against the configured key and includes only build fixes,
   the schema version and catalog revision. It never publishes. Copy the file byte for byte to the
   protected branch and publish through the reviewed release process. Line-ending or formatting
   changes invalidate the signature.
4. With a configured CLI, run `lvx ic update` and inspect `lvx ic list` and `lvx ic show <id>`.
   Confirm the revision and automatic or suggested status. The CLI rejects unknown model rules,
   incompatible schemas, managed arguments and older revisions. Keep referenced model rules
   compatible with the receiving binaries. Ship serving-policy changes with the CLI.

### Prepare a CLI release

#### Verify the candidate

1. Choose the reviewed commit. Run the [offline checks](CONTRIBUTING.md#working-locally) and
   [documentation checks](CONTRIBUTING.md#documentation). Review which qualification results apply
   to this commit and record any required reruns or justified reuse.
2. If the [IAM bootstrap template](internal/cloudbootstrap/template/aws-iam-bootstrap.yaml) changed,
   run `go run ./scripts/check-bootstrap-version "$BASE_SHA"` with the branch's base commit.
   Increase `BootstrapTemplateVersion` when existing stacks require new permissions, trust policies,
   or parameters. A CLI release alone requires no template change.

#### Rehearse a release

Run [Release candidate](.github/workflows/release.yml) manually on a branch. Pull requests that
change the packaging workflow or build scripts also run this check. Each runner uses a local
`v0.0.0` tag for an untagged commit. Rehearsals leave remote tags and releases unchanged.

Each build runs on its target host (macOS ARM64, macOS AMD64 or Linux AMD64). The
[packaging script](scripts/package-release.sh) extracts the archive outside the checkout, checks the
license, notices and binary, then runs `lvx version` and initializes a local project without Go on
`PATH`. Download the `release-assets` workflow artifact and run `shasum -a 256 -c SHA256SUMS` in the
extracted directory. Rehearsal artifacts are for testing only.

#### Review the draft

Pushing an approved `vMAJOR.MINOR.PATCH` tag on a commit reachable from `main` starts the native
builds and runs the offline Go and documentation checks. After all three archives pass, a separate
job with release write access creates a **draft** on GitHub. Manual runs never create drafts.

Review the tag, commit, release notes, three archives, and `SHA256SUMS` before publishing. Use the
exact reviewed archives for the [Homebrew tap](https://github.com/lvx-deploy/homebrew-tap). Verify
the public installation on each advertised platform before updating the installation guide.

#### Tag and build the CLI locally

Once approved, tag the reviewed commit with exactly one release tag of the form
`vMAJOR.MINOR.PATCH`. The tag supplies the version. Ordinary builds report `0.0.0-dev`.

From a clean checkout at that tag, run the [release build](scripts/build-release.sh).

```bash
./scripts/build-release.sh
```

Check the version, commit, build time, sidecar SHA-256, and native binary path under `dist/`. The
script builds the CLI for the host platform and embeds Linux AMD64 `lvx-auth` from the same
checkout. Use the script for each release host. Ordinary `go build` produces a development CLI that
compiles the sidecar during deployment.

Keep `THIRD_PARTY_NOTICES.txt` beside each native binary. The build collects licenses and notices
for the CLI and its embedded sidecar and records the CLI's SHA-256 in the file. Review the notices
when dependencies change. Include the matching notices and [project license](LICENSE) in each
release archive.

Before advertising a download, verify the
[installation instructions](docs/04-advanced/build-from-source.md) and distribution channel. Test
the installed binary outside the checkout with Go absent from `PATH`. During an authorized AWS
qualification, verify that preflight passes for a pending image build and the staged sidecar matches
the digest from the release script. Publishing the tag and distributing the binary are separate
steps.

### Publish user documentation

#### Preview local changes

Edit [the docs index](docs/index.md) and numbered folders under `docs/` in this repository. Keep
maintainer procedures here and in the linked runbooks. Run the
[documentation checks](CONTRIBUTING.md#documentation). For public guide changes, run the following
from the sibling `lvxdeploy.com` checkout. Local sync includes uncommitted CLI edits.

```bash
pnpm docs:sync
pnpm test
pnpm build
```

#### Propose a website update

[Propose website docs](.github/workflows/website-docs.yml) runs when public guides change on `main`.
It pins the latest guide commit in the website’s `docs-source.json` and opens or updates one pull
request. The first run also picks up unpublished guides. No CLI tag is required.

- **Setup.** In the CLI repository, set the Actions secret `WEBSITE_DOCS_TOKEN` to a fine-grained
  token owned by `lvx-deploy` with access only to `lvx-deploy/lvxdeploy.com`. Grant read and write
  access to **Contents** and **Pull requests**. Renew the secret before the token expires.
- **Review.** Check the linked CLI comparison and the website build. Later guide changes update the
  same PR until it merges. Wait to merge if the guides describe unreleased behavior.
- **Recovery.** Run the workflow manually on `main` to preview the selected commit. Select **Open or
  update the website pull request** to apply it. Reserve the website branch `automation/cli-docs`
  for the workflow. It replaces its own pin commit on the latest website `main` and stops if it
  finds unrelated edits. Make guide corrections in the CLI repository.

#### Verify the published source

1. Check the website PR’s `docs-source.json` against the reviewed CLI commit. For a manual update,
   set `ref` to the full public CLI commit SHA in a website branch.
2. Run `pnpm test` and `pnpm build:release` in the website checkout to verify the pinned remote
   source.
3. Check the affected pages and sidebar before submitting the website change. Keep generated copies
   out of the PR. Follow the website repository's README for access and deployment details.
