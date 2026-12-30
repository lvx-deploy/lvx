# Qualification maintainer guide

## vLLM release reviews

Follow the [release assessment](../MAINTAINING.md#review-a-vllm-release) and the
[qualification skill](../.agents/skills/qualify-vllm/SKILL.md). Review every stable release, including
skipped versions. Explain the benefit to users separately from the tests required. Draft a public
decision with a reason and next step for each version. Keep the
[release status](../docs/03-guides/supported-inference.md#vllm-release-status) consistent with
maintainer decisions. Get authorization before posting, running AWS tests or promoting a runtime.

Keep lifecycle regression isolated. For approved compatibility rows, follow the
[shared campaign procedure](runbook.md#shared-compatibility-campaign). One runner
owns the project, budget and final teardown.
[Run to completion](runbook.md#confirm-the-work-window) by default. Confirm a
spending ceiling or explicit uncapped approval and an independent cleanup reserve. Set a work
deadline only when requested. Never shorten it to match a forecast or credential expiry. Use
[operator controls](runbook.md#control-an-active-run) for an authorized abort or
pause. Distinguish a verified pause from a
[savepoint awaiting verification](runbook.md#recover-a-completed-step). Only hold
unverified resources with separate approval. Verify teardown or report continuing charges.
[Plan four zones or all three](runbook.md#choose-qualification-zones) and confirm
build concurrency and CPU staging. Use one deploy per batch except for
[verified pre-launch capacity retries](runbook.md#retry-image-worker-capacity).
For new [supervised campaigns](runbook.md#run-a-supervised-campaign), use one worker until
selective partial recovery is proven. Use automatic scheduling within that limit. Test one
service at a time after its build verifies. In approved two-worker harness runs, follow these rules.
Allow one later build during single-instance checks within approved limits. Verify worker
termination before scaling. Stop if setup, staging or a build fails, or a row cannot restore the
verified baseline. Keep unattempted rows marked `NOT RUN` and report cleanup separately. Never chain
isolated AWS scenarios in a shared project. On failure or pause,
[review the evidence](runbook.md#diagnose-a-qualification-failure) and recommend
a next action with confidence, cost and applicable recovery options.
