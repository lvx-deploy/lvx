# vLLM 0.36.0 qualification

**December 27, 2026 · Full qualification recommended.** Promotion decision **PENDING**.
AWS qualification **BLOCKED**. The [T4 regression](#aws-t4-regression) passed. The
[G5/G6 pilot](#aws-g5-and-g6-pilot) built both images but stopped at the project audit.
Seven configurations still need service testing.

The recommended default remains `vllm@v0.34.0`. Two stable releases have shipped since that default.
[The 0.36.0 review](https://github.com/lvx-deploy/lvx/issues/8) includes changes from
[0.35.0](https://github.com/lvx-deploy/lvx/issues/7), which we deferred for separate GPU testing.

## Offline comparison

Tested the CLI source at
[`8b65479`](https://github.com/lvx-deploy/lvx/commit/8b654792d37e90f5fe2a86187aad3a0fa362e1a7) with
local documentation edits. The
[candidate preparation command](../runbook.md#prepare-a-candidate-locally) copied the
[0.34.0 campaign](../../e2e/testdata/qualification/campaigns/vllm-0.34.0.json), changing only the
campaign ID, runtime tag and digest. A second preparation reproduced the draft byte for byte.

- Image `docker.io/vllm/vllm-openai:v0.36.0` at
  `sha256:690e6f539ad5745f0637f6eb0aff180733778e80c3a15fbed66952b131456aa2`.
- Linux AMD64 manifest `sha256:c2e25b009b8319d13555ef770547208444d6d5d8ab6eed6ef407871863a32ec1`.
  Its configuration specifies `vllm serve` and CUDA 13.2.1.
- Isolated draft `vllm-0.36.0.json`, SHA-256
  `0062245b117ec4e292696a5c35b6e694ba893ea1ce895ea300b8f2f9a94b4d11`. No release CLI or sidecar was
  deployed. No cloud resources required cleanup.

The campaign test uses synthetic model metadata. All eight baseline rows passed. The unmodified
catalog recognized the text-only integrations for 0.34.0 only.

| Rows                                           | Stock CLI with 0.36.0 | Temporary diagnostic | Checks identified during offline review                                                                                        |
| ---------------------------------------------- | --------------------- | -------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `regression`, `llama`                          | PASS                  | PASS                 | Check T4 FP16 startup and gated Llama access. The anonymous Llama configuration request returned HTTP 401.                     |
| `compact`, `general-g5`, `general-g6`, `large` | FAIL                  | PASS                 | Check Qwen reasoning streams, the 9B cache limit and native FP8 on L40S. The 27B checkpoint declares the Qwen3.5 architecture. |
| `mistral`                                      | FAIL                  | PASS                 | Verify Ministral FP8 loading and token counts with the Mistral tokenizer.                                                      |
| `gemma`                                        | FAIL                  | PASS                 | Check Gemma 4 template, parser and L40S memory use.                                                                            |

In a disposable copy, adding exact 0.36.0 counterparts of the three
[model rules](../../../internal/catalog/inference-configs.yaml) resolved all six mismatches. The
diagnostic preserved the default, earlier rules, build fixes and campaign assertions. Copies of the
Qwen command and deployment guard tests exercised 0.36.0 explicitly. The build, vet and offline
suite passed both on the documentation branch and in the diagnostic copy. Mock responses covered
chat, streaming, reasoning, media rejection and usage privacy. No test ran the vLLM container.

## Integration candidate

The initial recommendation was **Investigate** because six rows failed. Candidate
`1cb0381c090c28be5c09cc924ea27277b78fbd49` added the exact rules and tracked the
[unchanged draft](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json). On that clean
revision, build, vet and the full offline suite passed. All eight rows passed on each runtime,
including the generated container arguments and pinned image reference. Tests also checked that
the CLI warns on 0.36.0, unknown versions stay blocked for these architectures, and a simulated
stream can return reasoning and answer text in separate chunks.

Development builds from that revision, using Go 1.27.5, had the following SHA-256 hashes.

- macOS ARM64 `lvx` was `a4be4754497c031e5495ca7fbb30526f053d5a7f889569937e4e20bf3ff01842`.
- Linux AMD64 `lvx-auth` was `395018d6eedb8de694db6c29db889027d167ae37dd6b56506fd7c2d1ac804dd1`.

Neither offline binary was deployed. The live run used the separate build below.

## AWS T4 regression

**December 27, 2026 · PASS.** All 15 steps passed on the first run in `us-east-1`. Candidate
`da253c50c398748b0b1849ff955523cc98ec03fc` adds only the offline findings to `1cb0381`. The
clean build, vet, offline suite and strict AWS preflight passed. The harness verified the
[tracked campaign](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json) against the same
manifest and runtime digests recorded above.

- CLI SHA-256 was `434fd1e6db43a31bf3a7828edd5d52bc0e916e3358c782d0f7c2f0c676af1eac`.
- Linux AMD64 `lvx-auth` SHA-256 was `42662ce4a0addbf13e7dc0a61c52965023d506ef95e13e13fb738526bbaef88b`.
- The `regression` row served [Qwen2.5 0.5B Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct/tree/7ae557604adf67be50417f59c2c2f167def9a775)
  with FP16 execution and an 8,192-token context. The build, service and replacement each used
  one `g4dn.xlarge` in sequence. The limit was one GPU and four G/VT vCPUs at a time.
- One disposable project used synthetic requests and a disposable key over public HTTP. The
  approved budget was $30 including $10 for cleanup, with four hours for work and two for cleanup.
  The scenario took 128 minutes including teardown. Actual AWS charges were not measured.

Image build and service startup both resumed after detaching. Authenticated chat and streaming,
context limits, usage and operational log privacy, a no-op deployment, key limits and rotation all
passed. After scaling to zero, the replacement served requests through the same service and target
group. Both starts passed the CUDA checks and reported healthy inference with zero Docker restarts.

The [staging recovery check](feature-coverage.md#december-27-t4-regression) interrupted a CPU worker
and retried with [Qwen2.5 7B Instruct](https://huggingface.co/Qwen/Qwen2.5-7B-Instruct/tree/a09a35458c702b33eeacc393d103063234e8bc28).
The initial scope summary omitted this built-in download. The 7B model was never served.

Cascade deletion, both audits and read-only discovery passed. Direct inventory found no remaining
project resources. Seven residual tag records referred to terminated or absent instances, a deleted
NAT gateway and an absent snapshot. No manual deletion was needed. This internal regression did
not exercise multi-instance overlap, performance measurement, reasoning or media rejection.

## AWS G5 and G6 pilot

**December 27, 2026 · BLOCKED.** Candidate `c6a79ae72f746020fe444b2afebb6acbee1385f9` used
the tracked 0.36.0 manifest and runtime digest above. The clean build, vet and offline tests
passed. The [shared campaign](../runbook.md#shared-compatibility-campaign) used one disposable
project in `us-east-1` with concurrency two, up to two GPUs and 16 G/VT vCPUs. The $50 budget
included $10 for cleanup. The runner used a 6h 45m work limit within the approved seven hours
and reserved two hours for teardown. It ran for 87 minutes after bootstrap. Actual charges
were not measured.

- CLI SHA-256 was `76a1441942d7a1a1e50e9b1674c75981a7afba94579570c611b89751a1d99f3c`.
- Linux AMD64 `lvx-auth` SHA-256 was `f5f41e25ac010952d0ea653bde330352d2f54de0917a487c005009796cc9c946`.
- Both images used [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)
  with 8,192 tokens and 128 sequences. Network setup took 4m 30s. A single `c6in.4xlarge`
  staged the checkpoint in 4m 39s and terminated.
- The `g5.xlarge` and `g6.2xlarge` build workers ran concurrently. Both reused the staged
  checkpoint, passed container health checks and produced distinct available AMIs. Both
  workers terminated. During the build, an SSO renewal failed. The operator signed in again
  and a fresh SDK session verified access before the audit.

**Build phase FAIL.** The batch took 75m 16s including verification. The shared project audit
did not return a clean result. The runner retained a generic error without the audit output,
so the underlying cause is unknown. Both `general-g5` and `general-g6` service tests were
`NOT RUN`. No service, endpoint, API key or load generator was created. There are no serving,
reasoning, privacy, throughput or overlap results for these configurations.

**Teardown check FAIL, resource removal verified.** The pre-delete audit also failed its clean
check. The cascade completed in the same project. The teardown phase took 2m 15s. Post-delete
audit and scoped purge preview passed. Forty inventory checks found no remaining live project
resources. Six residual tags referred to terminated or absent workers, a deleted NAT gateway
and two absent snapshots. Direct checks also confirmed both AMIs and the observed worker
volumes were gone. No manual deletion was needed. The private log review found no flagged
credentials or inference payloads.

The subsequent offline harness change preserves separate private diagnostics for the shared,
pre-delete and post-delete audits. It keeps the clean-audit requirement. Reproduce the audit
with diagnostics under fresh approval before interpreting the failure or testing services.

## Remaining qualification

[0.35.0](https://github.com/vllm-project/vllm/releases/tag/v0.35.0) changed the Python and CUDA
versions. [0.36.0](https://github.com/vllm-project/vllm/releases/tag/v0.36.0) changed CUDA
dependency locking and cache validation. The
[argument definitions](https://github.com/vllm-project/vllm/blob/v0.36.0/vllm/engine/arg_utils.py)
and [parser registry](https://github.com/vllm-project/vllm/blob/v0.36.0/vllm/reasoning/__init__.py)
still include the settings LVX Deploy uses. Confirm effective driver compatibility, tokenizer
versions and templates against the candidate. Keep the 8,192-token limit and explicitly set 128
sequences for both 9B comparisons. The [0.34.0 automatic L4 fix](vllm-0.34.0.md#build-fixes) has no
evidence for automatic use on 0.36.0.

We recommend [all eight rows](../policy.md#runtime-promotions) because the shared Python and
CUDA changes affect every family. Resolve the shared audit block, then test the 9B settings on
G5 and G6 and native FP8 on L40S. Then cover the compact Qwen checkpoint, Ministral, Llama and Gemma for model loading,
tokenizer and template differences. Confirm gated access before the Llama row. Stop on any
unresolved failure or cleanup gap. Obtain separate approval for further AWS work and for any
later promotion.
