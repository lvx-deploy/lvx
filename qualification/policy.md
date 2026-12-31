# Qualification policy

Qualification records what LVX Deploy exercised on an exact candidate and configuration. Users
should read [tested deployments](../docs/05-references/tested-deployments.md). Maintainers use the
[runbook](runbook.md) to execute checks and [results](README.md) to assess outcomes. The
[supported-inference guide](../docs/03-guides/supported-inference.md) owns support claims.

## Choose the checks

Start with the current results and the assertion that requires evidence. Use a representative
workload for a runtime promotion and a narrow scenario for a feature-specific gap. Freeze inputs and
authorize account/profile/region, resource/time/spend bounds, and cleanup ownership before live
work. Ordinary tests skip AWS mutation; a manifest or an old run does not authorize a new one. For
an explicitly authorized run, check the existing
[credential locator](runbook.md#qualification-credentials) before asking for setup again.

## Results and retention

Choose the summary by what the check establishes. Update it after each run using the
[results template](result-template.md) as a checklist.

- **Runtime and model coverage.** Keep one `results/<runtime>-<version>.md` per runtime version. Add
  models, instance types, candidates, and reruns to that file. For example, a new GPU tested with
  vLLM 0.34.0 belongs in [vllm-0.34.0.md](results/vllm-0.34.0.md). For a new version, create one
  summary and link it from the [index](README.md).
- **Operational features.** Update the
  [operational findings table](results/feature-coverage.md#operational-findings). Add a row for a
  new check or update the existing row on a rerun. Keep each outcome and its limits easy to scan.
  Use the shared sections below the table for failures and corrections, outstanding qualification,
  and tested configurations. If a run covers both kinds of checks, link the summaries and record
  each finding once.

Keep reusable procedures in the [shared runbook](runbook.md) and executable checks in the test suite
or scripts. Do not add Markdown files for attempts, retries, debugging sessions, implementation
plans, or individual run sheets. Get explicit maintainer approval before adding a new category of
qualification document.

Summarize what changed. Keep the date, exact candidate and binary, model and runtime pins,
measurements, applicability, and shared check ownership together. Preserve meaningful failures,
corrections, limitations, cleanup exceptions, review decisions, and next actions. A later manifest
cannot identify an earlier run. Keep candidates distinct and retain original failures alongside
successful reruns.

Record `PASS`, `FAIL`, `BLOCKED`, or `NOT RUN` and explain inapplicable checks separately. Use
`IN PROGRESS` while a check is running or awaiting an observation, and record the condition that
will close it. Incomplete cleanup leaves a check open. A pass alone grants neither release approval
nor runtime promotion.

Keep raw reports, logs, and per-attempt data outside the repository. Follow
[evidence retention](runbook.md#original-evidence) before pruning anything. Never discard unique
uncommitted evidence. Publish only successful combinations and what they demonstrated in
[tested deployments](../docs/05-references/tested-deployments.md).

## Runtime promotions

The development default is `vllm@v0.36.0`. The maintainer approved
[default selection](results/vllm-0.36.0.md#default-selection) on December 30, 2026 after all eight
configurations and a separate L4 scheduler check passed. Keep the
[0.34.0 decision](results/vllm-0.34.0.md#default-selection) with its original evidence. The results
span multiple CLI revisions. Review the final release candidate separately and record any required
reruns or justified reuse.

Use the [release assessment](../MAINTAINING.md#decide-whether-to-run-live-tests) to decide whether
the benefit warrants testing. Check every campaign row offline before requesting live work. For a
default change, the minimum representative live suite covers four rows.

| Row          | Coverage purpose                               |
| ------------ | ---------------------------------------------- |
| `regression` | T4 and shared lifecycle/failure/retry checks   |
| `general-g5` | Default G5 path and bounded text-chat behavior |
| `general-g6` | Representative Qwen workload on L4             |
| `large`      | Native FP8 workload on L40S                    |

Keep offline configuration, acquisition, command generation and response checks for every family.
Assess changes in both the CLI and the runtime, including intermediate releases.

- For scheduler or memory changes, include each affected GPU and precision. Recheck any
  version-specific cache workaround on the exact target before carrying it forward.
- For model loading, tokenizer, template, reasoning or API changes, add the affected rows
  (`compact`, `mistral`, `llama`, `gemma`) to the representative suite. A targeted diagnostic alone
  cannot qualify a new default.
- For CUDA, PyTorch, Python, container or shared serving changes, start with the full campaign
  (currently eight rows). Narrow it only with evidence that isolates the impact. Include any row
  whose impact remains uncertain.

Record the reason for each inclusion or omission. Preserve privacy, recovery and cleanup checks. A
required failure, block or unrun check prevents promotion.

Keep measurements attached to their tested inputs and dates. Unchanged examples do not require fresh
benchmarks for every upstream release. Record actual reruns and gaps, and obtain maintainer approval
tied to the final candidate before changing defaults or public support. Discovery and release
numbering do not promote a runtime automatically.

### Evidence for inherited settings

A passing row qualifies the arguments and hardware it actually used. Before recommending a default,
[compare those settings](runbook.md#review-inherited-settings) with a new image that omits the
runtime version and any manual workaround. Separate three decisions.

- **Explicit configuration.** Keep a tested setting in a recipe with its scope and limitations. A
  successful override alone cannot establish that the runtime needs it.
- **Automatic fix.** Keep existing rules pinned. For a new fix, establish the matching failure and
  successful recovery on the exact model revision, runtime digest and instance type. A successful
  unmodified run needs no new fix.
  - To retain a previously verified workaround, compare a confirmed inference startup failure
    without the setting with a pass using it on the candidate. Match the model revision, runtime
    digest, GPU, context and other serving settings. Verify the effective arguments in both builds.
  - If only the underlying exception is missing, record the symptom and the unknown cause. Reuse the
    comparison without repeating the failure. Infrastructure failures, conflicting evidence and
    unverified settings do not qualify.
  - Add a separate pinned rule. Before promotion, verify automatic selection on a fresh image,
    authenticated inference and cleanup. Preserve the older runtime’s evidence and rules.
- **Different hardware.** A pass on a larger GPU applies to that GPU. A smaller GPU is optional
  unless the proposed behavior or support claim depends on it.

Resolve any gap that affects the proposed default or narrow the recommendation to the demonstrated
behavior. Record optional experiments separately. Reuse unaffected evidence with a reason. Recheck
only the affected paths unless the change has wider impact. Follow the
[promotion procedure](runbook.md#change-the-recommended-runtime) after review.

### Qualification modes

Review [the remaining queue](runbook.md#review-the-qualification-queue) before each attempt. Keep
the original evidence and candidate revision for every pass. Approve spending and time limits
independently. Uncapped spending requires an explicit decision. Resource limits, operation timeouts,
current prices, monitoring, cleanup reserves and retention approvals still apply.

**Placement and capacity.** [Plan four available zones](runbook.md#choose-qualification-zones) for
fresh workload tests, or three where only three are available. Check offerings for all required
instance types. A shared campaign may [retry an image batch](runbook.md#retry-image-worker-capacity)
within budget only after confirming that EC2 rejected the launch across all zones and no worker
started. Preserve the failure evidence. Partial launches and uncertain outcomes block the batch.
Only separate idle retention approval permits a pause after retries are exhausted.

**Lifecycle regression.** Run `regression` in a fresh project once per frozen candidate. It owns
cold provisioning, deployment recovery, rate limits, key rotation, scale to zero, restoration,
replacement checks and deliberate CPU staging failure and retry. Record the exact candidate for that
evidence. When only the harness changes, review the diff before reusing earlier evidence. Record
what was reused and why, or rerun the regression. Never relabel an earlier pass.

**Runtime compatibility.** Use one [shared campaign](runbook.md#shared-compatibility-campaign) for
an approved group of representative rows. Keep separate image builds on each specified GPU. An AMI
built on G5 and served on G6 would leave the G6 build untested. Reuse staged weights only for the
same repository and revision. Use [automatic scheduling](runbook.md#shared-compatibility-campaign)
within the approved limits. Run up to two initial image workers. Once that batch verifies, one
detached worker can run alongside a single-instance service. Confirm worker termination before
scaling. Keep one deployment writer and one service at a time. A shared failure or uncertain launch
stops the campaign.

Each row owns its service, endpoint, key, load generator, measurements, applicable reasoning and
media probes, and two-instance overlap. Check startup, authentication, streaming, context, execution
precision, privacy and no-op deployment on every row.

**Isolation.** Use the existing single-row test for cold-cache checks, uncertain shared state,
failure reproduction or changes to shared behavior. It also exercises key and replacement checks on
that configuration. Add isolated coverage when a change could affect the shared lifecycle
differently on another GPU or model.

An [explicitly approved pause](runbook.md#pause-or-resume-a-shared-campaign) can retain a verified
idle project after setup, staging, an image batch or a service reset. A verified SSO pause requires
a confirmed sign-in failure and independent inventory access. A separate
[verification hold](runbook.md#recover-a-completed-step) requires explicit approval for potentially
active resources. Require fresh live verification before reusing any saved work. If SSO interrupts
the last reset check after verified resource removal, keep that row blocked until the full
verification succeeds. Preserve the original result. Resume only the same candidate with fresh
approval and reverified resources. Require a clean audit before reusing settled work.
[Active recovery](runbook.md#recover-active-work) can reattach to a verified deployment watch, reuse
consecutive service passes and collect a confirmed benchmark command. Verify the original resources
before continuing network setup, a media probe or a scaling operation. Interrupted deletion may
continue only toward verified absence. Project teardown closes the campaign to further tests.
Holding live compute and temporary access on credential expiry requires separate explicit approval.
Retention does not count as cleanup or a pass. Every other interruption requires operator review
before recovery.

A failed shared prerequisite blocks the campaign. Mark untouched rows `NOT RUN`. A local failure
remains a failure even if later rows pass. Stop on unsafe or ambiguous failures and on any failed
reset. Report final cleanup separately. All required checks and project inventories must pass before
recommending promotion.

## Support expansion

A new workload, hardware class, runtime, or API route must meet all five gates:

1. **Demand:** record the blocked user task, demand evidence, and smallest useful boundary. Explain
   why an unverified evaluation path is insufficient.
2. **Owned configuration:** define a small stable schema, defaults, validation, metadata-derived
   settings, compatibility/update behavior, and inspection or cleanup if support is narrowed.
   Arbitrary engine flags/environment passthrough do not meet this requirement.
3. **Pre-spend policy:** known-incompatible create/update/rebuild/retry/rollout work must fail
   before provider mutation. Define and test supported, unverified, unsupported, and cleanup-only
   cases. Unknown compatibility requires explicit acknowledgement without a support claim;
   inspection/cleanup stay available.
4. **Repeatable matrix:** pin candidate and model/runtime identities, region, hardware,
   routes/response shapes, auth, and observability. Every advertised combination requires its
   applicable workload checks and maintainer-approved evidence. Optional, blocked, or unrun rows are
   not advertised as passes.
5. **Operational parity:** prove bounded failure diagnostics/nonzero exit and truthful state,
   resource-preserving detach/resume, auth, limits, privacy and usage logs, no-op, scale/restore
   where applicable, key reload/rotation, and teardown/audit/direct inventory. Feature-specific
   workers must meet the same failure/resume/logging/cleanup bar. Shared checks require explicit
   ownership and an impact assessment.

Approve the narrow proposal, define configuration/policy, implement guards and offline contracts,
implement the provider lifecycle, run and review the matrix, then update supported inference and
other public claims. A container start, catalog entry, new GPU, or new release alone does not expand
support to another workload, runtime, or route. Until the applicable evidence is approved, keep the
proposal experimental and preserve failed attempts or narrow its scope.
