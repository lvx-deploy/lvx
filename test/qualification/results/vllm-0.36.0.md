# vLLM 0.36.0 qualification

**December 27, 2026 · Full qualification recommended.** Maintainer decision **PENDING**.
AWS qualification **NOT RUN**.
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

| Rows                                           | Stock CLI with 0.36.0 | Temporary diagnostic | What remains to check                                                                                                          |
| ---------------------------------------------- | --------------------- | -------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `regression`, `llama`                          | PASS                  | PASS                 | Verify T4 FP16 startup and gated Llama access. The anonymous Llama configuration request returned HTTP 401.                    |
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

Neither binary was deployed. Freeze the reviewed source and verify the actual binaries again before
any live run.

## Before requesting AWS tests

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
CUDA changes affect every family. Start with the T4 regression to check startup and recovery.
After verified cleanup, test the 9B settings on G5 and G6 and native FP8 on L40S. Then cover the
compact Qwen checkpoint, Ministral, Llama and Gemma for model loading, tokenizer and template
differences. Confirm gated access before the Llama row. Stop on any unresolved failure or cleanup
gap. Obtain separate approval for bounded AWS work and for any later promotion.
