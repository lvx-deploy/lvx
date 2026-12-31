# Qualification evidence

If you’re evaluating LVX Deploy, start with
[tested deployments](../docs/05-references/tested-deployments.md) for model and GPU combinations and
[supported inference](../docs/03-guides/supported-inference.md) for the current support contract.

Maintainers can [prepare and watch a shared campaign](runbook.md#run-a-supervised-campaign) with
`./qualification/qualify`. Start the watcher as soon as preparation prints an attempt ID.

For qualification results, choose the summary that matches your question.

- [vLLM 0.36.0 review](results/vllm-0.36.0.md) covers the offline comparison, the passing AWS T4
  regression, the [G5/G6 audit failure](results/vllm-0.36.0.md#aws-g5-and-g6-pilot) and the
  [retry blocked by EC2 capacity](results/vllm-0.36.0.md#g5-and-g6-capacity-retry). The
  [Ohio pilot](results/vllm-0.36.0.md#ohio-g5-and-g6-pilot) passed G5 and reached the deadline
  during G6 measurement. The [Ohio G6 retry](results/vllm-0.36.0.md#ohio-g6-retry) lost AWS access
  before service testing. Cleanup passed after sign-in. The
  [next Ohio run](results/vllm-0.36.0.md#ohio-g6-completion) passed all 12 G6 checks and teardown.
  The [Ohio Qwen 4B and Ministral campaign](results/vllm-0.36.0.md#ohio-qwen-4b-and-ministral) built
  both images. A runner error blocked Qwen overlap before Ministral service testing. Final teardown
  passed.
  [Ohio capacity blocked the retry](results/vllm-0.36.0.md#ohio-qwen-4b-and-ministral-capacity-retry)
  before either worker launched. The post-delete audit failed. Independent inventory confirmed no
  live resources remained.
  [Northern Virginia](results/vllm-0.36.0.md#northern-virginia-qwen-4b-and-ministral) passed Qwen
  4B, Ministral and final cleanup. A
  [partial image launch](results/vllm-0.36.0.md#northern-virginia-partial-image-launch) blocked the
  next campaign. Independent inventory verified cleanup. The
  [supervised retry](results/vllm-0.36.0.md#northern-virginia-supervised-campaign) passed Gemma,
  Qwen 27B and Llama after SSO recovery. A separate inventory review confirmed cleanup. All eight
  configurations passed across the recorded revisions. The
  [automatic L4 check and default decision](results/vllm-0.36.0.md#default-selection) cover the
  128-sequence limit and promotion of 0.36.0 for new images.
- [vLLM 0.34.0 results](results/vllm-0.34.0.md) cover tested workloads, configurations, and
  measurements.
- [Feature coverage](results/feature-coverage.md) covers operational checks, known limitations, and
  outstanding work.

Some results predate the public repository. Their commit IDs refer to the private development
history and won't resolve on GitHub. The original IDs and binary hashes identify the builds we
tested. Those results don't establish that the first public commit passed the same checks.

To plan or run live checks, use the [qualification policy](policy.md) and [runbook](runbook.md).

For the live plan, state, test progress and logs,
[find the private project workspace](runbook.md#find-a-qualification-project).

If a run stops, [diagnose the failure](runbook.md#diagnose-a-qualification-failure) and check
cleanup. For a paused campaign,
[review the options for its retained project](runbook.md#pause-or-resume-a-shared-campaign).

After each run, update the runtime version summary or the shared feature summary. Use the
[template](result-template.md) and follow the [retention policy](policy.md#results-and-retention).
Full reports stay in [private evidence storage](runbook.md#original-evidence).

The [campaign manifests](campaigns/) remain immutable test inputs under `test/e2e/`; they are
separate from execution results and do not authorize cloud work. Markdown and link checks cover this
evidence folder; the website imports none of it as standalone pages.
