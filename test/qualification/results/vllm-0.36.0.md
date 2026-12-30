# vLLM 0.36.0 qualification

**December 29, 2026 · Full qualification recommended.** Promotion decision **PENDING**. AWS
qualification **INCOMPLETE**. The [T4 regression](#aws-t4-regression) passed. The
[first G5/G6 pilot](#aws-g5-and-g6-pilot) built both images but stopped at the project audit.
[EC2 capacity blocked the retry](#g5-and-g6-capacity-retry). In [Ohio](#ohio-g5-and-g6-pilot), G5
passed. G6 reached the work deadline during measurement. The [G6 retry](#ohio-g6-retry) lost AWS
access before service testing. Cleanup passed after sign-in. The
[next Ohio run](#ohio-g6-completion) passed G6, including measurement, two-instance overlap and
cleanup. The [Qwen 4B and Ministral run](#ohio-qwen-4b-and-ministral) built both images, then a
runner error blocked Qwen overlap before the Ministral service ran.
[Ohio capacity blocked the retry](#ohio-qwen-4b-and-ministral-capacity-retry) before either worker
launched. [Northern Virginia](#northern-virginia-qwen-4b-and-ministral) passed both rows and final
cleanup. [A partial launch in Virginia](#northern-virginia-partial-image-launch) blocked the next
batch when EC2 could not supply the Gemma worker. **Five of eight configurations have passed**
across the recorded revisions.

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
including the generated container arguments and pinned image reference. Tests also checked that the
CLI warns on 0.36.0, unknown versions stay blocked for these architectures, and a simulated stream
can return reasoning and answer text in separate chunks.

Development builds from that revision, using Go 1.27.5, had the following SHA-256 hashes.

- macOS ARM64 `lvx` was `a4be4754497c031e5495ca7fbb30526f053d5a7f889569937e4e20bf3ff01842`.
- Linux AMD64 `lvx-auth` was `395018d6eedb8de694db6c29db889027d167ae37dd6b56506fd7c2d1ac804dd1`.

Neither offline binary was deployed. The live run used the separate build below.

## AWS T4 regression

**December 27, 2026 · PASS.** All 15 steps passed on the first run in `us-east-1`. Candidate
`da253c50c398748b0b1849ff955523cc98ec03fc` adds only the offline findings to `1cb0381`. The clean
build, vet, offline suite and strict AWS preflight passed. The harness verified the
[tracked campaign](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json) against the same
manifest and runtime digests recorded above.

- CLI SHA-256 was `434fd1e6db43a31bf3a7828edd5d52bc0e916e3358c782d0f7c2f0c676af1eac`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `42662ce4a0addbf13e7dc0a61c52965023d506ef95e13e13fb738526bbaef88b`.
- The `regression` row served
  [Qwen2.5 0.5B Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct/tree/7ae557604adf67be50417f59c2c2f167def9a775)
  with FP16 execution and an 8,192-token context. The build, service and replacement each used one
  `g4dn.xlarge` in sequence. The limit was one GPU and four G/VT vCPUs at a time.
- One disposable project used synthetic requests and a disposable key over public HTTP. The approved
  budget was $30 including $10 for cleanup, with four hours for work and two for cleanup. The
  scenario took 128 minutes including teardown. Actual AWS charges were not measured.

Image build and service startup both resumed after detaching. Authenticated chat and streaming,
context limits, usage and operational log privacy, a no-op deployment, key limits and rotation all
passed. After scaling to zero, the replacement served requests through the same service and target
group. Both starts passed the CUDA checks and reported healthy inference with zero Docker restarts.

The [staging recovery check](feature-coverage.md#december-27-t4-regression) interrupted a CPU worker
and retried with
[Qwen2.5 7B Instruct](https://huggingface.co/Qwen/Qwen2.5-7B-Instruct/tree/a09a35458c702b33eeacc393d103063234e8bc28).
The initial scope summary omitted this built-in download. The 7B model was never served.

Cascade deletion, both audits and read-only discovery passed. Direct inventory found no remaining
project resources. Seven residual tag records referred to terminated or absent instances, a deleted
NAT gateway and an absent snapshot. No manual deletion was needed. This internal regression did not
exercise multi-instance overlap, performance measurement, reasoning or media rejection.

## AWS G5 and G6 pilot

**December 27, 2026 · BLOCKED.** Candidate `c6a79ae72f746020fe444b2afebb6acbee1385f9` used the
tracked 0.36.0 manifest and runtime digest above. The clean build, vet and offline tests passed. The
[shared campaign](../runbook.md#shared-compatibility-campaign) used one disposable project in
`us-east-1` with concurrency two, up to two GPUs and 16 G/VT vCPUs. The $50 budget included $10 for
cleanup. The runner used a 6h 45m work limit within the approved seven hours and reserved two hours
for teardown. It ran for 87 minutes after bootstrap. Actual charges were not measured.

- CLI SHA-256 was `76a1441942d7a1a1e50e9b1674c75981a7afba94579570c611b89751a1d99f3c`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `f5f41e25ac010952d0ea653bde330352d2f54de0917a487c005009796cc9c946`.
- Both images used
  [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)
  with 8,192 tokens and 128 sequences. Network setup took 4m 30s. A single `c6in.4xlarge` staged the
  checkpoint in 4m 39s and terminated.
- The `g5.xlarge` and `g6.2xlarge` build workers ran concurrently. Both reused the staged
  checkpoint, passed container health checks and produced distinct available AMIs. Both workers
  terminated. During the build, an SSO renewal failed. The operator signed in again and a fresh SDK
  session verified access before the audit.

**Build phase FAIL.** The batch took 75m 16s including verification. The shared project audit did
not return a clean result. The runner retained a generic error without the audit output, so the
underlying cause is unknown. Both `general-g5` and `general-g6` service tests were `NOT RUN`. No
service, endpoint, API key or load generator was created. There are no serving, reasoning, privacy,
throughput or overlap results for these configurations.

**Teardown check FAIL, resource removal verified.** The pre-delete audit also failed its clean
check. The cascade completed in the same project. The teardown phase took 2m 15s. Post-delete audit
and scoped purge preview passed. Forty inventory checks found no remaining live project resources.
Six residual tags referred to terminated or absent workers, a deleted NAT gateway and two absent
snapshots. Direct checks also confirmed both AMIs and the observed worker volumes were gone. No
manual deletion was needed. The private log review found no flagged credentials or inference
payloads.

The subsequent offline harness change preserves separate private diagnostics for the shared,
pre-delete and post-delete audits. It keeps the clean-audit requirement. Reproduce the audit with
diagnostics under fresh approval before interpreting the failure or testing services.

### G5 and G6 capacity retry

**December 27, 2026 · BLOCKED.** Candidate `d48a7fb1c3f4468c37ad844e0ee1a3e71bb92204` used the same
tracked manifest, runtime digest, Qwen3.5-9B revision and serving settings as the first pilot. The
build, vet, offline suite and initial AWS preflight passed. The changes since the T4 regression
concerned the test harness, fixtures and documentation. The T4 result remains tied to its original
revision.

- CLI SHA-256 was `276ea30b308d51b9895b483da83b00edfaefe2b9f49ac9f67e18f1580a5318b2`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `f9074c75fd4e03cd4a5be3299ba8d5e6ef9fa6f66b6bfcc8f23f4b271e0677fb`.
- One disposable project in `us-east-1` allowed two concurrent builds, up to two GPUs, 16 G/VT vCPUs
  and one CPU staging worker up to 16 Standard vCPUs. The runner limited work to 4h 20m to preserve
  a two-hour cleanup window within the available role session. The $50 ceiling included a $10
  cleanup reserve. Actual charges were not measured.

**Build batch FAIL.** Network setup passed in 4m 38s. One `c6in.4xlarge` staged the model in 4m 23s.
The concurrent batch stopped after 1m 45s. Both project zones listed `g6.2xlarge`, but EC2 returned
`InsufficientInstanceCapacity` in both public subnets. The `g5.xlarge` worker was still warming up.
Cleanup cancelled it. Neither image completed, so the post-build audit and both service rows were
`NOT RUN`. The [pause conditions](../runbook.md#pause-or-resume-a-shared-campaign) were never met.
This attempt does not explain the first pilot's audit failure.

**Teardown check FAIL, resource removal verified.** The pre-delete audit flagged one ephemeral
instance. Its ID matched the G5 worker. Teardown took 7m 43s. The cascade, post-delete audit and
scoped discovery succeeded. All 38 independent inventory checks completed. The three residual tag
records referred to two terminated workers and a deleted NAT gateway. No manual removal was needed.
The private log review found no flagged credentials or inference payloads.

### Ohio G5 and G6 pilot

**December 27, 2026 · G5 PASS, G6 BLOCKED.** Candidate `d48a7fb1c3f4468c37ad844e0ee1a3e71bb92204`
used the same tracked [manifest](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json), vLLM
0.36.0 digest, Qwen3.5-9B revision, 8,192-token context and 128 sequences as the Virginia retry. The
[T4 regression](#aws-t4-regression) covers lifecycle checks on its original revision. Maintainer
review and runtime promotion remain **PENDING**.

- CLI SHA-256 was `5a8270b07ea9e06464c8caf1f21601231fc9057eb44cc21d6941abd0a5936d2a`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `f9074c75fd4e03cd4a5be3299ba8d5e6ef9fa6f66b6bfcc8f23f4b271e0677fb`.
- One disposable project used all three zones in `us-east-2`. The limits were two parallel builds,
  two GPUs, 16 G/VT vCPUs, one CPU staging worker up to 16 Standard vCPUs and one `c6i.large`
  generator at a time. Each service used a temporary public HTTP endpoint, a disposable key and
  synthetic data.
- The approved ceiling was $50 including $10 reserved for cleanup. Seven hours of work and two hours
  of cleanup were approved. The operator set a 3h 50m work window at launch to fit the existing AWS
  CLI role session. SSO renewed successfully. The fixed work deadline remained in force. Actual
  charges were not measured.

**Shared setup and builds PASS.** Networking took 4m 29s. One `c6in.4xlarge` staged the checkpoint
in 4m 22s. Both GPU workers launched in `us-east-2a`, reused the staged weights and built distinct
AMIs. The concurrent batch took 76m 33s including verification. Both workers terminated. The shared
audit passed. The earlier audit failure did not recur and its cause remains unknown.

**G5 PASS.** All 12 checks passed on `g5.xlarge` in 102m 29s. Deployment and resume took 36m 05s.
Authenticated chat and streaming, usage and operational privacy, CUDA startup, BF16 execution,
context limits, no-op deployment, reasoning and text-only media rejection without fetching passed.
Two-instance overlap took 46m 18s. The runner restored AZ rebalancing. The 11m 42s reset removed the
G5 service and image, verified the shared network, storage, runtime cache and remaining G6 image,
and left the staged model ready.

The regional measurement took 6m 43s. A `c6i.large` in Ohio used Transformers 5.22.0 and the pinned
model tokenizer. Each cell had five warmups and 30 measured requests. All 150 measured requests
succeeded and ended before the 256-token output limit. Latency excludes cold startup.

| Input tokens | Concurrency | Output tokens | Output tokens/s | Median latency (ms) | p95 latency (ms) |
| ------------ | ----------- | ------------- | --------------- | ------------------- | ---------------- |
| 510          | 1           | 21–71         | 25.8            | 1,909               | 2,580            |
| 509–510      | 4           | 21–77         | 77.8            | 2,299               | 3,456            |
| 509–510      | 8           | 25–87         | 125.4           | 2,895               | 4,486            |
| 4,096–4,097  | 1           | 30–93         | 18.5            | 3,124               | 4,257            |
| 4,096–4,097  | 4           | 26–110        | 36.8            | 6,233               | 9,035            |

**G6 BLOCKED.** The first nine checks passed on `g6.2xlarge`, including the same startup, inference,
precision, privacy, context, reasoning and media checks. Deployment and resume took 33m 24s. The
work deadline interrupted measurement after 3m 14s. No complete measurement is available.
Two-instance overlap was `NOT RUN`. The row reset failed because the work context had expired. The
row took 39m 07s. This is a scheduling failure. No SSO failure or runtime incompatibility was
observed. The post-build audit had passed, so the runner did not pause.

**Final teardown PASS.** The independent cleanup window covered generator termination and the
project cascade in 15m 09s. Project audit, scoped discovery and all 41 independent inventory checks
passed. The 11 residual tag records referred to eight terminated or absent instances, two absent
snapshots and a deleted NAT gateway. Both AMIs were gone. No live project resources remained. The
private log review found no flagged credentials or inference payloads. No manual removal was needed.

The SSO recovery changes made during this attempt were tested offline only. They were outside the
frozen candidate. They cannot recover an expired work deadline or deleted images.

### Ohio G6 retry

**December 28, 2026 · BLOCKED. Initial teardown FAIL. Recovery cleanup PASS.** Candidate
`8f1f422888434805fda042f7d917afd14e9d68b5` used the same tracked manifest and runtime digest as the
[Ohio pilot](#ohio-g5-and-g6-pilot). The only selected row was `general-g6` on `g6.2xlarge` with the
same Qwen3.5-9B revision, 8,192-token context and 128 sequences. The frozen build, vet and offline
tests passed. The earlier T4 result covers lifecycle checks on its own revision. Review and
promotion remain pending.

- CLI SHA-256 was `505173c3756bdd97512fb89366af7350d56474cc1e9de6c8744e8da681af6618`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `7b5fb45d4ae51f3d842bc1dd3f85ea75f8aaecbfe5300f7444c0bf949983c114`.
- One disposable project used all three zones in `us-east-2`. The limits allowed one build worker,
  two GPUs and 16 G/VT vCPUs during overlap, and one `c6i.large` generator. The $50 ceiling included
  $10 and two hours reserved for cleanup. Completion mode used a $15 fixed estimate and $3.50 per
  active hour. There was no separate work deadline. Actual charges are unknown.

Setup passed in 4m 24s. One GPU worker staged the weights and built the image. The local state
recorded both as ready. The build and verification phase failed after 91m 37s. Both AWS CLI and
fresh SDK access had worked before provisioning. During the build, SSO renewal returned
`InvalidGrant` and the cached CLI role also became unavailable. Retrieving the deployed sidecar
failed with expired credentials before its hash, worker termination or idle inventory could be
verified. No resumable checkpoint was saved. The service, endpoint, key, measurement, overlap and
reset were all `NOT RUN`. This attempt provides no evidence of a runtime incompatibility.

The pre-delete audit and cascade failed on expired SSO. The runner recorded deletion intent and
exited after a one-second teardown attempt. Direct absence checks could not run.

**Recovery cleanup PASS.** After sign-in, the CLI and SDK verified the original account and the plan
and state matched the archived project. No worker remained. The AMI was available and its snapshot
complete. The pre-delete audit found one orphaned image task in the project's S3 bucket. The
original cascade resumed five hours after the failed attempt and completed in 1m 59s. It removed the
image, snapshot, task and remaining infrastructure. The project audit, scoped discovery and all 40
independent checks passed. Two stale tags referred to an absent snapshot and deleted NAT gateway. No
live resources were found. The private evidence scan flagged no credentials or inference payloads.
This confirmed cleanup only. The G6 service remains untested on this revision.

### Ohio G6 completion

**December 28, 2026 · PASS.** Candidate `d0e01a2a46bfd9e69d8b58a209a6391053555a1c` passed all 12
checks for `general-g6`. The frozen build, vet and offline suite passed. This run used the
[tracked manifest](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json) and the same vLLM
0.36.0 digest and Qwen3.5-9B revision as the [Ohio pilot](#ohio-g5-and-g6-pilot). Both build and
service used `g6.2xlarge`. The service used BF16, an 8,192-token context and 128 sequences. The
[T4 regression](#aws-t4-regression) covers worker recovery on its original revision. Maintainer
review and promotion remain **PENDING**.

- CLI SHA-256 was `ed22d889ae4b62819d655e28462806b3518474250a36eb04efb93f21e63b8c68`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `4713429532d2887a0472717434bc9f1379804fdcec666e8dc42ccfa9eeb584f0`.
- One new project used all three zones in `us-east-2`. The limits allowed one build worker, two GPUs
  and 16 G/VT vCPUs during overlap, and one `c6i.large` load generator. The temporary public HTTP
  endpoint used a disposable key and synthetic traffic.
- The $50 estimated ceiling included $10 and two hours for cleanup. The runner used a $15 fixed
  estimate and $3.50 per active hour with no separate work deadline. Actual charges are unknown.

**Setup and image.** Networking took 4m 16s. The single GPU worker staged the weights and built the
image in 90m 04s. Verification took 7m 04s and confirmed the sidecar hash, worker termination and
shared project state. The SDK used the same profile's AWS CLI role credentials through a run-local
credential process. Access continued after the SSO access token expired. The runner recorded
checkpoints after networking, image readiness, image verification and the final service reset. This
run did not exercise recovery from an interrupted session or a separate shared staging step.

**Service.** Deployment and resume took 35m 50s. Authenticated chat and streaming, usage and
operational privacy, CUDA startup, BF16 execution, context limits, settled no-op, reasoning and
text-only media rejection without fetching passed. Two-instance overlap passed in 46m 11s. The
runner restored AZ rebalancing. The 13m 02s reset removed the service and its image and verified the
remaining shared project. The whole row took 106m 41s.

**Measurement.** The Ohio generator used Transformers 5.22.0 with the pinned model tokenizer. The
measurement took 9m 52s. Each cell had five warmups and 30 measured requests. All 150 measured
requests succeeded and ended before the 256-token output limit. Latency excludes cold startup.

| Input tokens | Concurrency | Output tokens | Output tokens/s | Median latency (ms) | p95 latency (ms) |
| ------------ | ----------- | ------------- | --------------- | ------------------- | ---------------- |
| 510          | 1           | 21–95         | 15.1            | 3,327               | 4,647            |
| 509–510      | 4           | 21–119        | 48.7            | 4,341               | 6,895            |
| 509–510      | 8           | 25–90         | 78.4            | 4,465               | 6,543            |
| 4,096–4,097  | 1           | 26–93         | 11.7            | 4,788               | 6,811            |
| 4,096–4,097  | 4           | 26–110        | 27.2            | 8,676               | 13,821           |

**Final teardown PASS.** The project cascade and absence checks took 2m 05s. Project audit, scoped
discovery and all 41 independent inventory checks passed. Six residual tags referred to four
terminated or absent instances, an absent snapshot and a deleted NAT gateway. No live project
resources remained. No manual removal was needed. The private evidence scan flagged no credentials
or inference payloads.

### Ohio Qwen 4B and Ministral

**December 28, 2026 · BLOCKED.** Candidate `351fa5800fcbfc5735dccc2023c9ee83252ecea5` used the same
tracked 0.36.0 manifest and digest. Build, vet, the offline suite and AWS preflight passed. The
[T4 regression](#aws-t4-regression) covers the separate lifecycle checks on its original revision.

- CLI SHA-256 was `9ff93d4016ec1c1562d5f570ac842a8a939c8e5cb268d925b08ab45fdb41ebcb`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `128c6f03490eeba16c17b6f634053bdf8e251ba27e21fdb008ead21b5265aae5`.
- One project used all three Ohio zones in `us-east-2`, up to two GPUs and 16 G/VT vCPUs, one
  `c6i.large` generator and a temporary public HTTP endpoint with a disposable key and synthetic
  requests. The $50 estimate included $10 and two hours for cleanup. The runner used $15 fixed and
  $3.50 per hour without a separate work deadline. Actual charges are unknown.

**Setup and images PASS.** Networking took 4m 33s. Each GPU worker staged its own checkpoint.
[Qwen3.5 4B](https://huggingface.co/Qwen/Qwen3.5-4B/tree/851bf6e806efd8d0a36b00ddf55e13ccb7b8cd0a)
used `g6.xlarge`.
[Ministral 3 8B Instruct](https://huggingface.co/mistralai/Ministral-3-8B-Instruct-2512/tree/d2ff65a33fc5f72d77a65a2bc366feefd44ca320)
used `g6.2xlarge`. The parallel batch took 92m 32s including detach and resume. Verification took 6m
54s and confirmed both images, worker termination and the shared baseline.

**Qwen 4B BLOCKED.** The first ten checks passed. Service deployment and resume took 43m 38s. The L4
served BF16 with an 8,192-token context. Authenticated inference, streaming, usage and operational
privacy, CUDA startup, context limits, a settled no-op, reasoning and rejection of media without
fetching passed. No runtime configuration change was needed for these checks.

**Measurement PASS.** Warm measurements took 7m 32s with Transformers 5.22.0 and the pinned Qwen
tokenizer. Each cell had five warmups and 30 measured requests. All 150 measured requests succeeded
and ended before the 256-token limit. These results cover one instance only.

| Input tokens | Concurrency | Output tokens | Output tokens/s | Median latency (ms) | p95 latency (ms) |
| ------------ | ----------- | ------------- | --------------- | ------------------- | ---------------- |
| 510          | 1           | 13–82         | 27.5            | 1,836               | 2,753            |
| 509–510      | 4           | 23–96         | 89.7            | 2,494               | 3,203            |
| 509–510      | 8           | 13–118        | 145.5           | 2,841               | 4,452            |
| 4,096–4,097  | 1           | 30–216        | 22.0            | 2,995               | 3,987            |
| 4,096–4,097  | 4           | 13–125        | 50.0            | 5,135               | 7,825            |

**Overlap FAIL.** After 3m 42s, the runner rejected the second-instance checkpoint. LVX Deploy had
included the expected `auth_manifest` reconciliation alongside the service update in its
[deployment scope](../../../internal/deploy/deployment_timer.go). The checkpoint guard allowed only
the service. Both instances had launched, but the runner did not establish second-instance
readiness, inference at two instances, scale-down or restoration of `AZRebalance`. The row reset
failed after 6s because deployment was still in progress. The row took 56m 12s. **Ministral service
NOT RUN.**

Offline replay reproduced the checkpoint rejection. The corrected guard accepted the captured scope
and required the exact authentication operation alongside a matching serving operation. Tests
rejected unrelated components, mismatched identifiers, wrong actions and standalone authentication
changes. The [Virginia run](#northern-virginia-qwen-4b-and-ministral) later verified this
correction. No evidence from this failure indicates a vLLM incompatibility.

**Final teardown PASS.** The project cascade and checks took 46m 25s. Cleanup waited for the
in-flight deployment, then removed the service and remaining project. The pre-delete and post-delete
audits, scoped discovery and 41 independent inventory checks passed. Eight remaining tag records
referred to five terminated or absent instances, two absent snapshots and a deleted NAT gateway. No
live project resources remained. Direct SSO renewal returned `InvalidGrant` during teardown. The
existing CLI role and fresh SDK checks through the credential process continued to work. The private
evidence scan flagged no credentials or inference payloads.

### Ohio Qwen 4B and Ministral capacity retry

**December 28, 2026 · BLOCKED.** Candidate `e536b132f4f98bf2846253e8228f8a757e0e5b7e` included the
overlap guard correction. The [previous campaign](#ohio-qwen-4b-and-ministral) records the unchanged
model revisions, worker types and runtime pins. Build, vet, offline tests and AWS preflight passed.
All three zones offered the requested types, and the account had 48 G/VT vCPUs available against a
planned peak of 16.

- CLI SHA-256 was `9920aef994eecbb9598ea91a50096c103c3d8e7daca39850ae3009fb199cff0a`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `d37b7b3510e5aae9bf390f9f5c84f7c5b0ccbcab2ea5c76669fc1322ed880329`.
- The approved plan used one project across three zones in `us-east-2`, two parallel builds with
  staging on each worker, then sequential service tests with up to two GPUs, one `c6i.large` load
  generator and temporary public HTTP endpoints with disposable keys and synthetic traffic. The $50
  estimate included $10 and two hours for cleanup. The runner used $15 fixed and $3.50 per hour with
  no separate work deadline. Actual charges are unknown.

**Network PASS. Image batch FAIL.** Networking took 4m 36s. After 1m 40s the batch stopped because
EC2 returned `InsufficientInstanceCapacity` for the Qwen `g6.xlarge` worker in all three zones.
Neither worker launched. No model staging or image creation occurred. This attempt provides no
evidence about capacity for the Ministral `g6.2xlarge` worker.

**Service tests NOT RUN.** Neither service, endpoint nor load generator launched. This attempt did
not exercise the corrected overlap guard.

**Post-delete audit FAIL.** Teardown took 2m 13s. The pre-delete audit passed and the cascade
removed the project infrastructure. Both post-delete audit attempts reported a missing bootstrap.
Scoped discovery found no cleanup candidates. All 37 independent inventory queries completed and
confirmed no live project resources. The sole remaining tag referred to a deleted NAT gateway. No
manual deletion was necessary. The private evidence scan found no credentials or inference payloads.

Offline replay showed that the never-started Ministral model remained in `STAGING`, preventing the
audit from using operator credentials after bootstrap removal. A local correction clears this
unowned record only after successful project deletion. Replay then allowed the operator scan. Tests
preserved explicit models, image references, journals and staging activity. This change came after
the tested revision and still needs live verification.

### Northern Virginia Qwen 4B and Ministral

**December 29, 2026 UTC · PASS.** Candidate `d9188b4264b1a9d787f11115ee799dc16e0cc806` passed the
offline suite, build, vet and live preflight. Maintainer review and promotion remain **PENDING**.
The [T4 regression](#aws-t4-regression) covers the separate lifecycle tests on its original
revision.

- CLI SHA-256 was `86608a9fd94c13f7323508a22600ba516c5b713f79c511a2316ff3acd6ad0051`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `bc4d385f870cdf91e5988027f0f88263ff522f17a18eaa8893ef69b9b5a6b5b4`.
- The [0.36.0 manifest](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json) retained
  SHA-256 `0062245b117ec4e292696a5c35b6e694ba893ea1ce895ea300b8f2f9a94b4d11`, the
  [Ohio model revisions](#ohio-qwen-4b-and-ministral) and vLLM `v0.36.0` digest
  `sha256:690e6f539ad5745f0637f6eb0aff180733778e80c3a15fbed66952b131456aa2`.
- One project used four zones in `us-east-1`, two concurrent image workers, then sequential service
  tests with peaks of two GPUs and 16 G/VT vCPUs. Each service used a temporary public HTTP
  endpoint, disposable key, synthetic requests and one `c6i.large` generator during measurement.
- The $50 estimated ceiling included $10 and two hours for cleanup. The runner used $15 fixed and
  $3.50 per hour with no separate work deadline. Initialization through final teardown took about 6h
  13m. No extension or pause was needed. Actual charges are unknown.

**Setup and builds PASS.** Network setup took 4m 29s. Each GPU worker staged its own weights. The
parallel batch took 93m 16s including detach and resume. Both workers launched in the same zone on
the first submission. Verification took 6m 56s and confirmed the sidecar, AMIs, snapshots, worker
termination and shared project. The run did not exercise the pre-launch capacity retry, capacity
pause or cleanup of an unstarted model.

**Services PASS.** Both rows used the same instance type for building and serving, with L4 GPUs,
BF16 execution and an 8,192-token context. Authenticated inference and streaming, usage and
operational privacy, CUDA startup, context limits, no-op deploy and text-only media rejection
without fetching passed. Qwen also passed reasoning. Ministral used native FP8 weights and had no
reasoning check. Neither row required a runtime configuration change.

| Row                     | Instance     | Checks | Deploy and resume | Measurement | Overlap |   Reset |    Total |
| ----------------------- | ------------ | -----: | ----------------: | ----------: | ------: | ------: | -------: |
| Qwen3.5 4B              | `g6.xlarge`  |  12/12 |           34m 52s |      7m 22s | 46m 52s | 13m 01s | 103m 30s |
| Ministral 3 8B Instruct | `g6.2xlarge` |  11/11 |           57m 13s |     14m 22s | 72m 52s | 13m 08s | 158m 32s |

Auto Scaling recovered from capacity rejections during Qwen startup and both scale-ups. The
corrected checkpoint guard accepted the Qwen service and its companion authentication update. Both
rows verified readiness, startup precision, inference with two instances, scale-down and restoration
of AZ rebalancing. Each reset removed the service, temporary access and image and verified the
shared project. The first reset preserved the Ministral image, weights and runtime cache.

**Warm measurements PASS.** Each cell used one serving instance, five warmups, 30 measured requests
and a 256-token output limit. All 300 measured requests succeeded. All Qwen responses and 143
Ministral responses ended early. The other seven Ministral responses reached the limit. The
generator used Transformers 5.22.0 with the pinned tokenizers and the `mistral-common` backend for
Ministral.

| Model     | Input tokens | Concurrency | Output tokens | Output tokens/s | Median latency (ms) | p95 latency (ms) |
| --------- | ------------ | ----------: | ------------- | --------------: | ------------------: | ---------------: |
| Qwen      | 510          |           1 | 13–82         |            27.5 |               1,838 |            2,752 |
| Qwen      | 509–510      |           4 | 20–93         |            91.1 |               2,357 |            3,320 |
| Qwen      | 509–510      |           8 | 13–103        |           144.9 |               3,090 |            4,215 |
| Qwen      | 4,096–4,097  |           1 | 30–216        |            21.9 |               2,995 |            3,993 |
| Qwen      | 4,096–4,097  |           4 | 13–105        |            49.8 |               5,179 |            7,505 |
| Ministral | 514          |           1 | 63–256        |            25.8 |               4,641 |            9,180 |
| Ministral | 513–514      |           4 | 76–256        |            89.0 |               4,676 |           10,216 |
| Ministral | 513–514      |           8 | 63–256        |           143.5 |               5,878 |           10,629 |
| Ministral | 4,100–4,101  |           1 | 95–256        |            21.9 |               7,881 |           10,925 |
| Ministral | 4,100–4,101  |           4 | 77–242        |            54.1 |              10,394 |           15,200 |

**Final teardown PASS.** Direct SSO renewal returned `InvalidGrant` during the final reset. The
runner kept access through the existing CLI role. A fresh SDK session succeeded after sign-in. The
cascade and checks took 2m 32s. Both audits, scoped discovery and 41 independent inventory queries
passed. The 11 remaining tags referred to eight terminated or absent instances, two absent snapshots
and a deleted NAT gateway. No live project resources remained. No manual deletion was needed. The
private scan flagged no credentials or inference payloads.

### Northern Virginia partial image launch

**December 29, 2026 UTC · BLOCKED.** Candidate
`5972ec47669b5fde052ff2be3fe99ada7a56e131` selected `large,gemma,llama` with automatic scheduling.
The [manifest](../../e2e/testdata/qualification/campaigns/vllm-0.36.0.json) and runtime digest
matched the [previous Virginia run](#northern-virginia-qwen-4b-and-ministral). Earlier passes
remain on their original revisions. The production code and model pins were unchanged.

- CLI SHA-256 was `2a57e08b0424b9cdda2fc6ede5677e0b6bed7aa21b15908dfed1df2a87ccd321`.
- Linux AMD64 `lvx-auth` SHA-256 was
  `33e468570ba38953bf16550c4ead3ba32d35da9153f0c58485f27c311e63d849`.

Offline checks, CLI and SDK identity, Docker digest and pinned weight access checks passed,
including gated Llama access. All four selected zones in `us-east-1` offered the required types.
The account had 64 G/VT vCPUs and none in use at preflight. The approved peak was two GPUs and
32 G/VT vCPUs. This run had no overall deadline or spending ceiling. Planning allowances were
$8 per hour, $20 fixed and $20 for two cleanup hours. Actual charges are unknown.

**Network PASS. Image batch BLOCKED.** Network setup took 4m 17s. The first batch stopped after
2m 06s. EC2 launched the `g6e.4xlarge` Qwen worker but returned `InsufficientInstanceCapacity`
for the `g6e.2xlarge` Gemma worker across all four public subnets. The runner could not verify
an unlaunched batch, so neither the capacity retries nor the idle pause applied. It initiated
cleanup. Neither image completed. The Llama build and all three service tests were `NOT RUN`.
This attempt produced no evidence about model startup or vLLM compatibility.

**Runner teardown FAIL. Independent cleanup verification PASS.** The pre-deletion audit reported
the one Qwen worker as an orphan. The runner terminated the worker and completed the cascade.
It preserved the audit failure and left the checkpoint at `inventory pending`. After teardown,
38 independent inventory queries succeeded. The two residual tags identified the terminated
instance and a deleted NAT gateway. The follow-up project audit and scoped purge preview were
clean. No live project resources remained. The private scan found no credentials or inference
payloads. The attempt took 18m 38s including 8m 58s for teardown.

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

We recommend [all eight rows](../policy.md#runtime-promotions) because the shared Python and CUDA
changes affect every family. Keep the T4, G5 and G6 passes on their recorded revisions. The Virginia
candidate added qualification controls and a project deletion fix for unstarted models. The runtime,
model pins and required checks are unchanged.

Three rows remain. Test native FP8 on L40S (`large`), Llama (`llama`) and Gemma (`gemma`) for model
loading, tokenizer and template differences. Confirm gated access before the Llama row. Stop on any
unresolved failure or cleanup gap. Obtain separate approval for further AWS work and for any later
promotion.
