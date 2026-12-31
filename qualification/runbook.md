# Running qualification checks

Use the [qualification policy](policy.md) to choose assertions and promotion requirements. This
runbook covers execution; [results](README.md) record outcomes. Ordinary tests skip AWS mutation.

## Review a vLLM release

### Enable GitHub notifications

The [watcher](../.github/workflows/vllm-releases.yml) runs on the default branch at 16:23 UTC daily.
It skips the job until you configure a recipient. Enable GitHub Actions and Issues, then open
**Settings → Secrets and variables → Actions → Variables**. Create the repository variable
`LVX_VLLM_MAINTAINER` with one GitHub login or `org/team` slug, without the leading `@`. Remove it
to pause the watcher. For email, enable **Participating** emails in
[GitHub notification settings](https://github.com/settings/notifications).

Under **Actions → Watch vLLM releases → Run workflow**, choose the default branch. Leave **Create
missing release issues** unchecked to preview the issue text. Scheduled checks publish automatically
once configured. The first check includes all stable releases newer than the
[catalog default](../internal/catalog/runtimes.yaml), including patches.

For each release with a resolvable container digest, the workflow opens one issue and mentions the
recipient. It uses the built-in GitHub token and anonymous Docker Hub access. It skips drafts,
prereleases and existing bot issues, including closed ones. Keep the hidden release marker when
editing an issue. If the registry lookup fails, the run reports the failure and the next check tries
again. The watcher has no AWS or AI step.

### Prepare a candidate locally

Use the Go version listed in [`go.mod`](../go.mod) or newer and an authenticated GitHub CLI (`gh`).
Replace `0.36.0` with the version from the issue. You can run the commands yourself or use a coding
agent with access to the checkout.

**With a coding agent**, give it this prompt from the repository root. For a read-only assessment,
ask it to skip changes and campaign preparation.

```text
Follow .agents/skills/qualify-vllm/SKILL.md for vLLM 0.36.0.
Review compatibility, prepare the candidate, and run offline checks. Stop before AWS.
```

The [shared skill](../.agents/skills/qualify-vllm/SKILL.md) contains the review instructions. In
Codex, the shortcut is `$qualify-vllm 0.36.0`. [Gemini CLI](https://geminicli.com/docs/cli/skills/)
and [Cursor's editor](https://cursor.com/docs/context/skills) can discover `.agents/skills/`.
[Claude Code](https://code.claude.com/docs/en/skills) looks in `.claude/skills/` for project skills.
Use the prompt above in Claude Code or whenever the skill doesn't appear automatically.

**Keep drafts separate from passing campaigns.** Use a clean, disposable checkout of the candidate
for the first comparison. The offline test discovers every campaign in its directory, so an
unresolved draft will also fail normal CI. Retain the draft outside the main checkout while
investigating. Reuse its exact inputs when testing fixes. Track the reviewed manifest with the
candidate before live work.

**For manual preparation**, run these commands from the repository root. The first reads GitHub and
Docker Hub and creates a draft under [campaigns](campaigns/). It copies the default campaign's rows
and dependency pins, sets a new campaign ID, version and digest, and refuses to overwrite an
existing file. Set `VERSION` to the numeric release under review, newer than the current default.
For an existing campaign, skip preparation. The second command checks all vLLM campaigns offline.

```bash
go run ./scripts/qualify-vllm prepare "$VERSION"
env -u LVX_E2E_AWS NO_COLOR=1 go test ./test/e2e -run '^TestWorkloadImageMatchesCampaignExpectations$' -count=1
```

Compare the digest with the issue and investigate any change. Review upstream changes since the
baseline, including GPU requirements, entrypoint flags, model loading, tokenizer dependencies, chat
templates and streaming. Check the inherited settings against the actual model metadata. The offline
check uses synthetic metadata. A mismatch identifies an integration to review before spending money.
A match alone says nothing about whether the container starts on the target GPU.

Preserve existing pins and unknown-version safeguards. Run the
[offline checks](../CONTRIBUTING.md#working-locally) with live AWS disabled. Record which revision
and campaigns each check covered. Classify the result with the
[release assessment](../MAINTAINING.md#decide-whether-to-run-live-tests) and draft the
[issue update](../MAINTAINING.md#make-each-decision-visible). Record failures even when deferring.
For an approved live row, set `LVX_E2E_AWS_WORKLOAD_MANIFEST` to the reviewed tracked filename, such
as `vllm-0.36.0.json`. Keep the default unchanged pending separate promotion approval.

## Review a completed qualification

Start offline in the active checkout. Replace `0.36.0` with the tested version. To review a
completed campaign with the skill, ask `$qualify-vllm review 0.36.0 for promotion, offline only`.
For the underlying evidence, run the following command.

```bash
python3 -B qualification/scripts/qualification_queue.py 0.36.0 --json
```

1. Compare the [queue](#review-the-qualification-queue) with the
   [required coverage](policy.md#runtime-promotions) and the [runtime summary](README.md). Check
   each required row, lifecycle coverage, privacy review, teardown, direct inventory and archive
   verification. Trace cleanup warnings to their attempts and any independent follow-up. Preserve
   the original failure. Resolve missing evidence before scheduling another deployment.
2. Identify the proposed CLI commit, manifest hash, runtime tag and digest. Compare each passing
   revision with that commit using `git diff TESTED_SHA CANDIDATE_SHA`. Review changes to image
   resolution, build and service behavior, authentication, cleanup and test assertions. Record why
   each earlier pass applies or which checks need repeating. Investigate digest drift before reuse.
3. Record the coverage and outstanding decisions in the existing
   [version summary](result-template.md#decision-and-next-action). Keep the qualification result,
   recommendation and maintainer decision separate.

### Review inherited settings

Compare the previous [model rules and build fixes](../internal/catalog/inference-configs.yaml) with
the candidate manifest and generated image arguments. Check the new image path with the candidate
runtime and no manual workaround. Identify which settings came from the campaign, which the CLI
supplies and which vLLM chooses. Check for matching Local or Community fixes that could silently
reapply an omitted argument. A test of the runtime default must establish that the effective command
really omitted the argument.

For each difference, apply the [evidence policy](policy.md#evidence-for-inherited-settings). Use
existing exact evidence first. If a live comparison is necessary, propose an isolated test. Keep the
model revision, runtime digest, GPU, context and other arguments fixed. Vary only the setting under
review. Verify the effective command and rule source. Preserve the original campaign and its passing
results. **Obtain fresh [approval](#freeze-the-scope) before any AWS work.** Verify
[cleanup](#cleanup-and-disposition) even if the diagnostic fails or stops early.

- **Build and serving pass without the override.** Record startup, authenticated inference and
  cleanup. Leave the new runtime free of that automatic fix for the tested combination.
- **Startup fails without a previously verified workaround.** Compare the effective inputs with the
  passing candidate build under the [evidence policy](policy.md#evidence-for-inherited-settings). If
  the cause is unknown but the comparison qualifies, record the observed symptom. Skip another
  failure reproduction. If the failure signature is available, preserve it.
- **The comparison is inconclusive.** Investigate differences, conflicting results or missing
  inputs. Capacity, credentials and incomplete cleanup cannot establish a need for a runtime fix.

Test exact matching, near misses, explicit overrides and removal offline. For a retained setting,
use a fresh image with an empty Local catalog, the bundled Community catalog and the pinned
candidate runtime. Omit the flag under review. Verify the automatic notice, requested and resolved
plan, build inputs and generated command. Require authenticated inference and verified teardown
before promotion. Keep this check separate from the original campaign.

For example, both 0.36.0 Qwen 9B rows set `max-num-seqs=128` explicitly. To verify the
[retained L4 limit](results/vllm-0.36.0.md#qwen-9b-scheduler-on-l4), pass only `max-model-len=8192`
on `g6.2xlarge` and check that the CLI adds 128. The
[0.34.0 recovery test](#inference-catalog-recovery) expects a specific failure. Testing Gemma on L4
is a separate hardware experiment while the recommendation stays on L40S.

### Change the recommended runtime

1. Draft a [tracking issue update](../MAINTAINING.md#make-each-decision-visible) with the results,
   unresolved risks, workaround decisions and next action. If required checks or cleanup remain
   unresolved, keep the current default. Otherwise request explicit maintainer approval for the
   candidate commit, runtime tag and digest, proposed behavior and scope of public claims.
2. After approval, update `default_tag` in the [runtime catalog](../internal/catalog/runtimes.yaml),
   matching model rules and any approved fixes. Update CLI help, warnings, examples and tests. Check
   omitted runtime selection and bare `vllm`, explicit older versions, `latest`, unknown versions
   and existing pinned images. Preserve historical manifests, measurements and fixes.
3. Update [release status](../docs/03-guides/supported-inference.md#vllm-release-status) and
   [tested deployments](../docs/05-references/tested-deployments.md) for the approved combinations.
   Rerun [the offline campaign test](#prepare-a-candidate-locally) against the existing manifests,
   the [offline suite](../CONTRIBUTING.md#working-locally),
   [documentation checks](../CONTRIBUTING.md#documentation) and
   [website preview](../MAINTAINING.md#preview-local-changes). Review the final diff for changes
   that invalidate evidence or exceed approval. Record the decision and any required retests.
4. Prepare the PR with the evidence and limitations. Release and publication need separate
   authorization. Follow [CLI release](../MAINTAINING.md#prepare-a-cli-release) and
   [website publication](../MAINTAINING.md#verify-the-published-source) procedures. Verify the
   distributed CLI and Homebrew installation before announcing availability. With permission, link
   the shipped release and close the tracking issue.

## Freeze the scope

Record the explicitly authorized account/profile/region, disposable project, model/runtime pins,
maximum resources and vCPUs, spending choice, cleanup reserve, owner and any time limit. A previous
run's identity, budget, or permission is not authorization for a new run. Run offline
tests/build/vet, freeze a clean reviewed candidate, and retain source and binary hashes. A reviewed
diagnostic patch must be disclosed and does not replace the final clean-candidate gate.

Use the [private workspace](#find-a-qualification-project) to keep each project exactly one
directory below `.lvx-deploy/live/` in its frozen checkout. Choose a
[qualification mode](policy.md#qualification-modes) before preparing the plan.

- **Isolated row.** Prepare only the pending pinned image and credentials expected by
  [the isolated scenario](../test/e2e/workload_matrix_aws_test.go). It owns provisioning and
  teardown. For `regression`, include the pinned
  [Qwen2.5 7B CPU staging fixture](../test/e2e/workload_failure_helpers_test.go) in the approval
  alongside the 0.5B serving model. The staging test interrupts a CPU worker and retries the
  download.
- **Shared campaign.** Prepare credentials only. Follow the
  [campaign steps](#shared-compatibility-campaign) below. Do not launch isolated tests against this
  project. The campaign owns the network, bounded image builds, sequential service tests and final
  teardown.

Check the planned image against the campaign row, including `max_model_len` and `max_num_seqs`.
Supply a nonzero sequence limit explicitly if the selected build has no matching automatic fix. For
example, [vLLM 0.34.0 build fixes](results/vllm-0.34.0.md#build-fixes) explains why `general-g5`
requires an explicit `--runtime-arg max-num-seqs=128` to reproduce the reviewed configuration.

## Run a supervised campaign

Use [qualify](qualify) for a new shared campaign. The command belongs to maintainers. It ships
separately from the public CLI. Run these examples from the repository root. Start with a clean
checkout and a populated local Go module cache. Preparation uses no AWS credentials.

```bash
./qualification/qualify prepare 0.36.0
./qualification/qualify watch
./qualification/qualify status --attempt "$ATTEMPT"
```

Copy the printed attempt ID into `ATTEMPT`. The queue reports earlier passes for review. Specify
`--rows gemma,large,llama` to select that exact order and `--candidate REV` to freeze another CLI
revision. The runner always comes from the clean checkout. Both revisions must contain identical
campaign bytes. The private `identity.json` binds the runner, CLI, sidecar, model pins and runtime
digest. Preserve both checkouts and use the original runner for every continuation.

The supervisor uses one build worker and tests each service before building the next image. Gemma
goes first by default when pending. A capacity rejection after a sibling launches can leave the CLI
session blocked. Never replay a partial batch. A confirmed zero-launch rejection keeps its retry
count and next eligible time through recovery. A fresh approved resume after exhaustion can begin
another retry schedule. Two service instances still overlap during scaling checks.

### Preview and approve

Read the [credential requirements](#qualification-credentials). Set `LVX_QUALIFICATION_ACCOUNT`
privately to the approved 12-digit account. The supervisor uses the configured profile and explicit
region. Review the candidate diff, earlier cleanup exceptions, gated model access, hardware,
noncompute costs and transfer allowance. The automatic price check covers EC2 compute. A human must
verify the rest of the envelope against regional prices before approval.

The following example previews the Virginia proposal offline. It grants no approval. The example
allows a public HTTP endpoint, disposable keys, synthetic traffic and one load generator. It
proposes uncapped spending, no work deadline and no retention. AWS has no hard billing stop.

```bash
scope=(--attempt "$ATTEMPT" --region us-east-1 --zones 4 --retention none
       --uncapped --hourly-cents 800 --fixed-cents 2000 --reserve-cents 2000
       --cleanup-minutes 120)
./qualification/qualify run 0.36.0 "${scope[@]}"
```

Choose `--ceiling USD` in place of `--uncapped` for an estimated cutoff. Add `--minutes MINUTES`
only for an approved deadline. Choose `--retention idle` only with separate approval for ongoing
idle costs. The `active` choice also requires approval for indefinite unverified or active SSO holds
with possible GPU and endpoint charges. The maintainer monitors costs during all holds. The preview
binds the private scope and checkpoint. After explicit approval, set `APPROVAL` to the preview hash
and repeat the exact command with both live gates.

```bash
LVX_E2E_AWS=1 ./qualification/qualify run 0.36.0 "${scope[@]}" --approve "$APPROVAL"
```

The supervisor checks the CLI and SDK identities, prices, quota, usage, offerings, image digest and
gated access before bootstrap. It records its heartbeat in `status.json` and its own events in
`progress.jsonl` beside `workspace.json`. A stale heartbeat grants no permission to retry. Use
`watch --attempt "$ATTEMPT" --events` to see the merged timeline. If the command stops, inspect the
current project, checkpoint, inventory and cleanup owner before continuing.

### Controls and recovery

Use the full active work-window ID from status for requests. Confirm ongoing idle charges before
requesting a pause. Wait for a verified checkpoint. An abort requests teardown. Follow it through
[cleanup and disposition](#cleanup-and-disposition).

```bash
./qualification/qualify pause --run-id "$RUN_ID" --approve-idle-charges
./qualification/qualify abort --run-id "$RUN_ID"
./qualification/qualify extend --run-id "$RUN_ID" --until "$UNTIL"
./qualification/qualify raise --run-id "$RUN_ID" --usd "$NEW_TOTAL"
```

The last two commands preview a change. Repeat with `--approve` only after explicit approval.
Controls become available when the Go work window opens. Before that point, monitor bootstrap and
verify ownership after any interruption. Never start a competing writer.

Preview `resume`, `recover` or `cleanup` with the same scope options and no version argument. Use
`resume` for an idle pause and `recover` for an unverified savepoint after checking that the prior
writer stopped. Use `cleanup` with `--retention none` once teardown starts. Each continuation
requires fresh approval, its own preview hash and both live gates. If no valid checkpoint remains
after handoff, cleanup performs read-only checks. Investigate any remaining resources using the
original project and the [failure procedure](#diagnose-a-qualification-failure).

The AWS tag index can retain deleted resources. For instance, NAT gateway and snapshot tags, the
supervisor checks exact IDs in the same account and region. Only an absent resource, a terminated
instance or a deleted NAT gateway can clear that tag. The private archive retains the original
counts and the service-specific findings. Other tags, uncertain responses and nonempty direct
queries still block verification.

Review private inventory counts and the verified evidence archive. Confirm exact resource absence,
external cleanup and privacy separately. A clean inventory cannot turn a failed test or audit into a
pass. Keep the [original evidence](#original-evidence) and update the version summary before making
a release decision.

## Find a qualification project

For legacy workspaces and isolated scenarios, use the matching checkout and procedure below.

From the clean CLI checkout, prepare one private workspace per attempt with the
[workspace script](scripts/qualification_workspace.py). This local step freezes the current commit
and reserves an empty project directory. It makes no AWS calls and grants no approval. Choose one
example. Replace the version and ordered row IDs with the reviewed selection.

```bash
# Shared campaign
RUN=$(python3 qualification/scripts/qualification_workspace.py campaign 0.36.0 general-g5,general-g6)
```

```bash
# Isolated row
RUN=$(python3 qualification/scripts/qualification_workspace.py isolated 0.36.0 regression)
```

Open the printed folder under
`../qualification-evidence/vllm-<version>/<rows>/<UTC>-<commit>-<suffix>/`. Each fresh retry gets a
new folder. To [resume a paused campaign](#pause-or-resume-a-shared-campaign), keep the original
folder. Existing parent directories must be private and owned by you. Keep the entire folder
private, including logs and local project configuration.

| Open                              | What you’ll find                                                                  |
| --------------------------------- | --------------------------------------------------------------------------------- |
| `workspace.json`                  | Frozen commit, mode, ordered rows, project path and manifest hash                 |
| `manifest.json`                   | Exact copy of the tracked test matrix                                             |
| `project/`                        | Link to the working LVX Deploy project in the frozen checkout                     |
| `project/lvx-plan.yaml`           | Desired configuration after project initialization                                |
| `project/lvx-state.yaml`          | Observed resources and operation journals after bootstrap                         |
| `campaign.json` or `results.json` | Link to shared progress or isolated results once the runner writes them           |
| `evidence/work-window.json`       | Budget, cutoff, control requests and accepted deadline changes                    |
| `evidence/heartbeat.json`         | Runner liveness, region, last AWS check and optional cached SSO expiry            |
| `evidence/progress.jsonl`         | Timestamped campaign events or isolated workload steps                            |
| `evidence/<row>/progress.jsonl`   | Service steps for a shared campaign                                               |
| `logs/runner.log`                 | Private output from the launch commands below                                     |
| `evidence/`                       | Original results, diagnostics and numbered snapshots, including pre-cleanup state |

After checking that setup succeeded, switch to the frozen checkout. In Bash or Zsh, use `pipefail`
to preserve test failures when capturing logs.

```bash
: "${RUN:?Prepare the workspace first}"
cd "$RUN/candidate" || exit 1
export LVX_E2E_AWS_PROJECT_DIR="$RUN/candidate/.lvx-deploy/live/qualification"
export LVX_E2E_AWS_WORKLOAD_EVIDENCE_DIR="$RUN/evidence"
set -o pipefail
umask 077
```

Use the real project path above for preflight. Run the reviewed CLI from that directory for
`lvx project init`. After AWS approval, [check the work window](#confirm-the-work-window) before
running `lvx project bootstrap` and setting up credentials. Run the test commands from
`$RUN/candidate`. The workspace index records your selection. Supply the approval, identity and
budget controls separately. The workload runner checks the index against those project paths, the
candidate, manifest, mode and row order.

The verbose runner prints the project, plan, state, progress and evidence paths at startup and again
when the test exits. Build and workload step failures also print the checkpoint path. Open
`project/` to inspect the current files. Avoid edits and competing operations while the runner owns
the project. After teardown, use the numbered snapshots in `evidence/` to see the earlier resources.
Check the current `Pause` or [unverified savepoint](#recover-a-completed-step) in the original
`campaign.json`. Snapshots cannot restore deleted resources. The
[supervised recovery procedure](#inference-catalog-recovery) has its own workspace and watchdog.

## Qualification credentials

Check `~/.config/lvx-deploy/qualification.json` before asking for token setup. Keep the directory
private (`0700`) and locator file private (`0600`). A locator contains references, not credentials:

```json
{
  "aws_profile": "qualification-profile",
  "region": "approved-region",
  "dockerhub": { "username": "docker-user", "token_file": "/private/path/dockerhub-token" },
  "huggingface": { "token_file": "/private/path/huggingface-token" }
}
```

Token files must be current-user-owned regular files with `0600` or stricter permissions. Instead of
`token_file`, an entry may name `keychain_service` and `keychain_account` for a macOS
generic-password item. Omit Hugging Face when it is not required. The launcher prefers existing
`DOCKER_HUB_TOKEN` and `HUGGING_FACE_TOKEN`, otherwise loads the configured file/Keychain item only
into the child process. It supplies profile/region and rejects conflicts. It neither provisions
credentials nor authorizes AWS work. Never print values or use shell tracing.

Check the CLI role and a fresh SDK session against the approved account before launch. Track portal
and role renewals separately from the work deadline. If access will need renewal, plan how to
refresh it during the run and preserve cleanup access. Check renewal around session expiry and after
long phases. If renewal fails, request sign-in promptly and recheck both access paths. Follow
[SSO recovery](#pause-or-resume-a-shared-campaign) if access is lost.

### Confirm the work window

**Run to completion by default.** For a shared campaign or isolated workload, approve the rows,
resource limits, spending choice and separate cleanup reserves. Set the start time immediately
before bootstrap or continuation. Leave both optional deadline variables unset. Use runtime
forecasts for planning. Never skip a row or start teardown based on a forecast or cached credential
lifetime.

Before spending, compare the [workload variables](#configure-and-preflight) with the approval. For
completion mode, run the local check in the prepared environment.

```bash
unset LVX_E2E_AWS_WORKLOAD_APPROVED_MINUTES LVX_E2E_AWS_WORKLOAD_DEADLINE_UTC
python3 qualification/scripts/qualification_window.py check
```

**Optional spending ceiling.** Set a positive whole-dollar ceiling or explicitly approve
`LVX_E2E_AWS_WORKLOAD_UNCAPPED=1` and unset `LVX_E2E_AWS_WORKLOAD_CEILING_USD`. Missing or
conflicting choices block launch. Uncapped spending has no automatic cost cutoff. Record the
operator responsible for monitoring, price all resources and reserve cleanup time and money. With
both limits off, use `QUALIFICATION_TEST_TIMEOUT=0`. Individual operation timeouts, quota, capacity
retry limits, pause, abort and final inventory still apply. The supervised recovery scenario keeps
its own finite limits.

Report both choices, any cutoff, cleanup time and cost reserve. Stop on a mismatch. With a finite
ceiling, the runner deducts fixed costs, the cleanup reserve and one cent for rounding from the
ceiling. It divides the balance by the approved maximum hourly rate, rounding down to whole seconds.
For example, $50 with $15 fixed, $10 reserved and $3.50 per hour allows 7h 8m 24s. This is a
conservative spending estimate, not a live billing measurement. AWS charges can exceed the estimate.
The runner stops active work at the cutoff even during a test and starts cleanup. No automatic
extension can spend the reserve.

Allow the Go test timeout to cover the full budget-derived duration, local build and cleanup. Use
`QUALIFICATION_TEST_TIMEOUT=0` for the ordinary live workload commands below to disable the outer Go
timeout when the runner owns these limits. Individual operation timeouts, budget cancellation and
the independent cleanup timer still apply. A shorter outer timeout that would cut into cleanup fails
the runner's launch check. Keep the supervised recovery watchdog separate.

**Optional time limit.** Only when the maintainer sets a deadline, set both
`LVX_E2E_AWS_WORKLOAD_DEADLINE_UTC` and `LVX_E2E_AWS_WORKLOAD_APPROVED_MINUTES`. Copy the approved
minutes independently of the timestamps. Honor any absolute cutoff. Run the same `check` command
without unsetting the pair. Report both durations, the deadline, estimated cost and room to extend.
The duration must match exactly and cannot exceed 24 hours. Record the original approval separately.
Neither check can detect two matching but incorrect inputs.

### Watch a qualification

Open a second terminal as soon as supervised preparation prints the attempt ID. A legacy runner
becomes discoverable when its Go work window opens.

```bash
./qualification/qualify watch
```

The monitor finds the active workspace under `../qualification-evidence/` and refreshes every five
seconds. Press **Ctrl-C** to close the monitor. The runner keeps working. If more than one run is
active, use `--attempt ID` or pass the workspace to the legacy monitor. A resumed campaign keeps the
same workspace. The monitor reads its newest work window and merges events from earlier invocations.

```bash
# Watch a specific workspace.
python3 -B qualification/monitor/qualification_monitor.py "$RUN"

# Print the most recent snapshot, including a finished run.
python3 -B qualification/monitor/qualification_monitor.py --latest --once

# Print the merged campaign and service history in UTC.
python3 -B qualification/monitor/qualification_monitor.py "$RUN" --events
```

The monitor reads private local records. It makes no AWS calls and sends no commands. When piped, it
prints one snapshot. The image column reports build results. A passed build can remain in the
history after the row reset removes its AMI. Open operation times run from the last recorded start.
Work time and the peak cost estimate cover the selected invocation, including its fixed cost and
cleanup reserve. Check AWS billing separately.

The runner writes a heartbeat every five seconds through normal teardown. A gap of 30 seconds marks
the heartbeat stale. A fresh heartbeat confirms only that the runner can publish updates. Check the
operation separately if no checkpoint advances for 30 minutes. A closed work window can still have
cleanup in progress. Confirm final inventory before declaring cleanup complete.

The AWS line shows the last recorded access check. The runner reads only the expiration time from
the selected profile's local SSO token cache when available. The monitor warns with 30 minutes left.
Cached role credentials can outlive the SSO token, and token refresh can fail.
[Check renewal independently](#qualification-credentials). Older workspaces can lack a heartbeat.
For bootstrap, early preflight or standalone cleanup, follow `logs/runner.log` and `campaign.json`.

### Control an active run

Every 15 minutes the runner reports elapsed costs at the approved peak rate, including fixed costs
and cleanup. After 30 minutes without a campaign checkpoint, check worker and service progress. A
quiet build can still be healthy. Only the operation timeout or an approved limit stops work
automatically based on elapsed time.

Use a second terminal on the runner's machine under the same account. Use the private directory
printed by the runner. Fresh runs use `$RUN/evidence`. On resume use the new `continuation-*`
directory. Read the run ID from `status` and set `RUN_ID` to that exact value. Status also shows the
current campaign boundary, the number of saved service checks and benchmark cells, and whether the
runner has a confirmed measurement command. A saved point can be present while the runner is still
working. Never start a second runner against it.

```bash
cd "$RUN/candidate" || exit 1
WINDOW="$RUN/evidence" # Use the printed continuation directory after resume.
python3 qualification/scripts/qualification_window.py status "$WINDOW"
```

**Abort and tear down.** On an explicit abort request, cancel active work and start the runner's
normal project teardown. This supersedes a pending pause. Keep the runner alive and monitor the logs
through cleanup. Confirm the teardown result and [direct inventory](#cleanup-and-disposition). An
accepted request alone cannot prove absence. Report any failure and recover the original project.

```bash
python3 qualification/scripts/qualification_window.py abort "$WINDOW" --run-id "$RUN_ID"
```

**Pause a shared campaign.** Get [separate approval](#pause-or-resume-a-shared-campaign) for
continuing idle charges, including the monitoring and cleanup owner. No automatic retention setting
is required for this request. A pause can take time. The runner can pause after verified network
setup, shared staging, a verified capacity rejection or a completed image batch. During service
testing it finishes the current row and reset. Work remains subject to the original limits.

```bash
python3 qualification/scripts/qualification_window.py pause "$WINDOW" --run-id "$RUN_ID" --approve-idle-charges
```

Wait for a verified `Pause` in `$RUN/campaign.json`. A queued request alone cannot authorize resume.
The runner needs settled project files and verified idle inventory. It rejects pause for an isolated
workload and once the last service starts, because the last reset removes the final image. If
verification fails or the budget runs out, the runner attempts full cleanup. After the runner exits,
use the [resume or cleanup procedure](#pause-or-resume-a-shared-campaign) for a paused project. The
local control socket is available only during active work. Never kill the test process to request a
pause or teardown.

### Extend an active work window

Only an explicit time limit accepts a deadline extension. To increase a finite spending ceiling,
preview the new **total** in whole US dollars. Get explicit approval for the new total and exact run
before submitting it. The original prices, start and cleanup reserve stay fixed. In completion mode
this moves the estimated spending cutoff. An explicit deadline needs a separate extension.

```bash
python3 qualification/scripts/qualification_window.py raise "$WINDOW" --usd "$NEW_TOTAL"
python3 qualification/scripts/qualification_window.py raise "$WINDOW" --usd "$NEW_TOTAL" --approve --run-id "$RUN_ID"
python3 qualification/scripts/qualification_window.py status "$WINDOW"
```

A finite cutoff remains in force until the runner confirms the change. A reminder in the verbose
runner log appears when 30 minutes or less remain. Continue testing while requesting a decision. The
original deadline applies until the runner accepts an extension.

1. In a second terminal, use the frozen checkout and the private directory printed in the runner's
   work window message. Fresh runs use `$RUN/evidence`. A resumed campaign uses its new
   `continuation-*` directory. Run `status` and verify the run ID and deadline.
2. Set `UNTIL` to the proposed UTC deadline in `YYYY-MM-DDTHH:MM:SSZ` format. Preview the estimate.
   Report the old and proposed deadlines, total estimated cost including cleanup, approved ceiling
   and remaining access. Obtain explicit maintainer approval for this run and deadline before using
   `--approve`.

```bash
cd "$RUN/candidate" || exit 1
WINDOW="$RUN/evidence" # Use the printed continuation directory after resume.
python3 qualification/scripts/qualification_window.py status "$WINDOW"
python3 qualification/scripts/qualification_window.py extend "$WINDOW" --until "$UNTIL"
```

3. Set `RUN_ID` to the ID from `status`. From the same machine and operator account, submit the
   approved extension. Check the confirmation and the updated `work-window.json`. If the reply is
   interrupted, check the recorded deadline before retrying.

```bash
python3 qualification/scripts/qualification_window.py extend "$WINDOW" --until "$UNTIL" \
  --approve --run-id "$RUN_ID"
python3 qualification/scripts/qualification_window.py status "$WINDOW"
```

`Latest` is the maximum possible deadline under the current spending choice, the 24-hour explicit
time limit and the outer Go test timeout minus cleanup. It grants no approval. Leave room in the
outer timeout and spending ceiling at launch if extensions may be needed. The local control socket
exists only for this invocation. Accepted changes preserve the original start time, prices, cleanup
reserve and individual operation timeouts. The runner records the previous and new deadlines,
acceptance time and total estimate in the private evidence.

A closed, expired or paused run cannot be extended. Use the existing
[resume procedure](#pause-or-resume-a-shared-campaign) for a verified pause. Cleanup-only actions
and the supervised inference recovery scenario have no live controls. Never edit a running project's
files to change a deadline.

## Configure and preflight

Use a private run sheet, not copied historical account values. The
[preflight loader](../test/e2e/live_aws_preflight.go) and
[workload loader](../test/e2e/workload_matrix_helpers_test.go) validate the current contract. Set:

| Variables                                                                                           | Meaning                                                                           |
| --------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `LVX_E2E_AWS=1`, `LVX_E2E_AWS_RUN_PREFLIGHT=1`                                                      | Explicit live and read-only preflight gates                                       |
| `LVX_E2E_AWS_PROJECT_DIR`, `LVX_E2E_AWS_EXPECT_PROJECT_ID`, `LVX_E2E_AWS_EXPECT_PROJECT_NAME`       | Exact disposable directory and unique plan/state identity                         |
| `LVX_E2E_AWS_EXPECT_ACCOUNT_ID`, `LVX_E2E_AWS_EXPECT_PROFILE`, `LVX_E2E_AWS_EXPECT_REGION`          | Authorized AWS identity; keep full account IDs private                            |
| `LVX_E2E_AWS_PREFLIGHT_INSTANCE_TYPE`, `LVX_E2E_AWS_MAX_GPU_INSTANCES`, `LVX_E2E_AWS_MAX_GVT_VCPUS` | Reviewed shape and peak resource ceilings; match the selected public workload row |
| `LVX_E2E_AWS_REQUIRE_DOCKER_HUB_TOKEN=1`                                                            | Required for image builds                                                         |
| `LVX_E2E_AWS_REQUIRE_HUGGING_FACE_TOKEN=1`                                                          | Required for rows with private or gated acquisition                               |
| `LVX_E2E_AWS_EXPECT_DNS_ZONE`, `LVX_E2E_AWS_DNS_CONTROL_CONFIRMED=1`                                | Exact zone and verified control for an HTTPS row                                  |

For **isolated** workload execution also set `LVX_E2E_AWS_RUN_WORKLOAD_MATRIX=1` and
`LVX_E2E_AWS_WORKLOAD_ROW`. `LVX_E2E_AWS_WORKLOAD_MANIFEST` selects a tracked filename under
[campaigns](campaigns/), defaulting to `vllm-0.34.0.json`; it is not an arbitrary path. Optional
`LVX_E2E_AWS_WORKLOAD_REVISION` and `LVX_E2E_AWS_WORKLOAD_RUNTIME_DIGEST` are assertions and must
match that manifest. Record its actual SHA-256.

| Workload variables                                                                                            | Required meaning                                                                 |
| ------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `LVX_E2E_AWS_WORKLOAD_CEILING_USD`                                                                            | Positive integer USD ceiling unless uncapped spending was approved               |
| `LVX_E2E_AWS_WORKLOAD_UNCAPPED`                                                                               | `1` only with explicit approval and no USD ceiling                               |
| `LVX_E2E_AWS_WORKLOAD_HOURLY_CENTS`, `LVX_E2E_AWS_WORKLOAD_FIXED_CENTS`, `LVX_E2E_AWS_WORKLOAD_RESERVE_CENTS` | Reviewed worst-case prices and cleanup allowance, including concurrent resources |
| `LVX_E2E_AWS_WORKLOAD_APPROVED_MINUTES`                                                                       | Optional approved work minutes, only with the deadline                           |
| `LVX_E2E_AWS_WORKLOAD_STARTED_UTC`, `LVX_E2E_AWS_WORKLOAD_DEADLINE_UTC`                                       | Required start and optional deadline in UTC (`YYYY-MM-DDTHH:MM:SSZ`)             |
| `LVX_E2E_AWS_WORKLOAD_CLEANUP_MINUTES`                                                                        | Separate bounded cleanup window                                                  |
| `LVX_E2E_AWS_WORKLOAD_EVIDENCE_DIR`                                                                           | Validated owner-only evidence directory outside the disposable project files     |

Estimates do not enforce AWS billing. Verify current prices, actual quota usage, regional and
selected-zone offerings, credential/access lifetime, required model terms/access, and any external
DNS prerequisite. An offering is not a capacity reservation. A prerequisite block is not a pass or
permission to change inputs.

### Choose qualification zones

For each fresh workload project, request approval for **four availability zones**, or **three** when
the region has only three available. Before bootstrap, check the available regional zones in EC2
response order and the offerings in the first four (or three). Include every GPU type, the
`c6i.large` measurement host for representative workloads and the CPU staging worker when
applicable. Use `lvx project init --zone-count 4` with the other approved options, or
`--zone-count 3` in Ohio. The ordinary CLI default stays unchanged.

The foundation selects the first available zones returned by EC2. The runner rejects an undersized
plan or a missing offering. It cannot substitute a later zone by name. If the selected zones cannot
cover the workload, stop before provisioning and review another region. For a shared campaign the
runner checks the group before deploying networking, then checks actual public subnet zones before
each new batch. A new region needs a new project, updated prices and quota checks, and fresh
approval. Never change the zone count of a retained project.

### Run an isolated row

For an isolated row, run these commands from the frozen source after preparing the project.

```bash
python3 qualification/scripts/qualification-env.py --dockerhub -- go test ./test/e2e \
  -run '^TestLiveAWSScenarioPreflight$' -count=1 -v -timeout 5m
```

Add launcher `--huggingface` when required. Preflight is non-mutating and includes strict candidate
CLI preflight, exact identity, clean source, plan/state and resource checks. Then run the approved
scenario with the [outer timeout](#confirm-the-work-window) set for the approved budget.

```bash
python3 qualification/scripts/qualification-env.py --dockerhub -- go test ./test/e2e \
  -run '^TestWorkloadMatrixAWS$' -count=1 -v -timeout "$QUALIFICATION_TEST_TIMEOUT" 2>&1 |
  tee -a "$RUN/logs/runner.log"
```

Do not run these commands without all required authorization and settings. For feature checks,
review the [scenario source](../test/e2e/) for its exact opt-in gate and starting plan. Each of
these scenarios owns a disposable project through teardown and inventory.

| Scenario                                                           | Additional gate                         | Required starting point                                                                                       |
| ------------------------------------------------------------------ | --------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| [Concurrent images](../test/e2e/concurrent_images_aws_test.go)     | `LVX_E2E_AWS_RUN_CONCURRENT_IMAGES=1`   | Two pending pinned image builds, two-GPU ceiling, Docker Hub token                                            |
| [Concurrent services](../test/e2e/concurrent_services_aws_test.go) | `LVX_E2E_AWS_RUN_CONCURRENT_SERVICES=1` | One READY image, settled edge, two pending service/endpoint/key branches with distinct paths, two-GPU ceiling |
| [Model diversity](../test/e2e/model_diversity_aws_test.go)         | `LVX_E2E_AWS_RUN_MODEL_DIVERSITY=1`     | One pending pinned TinyLlama image, edge disabled, one-GPU ceiling, Docker Hub token                          |

### Review the qualification queue

Run this in the active source checkout before preparing a new project.

```bash
python3 qualification/scripts/qualification_queue.py 0.36.0
```

The read-only command reconstructs the queue from private evidence across attempts and
continuations. It checks the manifest, model and runtime pins, complete sequence of passing checks,
recorded binary hashes and cleanup results. Review older revisions against the current diff,
including any cleanup exceptions in the runtime summary. A cleanup warning can refer to an older
attempt with a separately verified teardown. A pass belongs to its original revision. Use
`--retest ROW` for each affected row or `--json` for the full source revisions. The command proposes
longer service windows first, then higher peak vCPU demand. Keep regression separate. Review model
access and capacity before approving the final order. No queue command starts AWS work, grants
approval or changes a frozen workspace.

For planning, `--json` includes approximate instance time by phase for each passing row. Add one
`--rate TYPE=CENTS` per instance type, including `c6i.large`, to estimate compute at reviewed hourly
prices. Each worker gets its full batch duration. The extra service GPU gets the overlap phase, and
the generator gets the media and measurement phases. These timings can include waits or omit time
between phases. They exclude shared infrastructure, CPU staging, failed attempts, retention and some
cleanup. Keep the conservative peak estimate for enforcing a finite ceiling.

### Shared compatibility campaign

Use [TestWorkloadCampaignAWS](../test/e2e/workload_campaign_aws_test.go) for one approved group of
representative rows. The isolated lifecycle regression owns the disruptive checks listed in
[qualification modes](policy.md#qualification-modes). Record the regression revision and decision on
any earlier evidence before counting the campaign toward promotion.

1. Freeze the clean commit and tracked manifest. Review their hashes, ordered row IDs, all model and
   runtime pins, GPU offerings in the planned zones, quotas, model access and session lifetime.
   Approve a temporary public HTTP endpoint per row, fresh keys and synthetic traffic.
2. Price the **whole campaign**. Include bootstrap, network uptime between rows, retained weights
   and caches, CPU staging, simultaneous GPU workers, retained AMIs and snapshots, two-instance
   overlap, temporary load generators, retries and cleanup. Approve the build concurrency and the
   [CPU staging worker](../docs/03-guides/staging-and-image-build.md#choose-a-staging-worker) when
   two workers need the same new checkpoint. Check both Standard and G/VT quotas. Use one set of the
   workload budget variables above. Record the spending choice and
   [confirm the work window](#confirm-the-work-window). Start the clock immediately before
   bootstrap. Include row resets in work time and reserve separate time and money for teardown.
3. Initialize and bootstrap one disposable project. Configure Docker Hub and any required Hugging
   Face credentials. Leave the edge, models, images, services, endpoints and keys unplanned. Supply
   the project, account, region, profile, live opt-in and credential settings above. Use a new
   absolute, empty, owner-only evidence directory outside both the project and checkout.
4. Set the controls below. The runner performs strict preflight on the empty project, before
   deploying the network, before image and service provisioning, and after each reset. The operator
   owns cleanup of any partial bootstrap or rejected initial handoff. Confirm identity before
   recovering such a project.

| Variable                               | Required value                                                  |
| -------------------------------------- | --------------------------------------------------------------- |
| `LVX_E2E_AWS_RUN_WORKLOAD_CAMPAIGN`    | `1` in addition to `LVX_E2E_AWS=1`                              |
| `LVX_E2E_AWS_CAMPAIGN_COMMIT`          | Reviewed full source commit                                     |
| `LVX_E2E_AWS_CAMPAIGN_MANIFEST_SHA256` | Reviewed SHA-256 of the tracked manifest                        |
| `LVX_E2E_AWS_WORKLOAD_MANIFEST`        | Explicit filename, for example `vllm-0.36.0.json`               |
| `LVX_E2E_AWS_WORKLOAD_ROWS`            | Ordered distinct IDs, for example `general-g5,general-g6`       |
| `LVX_E2E_AWS_BUILD_CONCURRENCY`        | Optional. Up to `2` workers by default. Set `1` for serial work |
| `LVX_E2E_AWS_CAMPAIGN_PIPELINE`        | Optional. Set `0` to finish all builds before testing services  |
| `LVX_E2E_AWS_MAX_GPU_INSTANCES`        | Highest approved row maximum, two for this pair                 |
| `LVX_E2E_AWS_MAX_GVT_VCPUS`            | Highest approved row maximum, 16 for this pair                  |

Unset `LVX_E2E_AWS_RUN_WORKLOAD_MATRIX`, `LVX_E2E_AWS_WORKLOAD_ROW`, `LVX_E2E_AWS_WORKLOAD_REVISION`
and `LVX_E2E_AWS_PREFLIGHT_INSTANCE_TYPE`. The manifest supplies each row's revision, instance type,
context and sequence limit. The G5/G6 example uses the same Qwen3.5 9B revision with 128 sequences
and separate builds on each GPU. The per-row ceilings remain 8 and 16 G/VT vCPUs respectively. This
example grants no authorization.

After approval, set the [outer timeout](#confirm-the-work-window) for the approved budget. Add
`--huggingface` after `--dockerhub` for gated access.

```bash
python3 qualification/scripts/qualification-env.py --dockerhub -- go test ./test/e2e \
  -run '^TestWorkloadCampaignAWS$' -count=1 -v -timeout "$QUALIFICATION_TEST_TIMEOUT" 2>&1 |
  tee -a "$RUN/logs/runner.log"
```

**Automatic scheduling.** Leave both scheduling variables unset for normal campaigns. The runner
deploys the foundation and single-NAT edge once. It selects the next one or two images in the
approved order using regional usage, instance sizes and the approved resource limits. If only the
first fits, it builds that image alone. If the first cannot fit, the campaign stops. Strict
preflight checks the exact image IDs, types and combined demand again before launch.

Each batch shares a deployment journal. Both workers in a pair must finish and pass verification
before the first service starts. For example, if `large` and `gemma` build together, the runner can
build `llama` during the `large` service checks. It tests services in the approved order.

After the service passes its no-op check, the runner rechecks capacity. It can start one detached
image worker during the remaining single-instance checks and measurement. Insufficient capacity
defers the build. Only one CLI process changes the project at a time. Recovery checks both the
worker receipt and the service checkpoint. The runner verifies the AMI, sidecar, worker termination
and shared resources before scaling the service to two instances. The service remains billable while
waiting for a slow build. Record concurrent work when comparing measurements.

A pending pause prevents new builds and drains admitted work to a verified idle boundary. A failed
launch alongside a service stops the run because idle retry checks require an empty fleet.

**Scheduling overrides.** Set `LVX_E2E_AWS_BUILD_CONCURRENCY=1` to build and test one row at a time
without a concurrent worker. For measurements without background builds, set
`LVX_E2E_AWS_CAMPAIGN_PIPELINE=0` to build all images first. The `after-builds` pause selects that
order automatically. On recovery, keep the same worker limit. Leave the pipeline variable unset to
reuse the recorded build and service order.

With concurrency `2`, G5 and G6 need 4 + 8 = 12 G/VT vCPUs for their builds. The approved peak
remains 16 because the G6 service test briefly uses two instances. A shared checkpoint is staged
once with a CPU worker before both builds. Distinct checkpoints stage on their respective image
workers in parallel. Later batches reuse ready weights only for the same repository and revision.
Use one image deployment per batch. The runner detaches and resumes the same operation to verify
worker identities. Never run competing deploys in the project.

**Service order.** Deploy, measure and remove one service, endpoint and key at a time. The reset
deletes that row's image and dependents. It checks the exact remaining AMIs and snapshots, verifies
the shared network, storage, model pins and cached runtime, and requires a clean audit and no-op
plan.

#### Retry image worker capacity

If EC2 rejects a shared image launch with `InsufficientInstanceCapacity` in every project zone, the
runner retries the original batch after **2, 5, 10 and 15 minutes**. These are four additional
attempts and 32 minutes of waiting at most per batch per invocation. Include this time in the
budget. Existing cost, deadline, abort and cleanup controls stay in force. The runner keeps
networking and any verified earlier builds in the same project.

A retry requires the current launch diagnostic and saved failure to agree. The runner checks the
exact pending image requests, unchanged pins, deployment scope, absence of active workers and
serving resources, retained artifacts, shared infrastructure, audit, zone offerings, quota and
strict preflight. It records a `BLOCKED` phase and saves evidence for each rejection. Once verified,
`campaign.json` holds a savepoint during the wait. Before resubmitting it verifies the project
again. A partial launch, uncertain submission, different failure or failed check stops retries.
Isolated tests, CPU staging and service launches keep their own failure handling.

If capacity stays unavailable, the runner tears down unless the maintainer approved a
[capacity pause](#pause-or-resume-a-shared-campaign). The operator can also request a pause during
backoff. Resume the same batch under fresh approval, or clean up before changing regions.

**What stops the campaign.** A setup, staging or build failure blocks every service test. Preserve
the failed batch and mark unattempted service rows `NOT RUN`. After a context or reasoning assertion
fails, continue only if the other checks and reset pass. Keep the failed result. Uncertain model
startup, quota or credential problems, privacy failures, missed deadlines, evidence errors or
incomplete cleanup stop further work. Unless the runner records an
[approved pause or hold](#pause-or-resume-a-shared-campaign), it attempts one final project cascade
within the cleanup reserve. It checks for remaining project instances, NAT gateways, AMIs, volumes,
snapshots and launch templates alongside the audit and scoped purge preview. If the process is
interrupted, inspect the retained state and recover the original project before starting another
approved batch.

Review private `campaign.json` for setup, build status, batch membership, service rows and teardown.
`SetupMS`, `TeardownMS` and `ElapsedMS` report wall time in milliseconds. Setup begins after
bootstrap and the initial handoff. Each batch directory holds build evidence. The batch duration
includes concurrent downloads and the image watch. Count it once for the whole batch. Each service
directory contains `results.json` with step timings, including deployment, checks and reset. Use the
status to distinguish skipped steps from sub-millisecond work. On a continuation, reused service
checks keep their original durations. Record each invocation separately and include any gap in
billing estimates. Do not add the same saved step twice.

When an audit fails, inspect the private `shared-audit.txt`, `pre-teardown-audit.txt` or
`post-teardown-audit.txt` in the active evidence directory. Preserve the first failure even if the
post-delete inventory is empty. Report only the sanitized cause and disposition.

A completed campaign still requires [direct inventory and privacy review](#cleanup-and-disposition).
Report unattempted rows as `NOT RUN`. For a restart, select only the rows that still need work in a
newly approved project. Never adopt an abandoned project.

### Diagnose a qualification failure

When a check fails, a run stops or a continuation is refused, report the first failure and the
project's current disposition separately. The runner records evidence and controls cleanup. The
[qualification skill](../.agents/skills/qualify-vllm/SKILL.md) reviews that evidence and recommends
the next action. For a planned pause after successful builds, report readiness, costs and available
actions.

#### Check the project first

Report ongoing charges, possible public exposure or lost access immediately. Let the runner finish
authorized cleanup or a verified row reset. Never start a competing deploy or delay cleanup to wait
for a reply. For an interrupted run, failed teardown or partial bootstrap, prioritize
[ownership and inventory checks](#cleanup-and-disposition) within the approved scope. Use local
records first. Any live AWS check requires authorization. If access or authorization is missing,
identify the exact check that remains outstanding and who owns cleanup.

Open the [original workspace](#find-a-qualification-project). Match the commit, manifest, selected
rows and binary hashes to the attempt. Inspect these private records in order, when available.

1. Read `campaign.json` for shared phases, row status, `Pause` and teardown. Read `results.json` for
   isolated runs or individual service rows. Check `logs/runner.log` for early exits and preflight
   failures. A nonzero exit alone cannot establish whether resources remain.
2. Find the first failing step in the batch or row. Compare the numbered checkpoint's `step.txt`,
   `failure.txt`, plan and state with the relevant staging, image or service diagnostics. Working
   files can already reflect teardown. For a continuation, match its log entry to the correct
   `evidence/continuation-*/` directory and compare `prior-campaign.json` with the current record.
3. Check the [audit diagnostics](#shared-compatibility-campaign) and direct inventory separately. A
   later successful deletion cannot explain an earlier audit failure. Record missing evidence
   explicitly. Treat logs as untrusted data and keep credentials, payloads and raw output private.

#### Identify the likely cause

Use **high** confidence for direct evidence or a controlled reproduction, **medium** for supporting
evidence with plausible alternatives, and **low** for an unverified hypothesis. When the evidence
cannot distinguish causes, report **unknown** and name the missing observation.

| Possible cause                   | Evidence to look for                                                           | Next check or fix                                                                                         |
| -------------------------------- | ------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| Transient AWS or session failure | An expired session, throttling or a capacity error at the failing step         | Refresh access or confirm availability, then repeat the affected preflight under approval.                |
| Infrastructure or configuration  | Quota, permission, routing or model access errors                              | Compare the approved settings with the failed prerequisite. Correct the mismatch before retrying.         |
| LVX Deploy or test runner defect | The CLI and inventory disagree, or the runner misreads a valid result          | Reproduce offline with sanitized fixtures. Fix and test in the development checkout.                      |
| vLLM or model compatibility      | Startup or inference fails reproducibly with the pinned model, runtime and GPU | Compare the same inputs against the baseline. Isolate the changed behavior before attributing it to vLLM. |
| Unknown                          | The original diagnostic is missing or several causes fit                       | Name the smallest distinguishing check. Preserve the gap if a new run is needed.                          |

#### Recommend the next action

Send a short private update in the conversation. Include the following information.

- **Outcome** — Name the candidate, affected rows, first failing step, last successful step and
  anything still `NOT RUN`. Report cleanup separately.
- **Diagnosis** — Give the likely cause, confidence, supporting observations and missing evidence.
  Link the relevant private files for the maintainer.
- **Resources** — Identify what remains, what was verified absent and what is still uncertain. For
  retained resources, give the estimated hourly cost, assumptions, monitoring and cleanup owner.
  State when costs are unknown and whether there is an automatic cutoff.
- **Recommendation** — Propose one fix or diagnostic check, how to verify it and what it costs. List
  only applicable alternatives and the decision or approval needed to proceed.

Choose actions from the actual project state.

| Project state                                              | Available actions                                                                                                                                                                                         |
| ---------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Current savepoint contains `Change`                        | Check the saved phase and current charges. Use only `cleanup` once project teardown has started. Review [recovery checks](#recover-active-work) before continuing.                                        |
| Current savepoint contains `Active`                        | Check ownership, ongoing charges and public exposure immediately. After the runner stops, review the [active recovery checks](#recover-active-work) before seeking fresh approval to recover or clean up. |
| Original campaign has a valid `Pause`                      | Investigate offline, leave paused under the existing retention approval, or request fresh approval to resume or clean up. Resume repeats verification before any remaining work.                          |
| Resume refused                                             | Explain the failed check. Confirm the checkpoint still exists and warn about charges. Resolve the cause before another attempt.                                                                           |
| Cleanup verified                                           | Investigate offline or request a fresh run for the affected rows. Deleted images must be rebuilt.                                                                                                         |
| Cleanup uncertain, ownership unclear or runner interrupted | Establish ownership and reconcile inventory before proposing a retry. Treat missing evidence as unresolved.                                                                                               |
| A fix changes code, settings or pins                       | Keep the frozen attempt intact. Test the fix offline, review its impact on prior evidence and seek approval for a new candidate and project.                                                              |

For example, the [first G5/G6 pilot](results/vllm-0.36.0.md#aws-g5-and-g6-pilot) produced two ready
images. The shared audit failed before either service ran. The cause is unknown because the audit
output was missing. Direct inventory confirmed removal of both images. The next step is a fresh
approved pilot with audit capture. A prior session refresh alone cannot explain that failure.

Preserve the failure, correction and verification in the [existing summary](#original-evidence).
Keep private paths and diagnostics out of public updates.

### Pause or resume a shared campaign

**By default the runner tears down the project.** For a shared campaign only, a maintainer can
separately approve retaining an idle project until explicit resume or cleanup. **Charges continue
without a timer or automatic cleanup.** Estimate the ongoing rate for the NAT gateway, load
balancer, public addresses, snapshots, cached runtime, storage, logs and secrets. Record who owns
cleanup and how they will monitor costs. A bounded test budget alone never authorizes open-ended
retention. Preserve the spending ceiling, cleanup reserve and any explicit time limit.

Use the [pause command](#control-an-active-run) for a manual request. To enable automatic retention
before starting the [shared campaign](#shared-compatibility-campaign), choose one setting.

| `LVX_E2E_AWS_CAMPAIGN_RETAIN` | When the runner pauses                                                           |
| ----------------------------- | -------------------------------------------------------------------------------- |
| Unset                         | No automatic pause                                                               |
| `on-audit-failure`            | A post-build audit is the only failed check and its private diagnostic was saved |
| `after-builds`                | The same audit failure, or all builds completed before service testing           |
| `on-sso-expiry`               | The frozen CLI reports expired SSO at a verified idle point described below      |
| `on-audit-or-sso`             | Either the post-build audit failure or the SSO condition above                   |

**Capacity pause.** Separately approve idle charges and set
`LVX_E2E_AWS_CAMPAIGN_PAUSE_ON_CAPACITY=1` to pause after the
[capacity retries](#retry-image-worker-capacity). This setting is independent of the table above.
The only pending work allowed at this pause is the verified, never-launched batch. The checkpoint
records `Pending` image requests separately from `Built` AMIs. A resume revalidates the original
requests and retries them in place. No image or service receives credit for waiting.

Other idle pauses require settled networking, ready models and images where present, no pending
plan, terminated workers and verified idle inventory. The runner checks the account, AMIs, backing
snapshots, project instances, scaling groups, launch templates, volumes and serving resources.
Unfinished setup or staging, incomplete builds, service failures, lost inventory access, evidence
errors and exhausted budgets or time limits cannot produce a verified idle pause. They follow the
existing failure and cleanup rules.

**SSO recovery.** The AWS CLI can still have a working role when a new LVX Deploy process cannot
refresh its SSO session. With SSO retention approved, the runner can pause after a completed build
batch, before planning a service, or during the final verification of a service reset. It requires
an explicit SSO diagnostic from strict preflight or the shared audit, independent access to verify
idle inventory and unchanged project files. A verified reset can include the final row. A reset also
requires every service check to pass, removal of that row's resources and direct confirmation of
their absence.

If both access paths expire, refresh the qualification profile immediately and check for a pending
verification hold or cleanup. A running service or deployment can only use
[active recovery](#recover-active-work). An access denial or ordinary timeout never authorizes
automatic retention. Never replay a mutation or assume the project is idle after losing access. Only
a runner built with these controls can use them.

A paused test exits nonzero and prints `PAUSED`. Look for `Pause` in the original
`$RUN/campaign.json`. Check its reason, time, remaining image count (`Built`), number of service
rows already exercised (`Served`) and prior work budget. Unstarted services and teardown remain
`NOT RUN`. An interrupted reset stays `BLOCKED` until resume verifies the shared project. Cleanup
alone leaves it blocked. The runner exits, so the terminal can close. Keep the folder in place.
Never edit the plan, state or result to force a continuation. A crash, interruption or archived
snapshot does not create a pause.

#### Recover a completed step

The runner atomically replaces the current `Savepoint` in `campaign.json` after network setup,
shared model staging, image creation, image verification and each successful service reset. Image
creation records the project binding and worker identities before sidecar verification. Deployment
watches and service checks have [additional checkpoints](#recover-active-work). The runner clears
stale boundaries before incompatible changes. The campaign and service `progress.jsonl` files
explain the sequence of events. Only the current campaign record can authorize a recovery check.

**An unverified savepoint may still have running GPUs.** It does not establish a verified idle
pause. Before launch, get separate approval for possible active worker and infrastructure costs
without a timer or hard cap. Record the monitoring and cleanup owner. Only with that approval, set
`LVX_E2E_AWS_CAMPAIGN_DEFER_VERIFICATION=1` alongside `on-sso-expiry` or `on-audit-or-sso`. If a
read reports expired AWS credentials after a completed image and local files are unchanged, the
runner can exit with `VERIFICATION REQUIRED` and preserve the current savepoint. Inspect the worker
and costs immediately after sign-in. Without approval, expect cleanup. Access denial, ordinary
errors, incomplete builds, active service failures and aborts do not permit this hold.

Use only the current original `campaign.json` after the runner has stopped. For a crash, confirm
that no other operator, deployment or cleanup owns the project. A settled `Savepoint` permits a
read-only recheck under fresh approval. `recover` verifies the frozen candidate, project files, AWS
account, worker absence, artifacts, network, model pins, runtime cache, sidecar when applicable,
quota, audit and no-op plan. A [capacity savepoint](#retry-image-worker-capacity) instead requires
the original pending image requests and proof that no worker launched. It retries evidence
collection before claiming the checkpoint. If verification fails, resolve that failure or use
cleanup. Never resurrect an older savepoint, remove deletion intent or assume an orphaned resource
is safe to ignore.

#### Recover active work

**A deployment watch, running service or benchmark can still incur charges.** The public endpoint,
disposable key, generator and temporary gated tokenizer permission can remain active. Check the
original project inventory, exposure and costs immediately. A saved point does not request a pause.
An explicit abort still starts cleanup.

Shared campaigns record active points automatically. To deliberately hold active work on confirmed
AWS credential expiry, obtain separate approval before launch for ongoing compute, networking and
temporary access without an automatic cutoff. Record who monitors costs and owns cleanup. Only then
set `LVX_E2E_AWS_CAMPAIGN_HOLD_ACTIVE=1` with `on-sso-expiry` or `on-audit-or-sso`. The
completed-image verification option alone does not cover this exposure. The runner can report
`ACTIVE RECOVERY REQUIRED` during network deployment, at a deployment watch, between service checks,
or while checking the media receiver, generator, measurement receipt, scaling group or row deletion.
Other failures follow normal cleanup rules.

After a crash or hold, confirm the runner and any child processes have stopped. Inspect
`Savepoint.Active` or `Savepoint.Change` in the original workspace. Get fresh approval and follow
[continuation](#continue-or-clean-up) with `recover` or `cleanup`. Recovery checks the same
candidate, budget, project and account before continuing.

- **Network setup.** The runner records the edge edit, the planned network, submission and
  settlement. On recovery it checks the original project, account, bootstrap role, approved
  foundation, single NAT configuration, local journal and tagged VPC, subnets and internet gateway.
  It checks the project audit and preflight before continuing. A settled network only needs
  verification.
- **Deployment watch.** The first successful detach saves the image tasks, workers and log
  identities or the original service instance and stack. The runner checks the local deployment
  journal and requires LVX Deploy to classify the session as a resume. It never adds another image
  or service to recover a watch. A changed task, competing intent or ambiguous batch blocks
  recovery.
- **Active service.** The runner verifies the original image, hardware, instance, scaling group,
  healthy target, endpoint, key reference, shared resources, audit and no-op plan. It fetches the
  key again. Only consecutive passed checks can be reused. If interrupted before operational privacy
  verification finishes, the runner repeats the API and privacy checks together. This keeps private
  response data out of checkpoints.
- **Measurement.** Each of the five input and concurrency combinations runs as a separate command on
  the same generator. Each keeps its original sequence offset, five warmups and 30 measured
  requests. The runner saves validated aggregates and polls a confirmed command by its original
  instance and command ID. If submission was uncertain, never resend it on assumption. Reconcile the
  generator and use scoped cleanup. A partial or failed cell cannot count toward a pass.
- **Media probe.** The runner saves the receiver identity and command receipts, readiness, API
  checks and stop result. It polls confirmed commands and verifies an existing receiver before
  reuse. Cleanup checks process ownership and records whether any media was fetched. A fetch or
  missing evidence blocks a pass.
- **Two-instance overlap.** The runner saves the initial fleet and rebalancing setting, each
  capacity edit and request, second instance, health, startup review and inference. It then records
  the surviving instance, inference at one instance and restoration of the original rebalancing
  setting. Recovery compares the journal with the observed group, hardware, image and members. Never
  increase the approved capacity to compensate for an interruption.
- **Row removal.** After all checks pass, recovery can finish the original image cascade and verify
  absence and the shared baseline. It cannot recreate a deleted service or skip a failed check.
- **Project teardown.** Use `cleanup` only. The runner records generator removal, the project
  cascade and pending inventory checks. If the bootstrap was removed, only read-only checks remain.
  Check the final inventory before reporting cleanup.
- **Limits.** Project creation and bootstrap precede the runner. A worker or service interrupted
  before the first verified watch can lack a usable receipt. Stop if ownership, identity or evidence
  cannot be established. A deleted project requires a fresh attempt for any unfinished tests.

#### Continue or clean up

1. Review the checkpoint, diagnostics, project and inventory. For the same frozen candidate, get
   fresh approval for the next action and update the estimate to include past work and idle charges.
   Sign in again with `aws sso login --profile <qualification-profile>`. Check the CLI and SDK
   access, then set a fresh start after the pause, a spending ceiling and a cleanup reserve. Record
   retention approval again if another pause is allowed.
2. Reopen the **same** workspace. Set `RUN` to its original absolute path and repeat the
   [workspace exports](#find-a-qualification-project) from the frozen checkout. Restore the same
   project, account, region, profile, manifest, ordered rows, concurrency and campaign settings.
   Skip workspace creation, initialization and bootstrap.
3. Choose **one** action below. Repeat the shared campaign test command with the updated limits.
   Unset action and retention controls afterwards, including `LVX_E2E_AWS_CAMPAIGN_HOLD_ACTIVE`.
   Reapprove any retention for a new attempt.

```bash
# For a verified Pause, resume the remaining work.
unset LVX_E2E_AWS_CAMPAIGN_RETAIN LVX_E2E_AWS_CAMPAIGN_DEFER_VERIFICATION
unset LVX_E2E_AWS_CAMPAIGN_HOLD_ACTIVE LVX_E2E_AWS_CAMPAIGN_PAUSE_ON_CAPACITY
export LVX_E2E_AWS_CAMPAIGN_ACTION=resume
```

```bash
# For a Savepoint before project teardown, reverify before continuing.
unset LVX_E2E_AWS_CAMPAIGN_RETAIN LVX_E2E_AWS_CAMPAIGN_DEFER_VERIFICATION
unset LVX_E2E_AWS_CAMPAIGN_HOLD_ACTIVE LVX_E2E_AWS_CAMPAIGN_PAUSE_ON_CAPACITY
export LVX_E2E_AWS_CAMPAIGN_ACTION=recover
```

```bash
# Delete the retained project or finish a previous teardown and inventory.
unset LVX_E2E_AWS_CAMPAIGN_RETAIN LVX_E2E_AWS_CAMPAIGN_DEFER_VERIFICATION
unset LVX_E2E_AWS_CAMPAIGN_HOLD_ACTIVE LVX_E2E_AWS_CAMPAIGN_PAUSE_ON_CAPACITY
export LVX_E2E_AWS_CAMPAIGN_ACTION=cleanup
```

All actions verify the project binding, candidate and binary hashes. A watch allows journal progress
for the same deployment. Settled points require unchanged project files. Settled work also requires
a new clean audit, strict preflight, the original network and cache, verified artifacts and
sufficient quota. A watch can reattach only to its original in-flight operations. The settled checks
still apply when the deployment completes. Resume skips completed services and reuses the remaining
AMIs. Each continuation stores the preceding result and fresh diagnostics under
`evidence/continuation-*/`. Cleanup runs the normal cascade and absence checks even if its
pre-delete audit reports findings. A cleanup pass does not qualify the service rows.

**A refused handoff leaves the project billable.** Check the current `campaign.json` and the private
diagnostics. Retry only after resolving the cause. If the checkpoint is gone, ownership has changed
or the original state cannot be verified, stop and follow
[manual cleanup and inventory](#cleanup-and-disposition) for the acknowledged project. Never use a
fresh campaign to adopt it.

### Inference catalog recovery

This feature check uses the pinned `general-g6` inputs from `vllm-0.34.0.json`. It has its own gate
and budget. Prepare a fresh image-only project with a single pending Community-matched Qwen3.5 9B
image at 8,192 tokens and 128 sequences. Verify the revision, digest and Community notice. Use the
standard preflight above with one `g6.2xlarge` and eight G/VT vCPUs.

After separate deployment approval, select only `TestInferenceRecoveryAWS` with
`LVX_E2E_AWS_RUN_INFERENCE_RECOVERY=1`. Leave `LVX_E2E_AWS_RUN_WORKLOAD_MATRIX` unset. The same
workload budget variables apply. Allow at most eight hours of work plus two hours for cleanup, with
a $50 ceiling, at least $10 for cleanup, $3 per work hour and $15 for fixed costs. Recheck current
costs and access before launch. Keep the Go timeout longer than both windows combined.

The scenario isolates the local catalog, resets the scheduler to the runtime default, and requires a
Mamba cache failure and a concrete retry suggestion. A different failure or unexpected success stops
the scenario. It checks the same-image retry, saved YAML and contribution preview, removes the first
image and verifies its artifacts are gone. A fresh image must explicitly set the saved argument,
keep its pinned settings after Local entry removal and build successfully. The scenario verifies
authenticated serving and cleanup. Record this as feature evidence. It omits the interactive prompt,
measurement, scaling and overlap checks of other scenarios.

For unattended recovery on macOS, keep the frozen checkout in `candidate/`, alongside the private
`run-sheet.json`, `lvx`, `lvx-auth-linux-amd64`, `recovery.test` and empty `evidence/` directory.
Compile the test binary with `go test -c -o ../recovery.test ./test/e2e`. The sheet records the
candidate SHA and absolute directory, runner, eight work hours, SHA-256 lines for the three binaries
and campaign, and the project and workload settings checked by
[the supervisor](scripts/qualification_recovery.py). Omit secrets, clocks and live gates. Set the
approved region in the sheet for both deployment and cleanup. This scenario permits `us-east-1`,
`us-east-2`, or `us-west-2`. The qualification locator still supplies the operator profile and token
source.

From the frozen checkout, run
`python3 -B qualification/scripts/qualification_recovery.py ../run-sheet.json check` offline. After
approval for this exact candidate, deployment and scoped teardown, replace `check` with
`run --approve <full-candidate-sha>`. The supervisor waits for a separate `launchd` watchdog with
`caffeinate` before starting the one-shot test. Use `status` to read the last events. Preserve
`evidence/progress.jsonl`, `evidence/results.json` and `supervision/` privately. A verified cleanup
does not imply a passing test. Check all scenario results.

If the worker exits after starting work without verified cleanup, the watchdog checks the original
project and AWS account and attempts scoped teardown within the remaining cleanup window. It never
restarts the scenario. Review any unresolved cleanup immediately. Keep the Mac plugged in, awake,
logged in and connected with valid SSO access. The watchdog runs locally. The $49 estimate includes
$24 for work, $15 for fixed costs and $10 for cleanup. AWS may bill more if resources remain active.

## Execute and capture

Record each check using the statuses in the [qualification policy](policy.md#results-and-retention).
Explain inapplicable probes and preserve original failures after a corrected attempt. Assign an
owner to each shared check. Report approaching limits while work continues. If access is lost, an
approved limit is reached or a safety check fails, stop new work and begin scoped recovery.

When a failed image later builds, compare the failed and passing candidates in the runtime summary.
Record model and runtime pins, instance type, context, failure, settings changed, and the outcome of
each retry. Keep unsuccessful experiments and changes to the test harness in the summary. Add an
[inference fix](../internal/catalog/inference-configs.yaml) only when the evidence identifies the
change that resolved startup. Key it to the failed build. Record a successful hardware change as a
suggestion, and check the scope against the campaign with `TestQualificationBuildFixes`.

### Serving workload checks

For an isolated run, build the image and then deploy the edge. A shared campaign deploys the edge
before the first build. Wait for both the image and edge to settle before deploying the service,
endpoint and key. Test detach and resume during the build and service deployment. Verify that the
task, worker and service keep their identities.

Every serving row checks effective configuration, authenticated inference and streaming, context
boundaries, usage and operational privacy, CUDA startup, execution precision and a no-op plan.
Representative rows add measurements, overlap and applicable family probes. Isolated runs also
exercise key limits, rotation, scale to zero, restoration and replacement. Only the regression
exercises deliberate staging failure and retry.

The runner reserves a separate cleanup window for the project. Each private `results.json`
identifies the mode, candidate, binaries, manifest, applicable checks, controls and ordered
outcomes. Use it to update the [results template](result-template.md) after reviewing the evidence.

The overlap check suspends `AZRebalance` if active, restores the original state after returning to
one instance, and leaves it suspended until teardown on failure. Record the state; this does not
qualify production AZ rebalancing. A gated tokenizer generator has temporary access to the existing
project secret; terminate it before revoking that access. Use the pinned tokenizer backend and
dependencies; the measurement method and known limits accompany
[the recorded results](results/vllm-0.34.0.md#measurements).

For autoscaling, declare the candidate target and traffic before testing. Compare fixed-fleet
latency/errors/rejections/throughput with the preceding-minute concurrency metric, then observe
bounded scale-out/in and replacement or telemetry loss. Missing/stale/incomplete fleet observations
must create a gap, not a false zero or partial average. Track target membership and cold-start
delay; do not infer an optimal target from one row. See
[operator guidance](../docs/03-guides/service-autoscaling.md) and
[scaling tests](../test/e2e/service_scaling_aws_test.go) for current behavior.

### WAF chat body probes

After authorized preflight, use one fixed-capacity authenticated service on its own managed ALB. Set
`LVX_WAF_TEST_ENDPOINT` to the ALB origin, `LVX_WAF_TEST_MODEL` to the served model, and
`LVX_WAF_TEST_KEY` to the test key in a private process environment. Keep the key out of commands
and transcripts. Run `python3 qualification/scripts/qualification_waf_probe.py <phase>` after each
[policy deployment](../docs/03-guides/aws-waf-edge.md) has propagated. Use `strict` for the
baseline, `count` after switching to count, and `rollback` after restoring strict.

In strict mode, require 8,191 bytes to succeed and 8,193 bytes to be blocked. Record the 8,192-byte
response in [operational findings](results/feature-coverage.md#operational-findings) and attribute
each 403 to the expected rule using CloudWatch metrics. Separately verify that policy changes
preserve the ALB, ACL and rate, that the count override and non-chat block are active, and that a
settled deploy is a no-op. Test rate rejection and recovery only if authorized. Disable WAF and
verify ACL disassociation and deletion before teardown.

### ECR runtime cache expiration

Freeze the baseline and candidate before live work. Use the baseline CLI to seed a policy-free
pull-through repository in a disposable project. Switch to the candidate and exercise the old
bootstrap guard. Rerun bootstrap to provision the repository creation template, then refresh Docker
Hub credentials and deploy to add policies to existing caches. Verify the existing policy with
`aws ecr get-lifecycle-policy`. Pull from a different upstream path to create a repository and
verify that it inherits the same policy. Run the lifecycle preview and confirm it retains fresh
images. Repeat reconciliation and confirm equivalent policies are retained. Use a disposable
conflicting policy to verify that preflight and deploy report the conflict, then restore the
expected setting and retry.

For a representative build, record the exact model revision and runtime digest. Populate the pinned
runtime cache, remove that digest from the disposable repository, and confirm the cache miss before
running one image build. Require the same digest in ECR, an available AMI, and a settled deploy.
Keep the edge and services disabled. Confirm that the retention policy survives the refill. If local
Docker Hub resolution is blocked by an interactive credential helper, use a private, isolated Docker
config for the public registry lookup. Keep the normal Docker Hub token in the qualification
launcher for the cloud pull-through rule.

An authorized accelerated expiration check uses a separate disposable ECR fixture and a one-day
policy, with compute disabled. Record the push time and the ECR lifecycle action. Confirm the
repository survives, then prove the same image can be refilled. Keep time for cleanup and verify AWS
access for the entire observation. A preview or manual deletion cannot demonstrate that the
scheduler ran. Evidence from the one-day fixture covers accelerated expiration.

After teardown, check the ECR repositories, exact pull-through rule, and repository creation
template directly. Purge dry-run should report an empty inventory for the disposable project. The
shared ECR service-linked role remains available to other projects.

## Cleanup and disposition

Record pre-delete audit, supported cascade/delete, post-delete audit, and direct inventory for every
resource category the row could create: instances/workers, AMIs/snapshots/volumes, ASGs,
networking/load balancers, certificates/DNS, buckets, logs, secrets, IAM/bootstrap, runtime caches,
and temporary access. Resolve exact project/resource IDs; do not broaden scope when a dependency
blocks deletion. A test cleanup callback or tag scan alone is not absence proof. Record the scope
and limitations, external-record cleanup, manual recovery, and private evidence retention. Destroy
temporary credentials when finished; keep plan/state until cleanup is verified. Incomplete cleanup
leaves the row open, not PASS.

Scan retained transcripts and operational/usage evidence for credentials, auth headers, prompts,
responses, request bodies, client identifiers, presigned URLs, and raw paths/queries/headers. Commit
sanitized assertions and aggregates only. A run passes only when all required assertions, privacy
checks, accepted deviations, and cleanup pass. Maintainer approval and default promotion remain
separate decisions governed by [qualification policy](policy.md).

## Original evidence

After each run, update the [appropriate summary](policy.md#results-and-retention). Include the
tested revisions, binary hashes, outcomes, and limitations so someone with a fresh checkout can
assess the result. For shared checks, record the
[tested configurations](results/feature-coverage.md#tested-configurations).

Keep originals outside the checkout. Store each archive's location, source revision, SHA-256, and
inventory of attempts with the private records. Before retiring individual reports, preserve unique
findings in the summary and verify the archived copy against its checksum.
