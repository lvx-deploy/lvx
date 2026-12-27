# vLLM 0.34.0 deployment results

In November 2026, LVX Deploy successfully built and served seven model/instance type configurations
as authenticated APIs on AWS. Each completed 150 measured streaming requests without failures. A
separate small-model test on a T4 GPU also passed its deployment and recovery checks.

The November tests used several development versions and still await maintainer review.
The [December 27 quick start](#december-27-quick-start) failed on `f81b719` and
[passed on a fresh project](#december-27-quick-start-rerun) after the fix in `570421f`.
The CLI [defaults to vLLM 0.34.0](#default-selection). The results do not establish that every
configuration passes on a single release candidate.

This is the maintainer results summary, updated **December 27, 2026**. For a short introduction to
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
assessment, and required reruns or justified evidence reuse remain pending.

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
settings and stopped at image readiness. It did not exercise the default quick start or the API.

## December 27 quick start

**FAIL on first deployment.** The standalone macOS ARM64 CLI built from
`f81b719250c9179b60d9775d8e4a5ffdf801af30` passed strict preflight and built a ready AMI.
The service passed both CUDA probes and started inference. The load balancer stayed unhealthy.
The local inference health check returned HTTP 200, but `lvx-auth` repeatedly exited while
reading its missing S3 manifest. The installed sidecar matched the embedded binary and the role
had read permission for the expected object.

The pre-service check used the bucket recorded when the plan was built. On a new project it
skipped the manifest write even though an earlier phase created the bucket. We stopped the
readiness watch. The cleanup routine resumed deployment before deleting the service. With the
bucket now recorded, the manifest appeared, the sidecar health check returned HTTP 200, and the
service, endpoint and key became active. This recovery does not qualify the first deployment.
Authenticated model listing, chat, streaming, usage and operational privacy assertions, and the
settled no-op checks were **NOT RUN**.

### December 27 inputs and disposition

- The run used the [December 24 model and runtime pins](feature-coverage.md#december-24-g5-checks)
  from the same campaign manifest. Both the image worker and the single fixed-capacity service used
  `g5.xlarge` in `us-east-1`. The CLI selected the defaults with no runtime argument overrides.
- One disposable project used two zones, one NAT gateway and a public HTTP endpoint. The limits
  were two GPUs, eight G/VT vCPUs, four hours of work, two hours for cleanup and $30 total,
  including $10 reserved for cleanup. Actual charges remain unreconciled.
- CLI SHA-256 was `3c5b1272b462769c75ef04ab18e9dc795e0c745c3c0b075586d1a1f04e9de7ec`.
  Linux AMD64 `lvx-auth` SHA-256 was
  `ab22c28992fbf5a487dad65324defe29efb5d3d4b061359fea66ef646d5d0af4`.
- **Cleanup passed.** The pre-delete audit, cascade teardown, post-delete audit and scoped purge
  preview passed. Direct inventory confirmed both instances terminated and no live project
  resources remained across compute, storage, networking, logs, secrets, IAM, bootstrap and ECR.
  Four lingering tag records matched the terminated instances, deleted NAT gateway and removed
  snapshot. The retained transcript scan found no sensitive payloads. No DNS or certificates
  were used.
- An offline regression reproduced the incorrect order. PR #4 changed the pre-service check
  to account for a bucket created earlier in the same deployment.

### December 27 quick start rerun

**PASS on a fresh project.** Candidate `570421f761f21c3e6a71a1b48dc1e08560760b10` used the
[same pins, settings and limits](#december-27-inputs-and-disposition) as the failed attempt.
The standalone macOS ARM64 CLI deployed Qwen2.5 0.5B Instruct with vLLM 0.34.0 on
`g5.xlarge` in `us-east-1` without a detach, resume or manual change.

- CLI SHA-256 was `9a4d4fff69c964d129189573bcdbfe18f748a955e1b09a807a86c36b33a898ca`.
  Linux AMD64 `lvx-auth` SHA-256 was
  `73707a51ec0c2e46f785ab33ace08ad6383f5b508deab127d1217211b8e99e94`.
- Strict preflight, image build, staged sidecar verification and worker termination passed. The
  S3 manifest timestamp preceded EC2 service launch by 18 seconds. CUDA startup and execution
  precision checks passed. Inference became healthy with zero Docker restarts.
- Model listing rejected missing and invalid keys with HTTP 401. Authenticated model listing
  and both streaming and non-streaming chat passed. Usage and operational log privacy checks
  passed. A second plan and deploy each reported zero operations.
- **Cleanup passed.** The pre-delete audit, cascade teardown, post-delete audit and scoped purge
  preview passed. Direct checks confirmed both instances terminated and the AMI and snapshot
  were gone. No live project resources remained across compute, storage, networking, logs,
  secrets, IAM, bootstrap or ECR. Four stale tag records matched the two terminated
  instances, deleted NAT gateway and removed snapshot. The transcript scan found no credentials
  or user payloads. Actual charges remain unreconciled.

LVX Deploy [v0.1.0](https://github.com/lvx-deploy/lvx/releases/tag/v0.1.0) shipped from
`570421f` on December 27, 2026. This rerun covered the first deployment and teardown of the
[quick start](../../../docs/05-references/tested-deployments.md#quick-start). It did not repeat
the November benchmarks, scaling, recovery or other model configurations. The runtime default
and support scope are unchanged.

## Maintainer follow-up

Before promoting another runtime or expanding support claims, complete the following review.

- Choose the final code version and decide which tests to rerun based on changes since each recorded
  run. Record any justification for reusing earlier evidence.
- Review the overlap controls, reasoning limits, tokenizer and access fixes, and
  [cleanup exceptions](#lessons-and-limitations).
- Assign a reviewer and record the decision and date. This summary grants no approval.
- Reconcile actual AWS billing before making cost claims. Production availability, capacity
  guarantees, and broader workloads require their own evidence.

The [runtime promotion policy](../policy.md#runtime-promotions) explains how to choose
representative reruns and when a model family requires more testing.
