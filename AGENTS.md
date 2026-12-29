# LVX Deploy CLI agent guide

This is the shared guide for coding agents. Keep tool-specific instructions short and point here.
Read `../AGENTS.md` when present for the workflow across the CLI and website repositories.

Use **LVX Deploy** in prose, `lvx` for the command, and the actual names of identifiers such as
`lvx-auth`. AWS is the only implemented provider. The
[supported inference guide](docs/03-guides/supported-inference.md) defines the public contract.
Follow the [support expansion policy](test/qualification/policy.md#support-expansion) before
advertising new workloads, hardware, runtimes, or routes.

## Working locally

Follow [CONTRIBUTING.md](CONTRIBUTING.md) for scope and checks. Keep changes focused. External
contributors require maintainer approval before adding features or changing behavior. Maintainers
handle new providers, the provider abstraction, and large refactors.

Use the Go version listed in [`go.mod`](go.mod) or newer. Format changed Go files, copy the Apache
2.0 header into new ones, and test behavior changes. Use injected fakes for AWS clients. End-to-end
tests in `test/e2e/` run the CLI in temporary directories. Run the offline checks from the
repository root.

```bash
go build ./...
NO_COLOR=1 go vet ./...
env -u LVX_E2E_AWS NO_COLOR=1 go test ./... -count=1 -timeout 20m
```

Never start live AWS work without explicit authorization. For an authorized qualification run,
follow the [credential lookup procedure](test/qualification/runbook.md#qualification-credentials).
Check `~/.config/lvx-deploy/qualification.json` before asking for setup. Never print credentials or
commit project files, secrets, or raw logs.

## Changing the CLI

- Keep Cobra handlers in `cmd/` thin. Start with [the factory](internal/command/factory.go) and
  `internal/domain/components/<kind>/` for shared component commands. Check
  [the command reference](docs/05-references/commands.md) when changing flags.
- Match local conventions. Choose names that read naturally at the call site. Import leaf packages
  directly and avoid pass-through wrappers or one-field constructors unless they validate,
  normalize, or preserve a real module boundary.
- Keep validation in `internal/validation/`. On edit, check optional pointers before validating.
  [RuntimeRef](internal/validation/runtime.go) validates catalog references. Runtime resolution
  selects the default or resolves `latest` and pins a concrete version and digest in the image plan.
- Route all CLI output through [internal/clioutput](internal/clioutput/). Use `Document` for layout,
  `StreamWriter` for progress, `CompactPage` for slow reads, and the presenter for messages and
  confirmations. Use `WarnNotice` or `InfoNotice` for notices from deeper calls.
- Let shared helpers own block spacing, glyphs, and fixes. Avoid raw prints and manual blank lines.
  Mark errors already shown with `clioutput.Displayed`. Check the
  [output rules](internal/clioutput/enforce_test.go) and update affected golden tests.

## Plan, state, and recovery

[The repository layer](internal/repository/) reads and writes desired configuration in
`lvx-plan.yaml` and observed resources and journals in `lvx-state.yaml`. Keep their schemas in
`internal/types/plan` and `internal/types/state`. Import `internal/types/common` directly for shared
types. Never serialize the merged runtime `types.Project`. Before launch, change schemas, callers,
and tests together without migration shims or deprecated aliases.

- `on_deploy` records explicit intent and clears on success. Removing a component from the plan
  never requests deletion. State can still require retries without new intent.
- Keep operation selection in `internal/planner/` and presentation in `internal/plan/`. Preserve
  [apply, resume, and blocked sessions](internal/deploy/inflight/classify.go). The `--yes` flag
  cannot bypass a blocked session. See [deploy recovery](docs/03-guides/deploy-resume.md).
- Preserve teardown safeguards. Project deletion requires explicit intent and successful cleanup
  before removing local files. Respect `--keep-local-files`.

## AWS deployment

Use [DeployPlan](internal/deploy/orchestrator.go) for phase order and the
[deployment order reference](docs/05-references/plan-deploy-operation-order.md) for what users see.
Within `internal/deploy/providers/aws/`, start with the relevant resource package.

- Use [ResolveAWSProfile](internal/repository/aws_profile.go) for operator login and
  `internal/cloudbootstrap/` for the automation role. Keep local profiles out of state. Construct
  [regional clients](internal/deploy/providers/aws/clients/) for the target network or workload and
  inject narrow interfaces.
- Use [shared tags](internal/deploy/providers/aws/tags/). Scope audit and prune to managed resources
  with the current project ID. Check `internal/orphan/aws/` when changing resource ownership.
- Complete the network foundation before launching project workers. Workers stage models and build
  AMIs. Services boot from `image_id` without downloading models or pulling runtimes. The image's
  `instance_type` selects the build worker. The service's `instance_type` selects the fleet
  hardware.
- Preserve separate provisioning and readiness phases. Detaching from a watch leaves deployment
  running. Endpoints own public routes. Preserve DNS waits and
  [authenticated service cutover](docs/03-guides/endpoint-service-cutover.md).

### Journal steps

The descriptors in `internal/types/*_state_journal_steps_aws.go` own step metadata and sequences.
See the [service catalog](internal/types/service_state_journal_steps_aws.go) for an example.

1. Define a stable key and one descriptor. Bind execution and resource-specific readiness in the
   provider. A missing binding is an error. A false readiness result means the step must run.
2. Checkpoint partial resources before reporting a failure. Preserve the original error if recording
   it also fails. Keep in-flight and failed journals intact. Compact only settled operations.
3. Test binding coverage, operation and mode order, retries, and journal and plan output. Network
   plan order can differ from execution order. Handle compacted state without assuming step maps
   exist.

### Authentication and usage logs

Endpoints require authentication by default. [The sidecar](docs/04-advanced/lvx-auth-sidecar.md)
enforces API keys and per-instance limits. [AWS WAF](docs/03-guides/aws-waf-edge.md) filters traffic
at the edge. Keep secret values out of cloud manifests and user data. Workers and services resolve
Secrets Manager references at runtime.

The image builder compares `lvx-auth` binaries by SHA-256. Binary changes require rebuilding the
AMI. [Auth manifest revisions](internal/deploy/orchestrator_auth.go) advance automatically. Running
sidecars reload policy changes via SIGHUP or polling. Neither requires a manual version bump.

[Usage logs](docs/03-guides/inference-usage-logging.md) must never include prompts, responses,
bodies, credentials, client IPs, host headers, or query strings. Only report runtime-provided token
counts. Logging failures must never affect inference. Deploy creates the usage log group and manages
retention. Keep `logs:CreateLogGroup` off the instance role and omit `retention_in_days` from the
CloudWatch agent's usage entry.

## Versions

Ordinary builds report `0.0.0-dev`. For releases, maintainers tag the reviewed commit with
`vMAJOR.MINOR.PATCH` and run [`./scripts/build-release.sh`](scripts/build-release.sh) in a clean
checkout to build and verify the native CLI. The tag supplies the version. Never bump source
constants for a release.

Increase `BootstrapTemplateVersion` in the
[IAM template](internal/cloudbootstrap/template/aws-iam-bootstrap.yaml) when existing stacks require
updated permissions, trust policies, or stack parameters. A mismatch can require users to rerun
`lvx project bootstrap`. CLI releases, formatting, comments, and template or parameter descriptions
alone require no bump. Run `go run ./scripts/check-bootstrap-version HEAD` for local edits, or
replace `HEAD` with the branch's base commit. This check is local and read-only.

## vLLM release reviews

Follow the [release assessment](MAINTAINING.md#review-a-vllm-release) and the
[qualification skill](.agents/skills/qualify-vllm/SKILL.md). Review every stable release, including
skipped versions. Explain the benefit to users separately from the tests required. Draft a public
decision with a reason and next step for each version. Keep the
[release status](docs/03-guides/supported-inference.md#vllm-release-status) consistent with
maintainer decisions. Get authorization before posting, running AWS tests or promoting a runtime.

Keep lifecycle regression isolated. For approved compatibility rows, follow the
[shared campaign procedure](test/qualification/runbook.md#shared-compatibility-campaign). One runner
owns the project, budget and final teardown.
[Run to completion](test/qualification/runbook.md#confirm-the-work-window) by default. Confirm a
spending ceiling or explicit uncapped approval and an independent cleanup reserve. Set a work
deadline only when requested. Never shorten it to match a forecast or credential expiry. Use
[operator controls](test/qualification/runbook.md#control-an-active-run) for an authorized abort or
pause. Distinguish a verified pause from a
[savepoint awaiting verification](test/qualification/runbook.md#recover-a-completed-step). Only hold
unverified resources with separate approval. Verify teardown or report continuing charges.
[Plan four zones or all three](test/qualification/runbook.md#choose-qualification-zones) and confirm
build concurrency and CPU staging. Use one deploy per batch except for
[verified pre-launch capacity retries](test/qualification/runbook.md#retry-image-worker-capacity).
Use automatic scheduling by default. Test one service at a time after the first batch verifies.
Allow one later build during single-instance checks within approved limits. Verify worker
termination before scaling. Stop if setup, staging or a build fails, or a row cannot restore the
verified baseline. Keep unattempted rows marked `NOT RUN` and report cleanup separately. Never chain
isolated AWS scenarios in a shared project. On failure or pause,
[review the evidence](test/qualification/runbook.md#diagnose-a-qualification-failure) and recommend
a next action with confidence, cost and applicable recovery options.

## Documentation and qualification

- Follow the [documentation writing style](CONTRIBUTING.md#documentation-writing-style). Make
  commands, defaults, and constraints easy to find. Keep warnings next to the relevant action and
  preserve exceptions and support boundaries.
- Update user guides with behavior changes. Keep contributor guidance in `CONTRIBUTING.md`. Run the
  [documentation checks](CONTRIBUTING.md#documentation). Before removing completed plans, preserve
  shipped behavior in guides, decisions near the code, findings in results, and open work in issues.
- The website imports `docs/index.md` and numbered folders under `docs/`. Never edit generated
  copies. When changing public guides, run `pnpm docs:sync`, `pnpm test`, and `pnpm build` in
  `../lvxdeploy.com/`. Local sync includes uncommitted edits. For authorized publication, push the
  reviewed CLI commit, pin its full SHA in the site's `docs-source.json`, and run
  `pnpm build:release`.
- Follow the [retention policy](test/qualification/policy.md#results-and-retention). Update one
  summary per runtime version or the shared
  [feature coverage](test/qualification/results/feature-coverage.md). Preserve failures,
  corrections, decisions, and cleanup exceptions. Include tested revisions and binary hashes in the
  summary. Keep raw evidence, private paths, and archive checksums outside the checkout. Follow the
  [runbook](test/qualification/runbook.md#original-evidence). Never add per-run reports. New
  document categories require maintainer approval.
- Publish only successful combinations in
  [tested deployments](docs/05-references/tested-deployments.md). Link existing guides. A passing
  run alone grants neither release approval nor runtime promotion.
