# Qualification result template

Use this checklist to update the [appropriate summary](policy.md#results-and-retention). Create a
new summary only for a new runtime version.

For operational checks, add or update a row in
[operational findings](results/feature-coverage.md#operational-findings). Record the area, outcome,
and limits of the check. Put significant failures and corrections, outstanding work, and tested
configurations in the shared sections below the table. Use the same date or candidate throughout so
readers can trace the result.

Record the date, outcome (`NOT RUN`, `PASS`, `FAIL`, or `BLOCKED`), and maintainer decision
(`PENDING`, `APPROVED`, or `REJECTED`). Use `IN PROGRESS` for an active check and record which
observations are still required. Include reviewer, date, conditions, and any separate release or
runtime promotion decision.

## Inputs and scope

Record candidate commit and CLI/sidecar hashes, model repository/revision, runtime tag/digest,
region, build/service instance, serving settings, and reviewed resource/time/spend bounds. Record
manifest path/hash for manifest-driven runs; never attribute a later manifest to historical
execution. Distinguish multiple candidates rather than implying one candidate passed the whole
campaign.

## Runtime and model outcomes

| Configuration / candidate | Required checks and result | Inapplicable or unrun checks | Scope and limitations |
| ------------------------- | -------------------------- | ---------------------------- | --------------------- |
|                           | `NOT RUN`                  |                              |                       |

For a shared campaign, record the approved concurrency, actual build batches, retained weights and
caches, and service order. Include elapsed times for setup, shared staging, each build batch,
service deployment, measurements, resets and teardown. Count overlapping builds once per batch.
Record a failed build separately from any service checks that never started. Identify the isolated
regression that covered lifecycle checks. Mark untouched rows `NOT RUN` when a shared prerequisite
failed.

Identify owners of shared operational checks. Keep measurements with their actual inputs, method,
samples, output lengths, failures, and dates. Separate cold start from warm latency; dated price
estimates are not actual billing.

## Failures, corrections, and cleanup

Summarize meaningful failed/blocked attempts, changes, deviations, manual recovery, temporary
controls, and their final disposition. Record teardown, audit and direct inventory scope, and
cleanup exceptions. Omit credentials, payloads, account IDs, raw logs, and private file paths.

## Decision and next action

For a [runtime promotion](runbook.md#review-a-completed-qualification), compare the tested settings
with the proposed defaults. Record each workaround, its source, evidence for keeping or omitting it
on the new pins, and any required retest or optional experiment. Identify the proposed CLI revision
and runtime digest, then record the recommendation separately from maintainer approval.

State unresolved defects/review, candidate changes requiring reruns or justified evidence reuse, and
the exact claim approved. A pass is separate from approval and runtime promotion. Link public
tested-deployment results where applicable.

Keep raw data in [private evidence storage](runbook.md#original-evidence).
