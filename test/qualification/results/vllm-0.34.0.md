# vLLM 0.34.0 deployment results

In November 2026, LVX Deploy successfully built and served seven model/instance type configurations
as authenticated APIs on AWS. Each completed 150 measured streaming requests without failures. A
separate small-model test on a T4 GPU also passed its deployment and recovery checks.

**Review status:** these tests passed on several recorded development versions. Maintainer review
and the choice of a final release test version are still pending. The CLI now defaults to
`vllm@v0.34.0`; see [default selection](#default-selection). The results do not establish that every
configuration passes on the current code or one final release version.

This is the maintainer results summary, updated **December 24, 2026**. For a short introduction to
the tested models, see [tested deployments](../../../docs/05-references/tested-deployments.md).

## What we tested

The November tests used `vllm@v0.34.0`, `x86_64`, one NVIDIA GPU per instance, and an **8,192-token
combined prompt and output limit**. The image-build worker and the service used the same instance
type. The seven configurations below ran in Northern Virginia (`us-east-1`). Each model link points
to the exact revision tested. The candidate column identifies the CLI commit that passed for that
row. The [campaign manifest](../../e2e/testdata/qualification/campaigns/vllm-0.34.0.json) was
prepared later and may differ from the original test inputs.

| Model                                                                                                                                  | Instance      | GPU  | Weight precision | Test date  | Candidate  |
| -------------------------------------------------------------------------------------------------------------------------------------- | ------------- | ---- | ---------------- | ---------- | ---------- |
| [Qwen3.5 4B](https://huggingface.co/Qwen/Qwen3.5-4B/tree/851bf6e806efd8d0a36b00ddf55e13ccb7b8cd0a)                                     | `g6.xlarge`   | L4   | BF16             | 2026-11-25 | `ccd8d08c` |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)                                     | `g5.xlarge`   | A10G | BF16             | 2026-11-29 | `738a7123` |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)                                     | `g6.2xlarge`  | L4   | BF16             | 2026-11-26 | `562d05d9` |
| [Ministral 3 8B Instruct](https://huggingface.co/mistralai/Ministral-3-8B-Instruct-2512/tree/d2ff65a33fc5f72d77a65a2bc366feefd44ca320) | `g6.2xlarge`  | L4   | Native FP8       | 2026-11-28 | `ecc902ea` |
| [Llama 3.1 8B Instruct](https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct/tree/0e9e39f249a16976918f6564b8830bc894c89659)         | `g5.2xlarge`  | A10G | BF16             | 2026-11-28 | `ea0aed56` |
| [Gemma 4 E4B-it](https://huggingface.co/google/gemma-4-E4B-it/tree/4ecc2ba63bcac23ba4a767fc87025b1450f84c9c)                           | `g6e.2xlarge` | L40S | BF16             | 2026-11-28 | `222608ad` |
| [Qwen3.8 27B FP8](https://huggingface.co/Qwen/Qwen3.8-27B-FP8/tree/c3a462cc3d38cf351f3b26cbd763469eeb74ef81)                           | `g6e.4xlarge` | L40S | Native FP8       | 2026-11-29 | `f0f0f8a1` |

The November 24 regression test used candidate `8e2d1f62` and
[Qwen2.5 0.5B Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct/tree/7ae557604adf67be50417f59c2c2f167def9a775)
on `g4dn.xlarge` (T4, FP16 execution) in Oregon (`us-west-2`). The BF16 checkpoints also used BF16
execution; the native-FP8 checkpoints used BF16 execution.

## What worked

Every configuration completed image build, service startup, authenticated model listing, chat
completions, and streaming through the load balancer and `lvx-auth`. The tests also checked:

- Leaving a deployment running and resuming it later.
- Usage logging and checks for sensitive data in usage and operational logs.
- GPU startup, numerical precision, the context limit, and a deploy with no changes.
- API key rate limits and rotation.
- Scaling to zero, restoring service, replacing an instance, and deleting the project.

The seven main configurations also passed a controlled overlap with two service instances. Qwen3.5
4B, both Qwen3.5 9B configurations, and Qwen3.8 27B FP8 passed separate reasoning checks in
streaming and non-streaming modes. Media rejection was checked for all seven except the native-text
Llama model. These were text chat tests; they do not establish multimodal support.

The T4 regression additionally tested deliberate interruption and retry of a model-staging worker.
That check was not repeated for every model. See
[operational findings](feature-coverage.md#operational-findings) for shared checks across
deployments.

## Measurements

All **150 measured streaming requests per main configuration succeeded**. A regional generator
called one fixed-capacity service through the load balancer and `lvx-auth`. The five test cases
varied prompt length and concurrency; each used five warmup requests and 30 measured requests, with
an output ceiling of 256 tokens. Input lengths included chat-template overhead. Qwen measurements
disabled thinking; separate reasoning checks allowed 2,048 output tokens.

These small samples describe the tested workloads; they do not establish production capacity or
provide a controlled ranking of model performance.

## Lessons and limitations

- **Startup can take time.** Some tests spent tens of minutes reading model weights alone. Allow
  additional time for image creation, startup, and cleanup.
- **Earlier failures matter.** Attempts encountered capacity and startup limits, AWS session
  interruptions, and a measurement tokenizer mismatch. A Qwen3.5 4B reasoning-stream failure
  remained unexplained; a later retry passed with a higher output allowance. Qwen3.5 9B on L4 passed
  after its scheduler limit was lowered to address a cache allocation failure.
- **GPU fit is specific to the tested configuration.** Gemma L4 attempts failed cache allocation or
  container creation; the L40S pass does not qualify those L4 configurations. Qwen3.8 27B attempts
  on `g6e.2xlarge` were blocked by capacity, so fit on that instance remains unknown.
- **Two-instance overlap was controlled.** Automatic Availability Zone rebalancing was temporarily
  disabled to keep the fleet within the test limit. These checks do not qualify automatic
  rebalancing in production.
- **Teardown passed with limits on verification.** The passing runs completed project teardown and
  checks found no recognizable remaining resources. The Qwen3.5 4B session expired before exact
  AMI/snapshot checks; an earlier L4 scheduler diagnostic required manual cleanup of late-created
  assets.

## Build fixes

On December 22, 2026, we compared the November results with the
[embedded catalog](../../../internal/catalog/inference-configs.yaml). Both fixes below used BF16,
text-only serving, 8,192 tokens and vLLM 0.34.0 at
`sha256:20fdb089454afbb324efa4110a2c025ff7b27cc1a086e07aa580b18df8ad1ce1`. This was an offline
review.

- **Qwen3.5 9B on `g6.2xlarge`**, revision `c202236235762e1c871ad0ccb60c8ee5ba337b9a`. On November
  26, `843902d7` failed because the default 256 sequences exceeded 238 available Mamba cache blocks.
  At 128 sequences, `9794ac35` reached inference health but timed out creating the AMI. The isolated
  retry `0c336a0e` and product build `562d05d9` both passed with 128. Only this target gets the
  automatic scheduler fix. No GPU memory fraction change was required. The December 22 Ohio rerun
  reproduced the failure with 241 blocks, passed at 128, and verified that a fresh image reused the
  saved fix and served authenticated inference. See
  [the December 22 recovery checks](feature-coverage.md#december-22-inference-catalog-recovery).
- **Gemma 4 E4B-it on `g6.2xlarge`**, revision `4ecc2ba63bcac23ba4a767fc87025b1450f84c9c`. On
  November 28, `7125ddba` failed KV cache allocation. The 64-sequence trial `11aa8f70` timed out
  creating the container. With a longer timeout, `28d223ed` reached the same cache failure at 64.
  After removing the override, `222608ad` passed on `g6e.2xlarge` with 24.65 GiB available for KV
  cache. The catalog suggests that instance and leaves the scheduler unchanged.

The November 29 **Qwen3.5 9B on `g5.xlarge`** build `5739413b` reached inference health. The
two-instance overlap check failed and `738a7123` passed with temporary `AZRebalance` suspension. The
[campaign](../../e2e/testdata/qualification/campaigns/vllm-0.34.0.json) specifies 128 sequences for
both 9B rows. Pass `--runtime-arg max-num-seqs=128` explicitly to reproduce `general-g5`. The
evidence does not show the default scheduler failing on G5.

The Qwen3.5 4B output allowance and Ministral measurement tokenizer were test changes. AWS capacity,
startup timeouts, image creation and fleet rebalancing belong in operational findings. None
establishes another per-model memory setting.

## Default selection

On December 5, 2026, the maintainer requested v0.34.0 as the development default after an omitted
`--runtime` selected v0.32.0 and rejected Qwen3.5 4B. The CLI now uses v0.34.0 for omitted
`--runtime` and `--runtime vllm`, matching the recognized text-only integrations and the runtime
used in this campaign. Explicit runtime versions and existing digest-pinned images retain their
selected versions.

This decision changes default selection; it does not approve the historical evidence as a final
release matrix. No new live AWS run was authorized by this change. Final candidate review, an impact
assessment, and required reruns or justified evidence reuse remain pending, including the updated
Qwen2.5/G5 quick-start combination.

## December 24 quick start

**BLOCKED by EC2 capacity.** The published quick start selected Qwen2.5 0.5B Instruct, vLLM 0.34.0
and `g5.xlarge` for both the worker and the single service instance in `us-east-1`. The plan used
the default inference settings. Strict preflight passed. EC2 initially rejected the instance
profile, then returned insufficient capacity on six launch attempts across the two project subnets.
No worker started. The image build, authenticated requests, streaming, privacy and no-op checks were
**NOT RUN**. Teardown and follow-up inventory passed. The
[December 24 G5 summary](feature-coverage.md#december-24-g5-checks) records the candidate, pins,
limits and cleanup checks. Maintainer review is pending.

The separate [image recovery replay](feature-coverage.md#failures-and-corrections) built a Qwen2.5
0.5B Instruct AMI on `g5.xlarge` with an 8,192-token context and 128 sequences. It used explicit
settings and stopped at image readiness. The default quick start and its serving checks remain
unverified.

## Maintainer follow-up

Before release promotion or expanding support claims:

- Choose the final code version and decide which tests to rerun based on changes since each recorded
  run. Record any justification for reusing earlier evidence.
- Review the overlap controls, reasoning limits, tokenizer and access fixes, and
  [cleanup exceptions](#lessons-and-limitations).
- Assign a reviewer and record the decision and date. This summary grants no approval.
- Reconcile actual AWS billing before making cost claims. Production availability, capacity
  guarantees, and broader workloads require their own evidence.

The [runtime promotion policy](../policy.md#runtime-promotions) explains how to choose
representative reruns and when a model family requires more testing.
