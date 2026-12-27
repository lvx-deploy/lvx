# Qualification policy

Qualification records what LVX Deploy exercised on an exact candidate and configuration. Users
should read [tested deployments](../../docs/05-references/tested-deployments.md). Maintainers use
the [runbook](runbook.md) to execute checks and [results](README.md) to assess outcomes. The
[supported-inference guide](../../docs/03-guides/supported-inference.md) owns support claims.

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
[tested deployments](../../docs/05-references/tested-deployments.md).

## Runtime promotions

The development default is `vllm@v0.34.0`, changed at the maintainer's request on December 5, 2026
so omitted runtime selection matches the tested text-only integrations. Eight bounded v0.34.0 rows
passed on different candidates, including an internal T4 fixture. This default-selection decision
does not approve a final release candidate. See the
[recorded disposition](results/vllm-0.34.0.md#default-selection). Choose the final frozen candidate,
assess intervening changes, and record required reruns or justified reuse. Separate candidate passes
do not establish a same-candidate matrix.

For later runtime promotions, the default representative live suite is:

| Row          | Coverage purpose                               |
| ------------ | ---------------------------------------------- |
| `regression` | T4 and shared lifecycle/failure/retry checks   |
| `general-g5` | Default G5 path and bounded text-chat behavior |
| `general-g6` | Representative Qwen workload on L4             |
| `large`      | Native FP8 workload on L40S                    |

Retain offline configuration, acquisition, command-generation, and response-shape coverage for every
family. Add compact, Ministral, Llama, or Gemma rows when changes affect their architecture,
loading, templates, precision, acquisition, or API behavior. If impact is uncertain, rerun the
affected row; broad loading or serving changes may require the full matrix. Apply this assessment to
CLI changes as well as runtime changes. A required failure, block, or unrun check is not a pass;
preserve privacy, recovery, and cleanup assertions.

Keep measurements attached to their tested inputs and dates. Unchanged examples do not require fresh
benchmarks for every upstream release. Record actual reruns and gaps, and obtain maintainer approval
tied to the final candidate before changing defaults or public support. Discovery and release
numbering do not promote a runtime automatically.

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
