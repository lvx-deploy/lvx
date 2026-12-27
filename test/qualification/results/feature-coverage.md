# Feature coverage

These checks ran on different candidates and configurations from October through December 2026. Only
the two October 30 baseline passes have maintainer approval. Assess changes since each tested
candidate before reusing a result. See [vLLM 0.34.0 results](vllm-0.34.0.md) for workload
measurements and [supported inference](../../../docs/03-guides/supported-inference.md) for current
support.

## Operational findings

| Area                            | Observed outcome                                                                                                                                                                                  | Scope and limitations                                                                                                                                      |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Deployment baseline             | Both runs passed authenticated API, streaming, and usage privacy checks. Both rotated keys, scaled to zero, restored service, and completed teardown.                                             | The October 30 runs covered [one A10G configuration](#october-and-november), the model and chat APIs, detach and resume, and no-op deploys.                |
| Orchestration                   | A single deploy completed the cascade. Detach and resume preserved resource identities, and API, no-op, and cleanup checks passed.                                                                | The cascade required corrections and a procedural deviation. Tests used two images or two services. Image concurrency results combined attempts.           |
| Model diversity                 | LVX Deploy built an AMI with TinyLlama and served authenticated chat requests.                                                                                                                    | The test covered one pinned TinyLlama revision on A10G.                                                                                                    |
| Component lifecycle             | LVX Deploy added, edited, deleted, and restored components and enforced dependency checks.                                                                                                        | Tests covered keys, endpoints, services, models, images, and networks. Network checks required fixes and reruns.                                           |
| First deployment                | The first deploy skipped the auth manifest on `f81b719`. On `570421f` the manifest preceded service launch and the authenticated API passed.                                                      | [December 27 quick start](vllm-0.34.0.md#december-27-quick-start-rerun). One new project with one fixed-capacity G5 service.                               |
| Authentication and limits       | The sidecar returned HTTP 429 at the per-key limit, rejected oversized bodies, and reloaded limits in place. It rejected excess concurrent requests and recovered.                                | Limits applied per instance. The test used the default 32 MiB body limit.                                                                                  |
| Anonymous endpoints             | Anonymous requests returned HTTP 429 above the per-IP limit and succeeded again below it. Restoring authentication reinstated the key requirement.                                                | The tests excluded capacity and DDoS protection.                                                                                                           |
| Usage logging                   | LVX Deploy enabled and disabled logging and changed retention from 7 to 30 days and back to 7. Privacy checks passed.                                                                             | The test covered one service. Delivery durability, billing accuracy, and multi-instance behavior remain unverified.                                        |
| Credentials and private models  | LVX Deploy added, refreshed, deleted, and restored Docker Hub credentials. It recognized HTTP 401 for an invalid token and fetched the pinned private model after refresh.                        | Token-exposure scans passed in the November 19 replay. [Credential coverage](#outstanding-qualification) remains partial.                                  |
| Team access                     | AWS allowed trusted roles, denied new sessions for removed or untrusted roles, and restored access when trust returned. LVX Deploy detected role drift between plan and state.                    | One person used two roles in separate directories on November 19.                                                                                          |
| Staging and recovery            | LVX Deploy reconciled detached staging work, handled cancellation and retry, recreated a manifest, and reused an image. It reported injected worker and quota failures.                           | Missing credentials could surface after network or storage creation. See the [T4 retry](#december-27-t4-regression).                                       |
| Inference catalog recovery      | LVX Deploy diagnosed the Mamba cache failure, recommended 128 sequences, saved the fix after a successful retry, and reused it on a fresh image that served authenticated inference.              | One pinned Qwen3.5 9B workload on `g6.2xlarge` in Ohio. The test covered the contribution preview and verified teardown.                                   |
| Unrecognized image failure      | Staging showed one diagnosis hint. The local prompt passed privacy checks. Reducing the sequence limit to 128 produced a ready AMI and a repeatable contribution draft.                           | The December 24 replay used two builds on one image. The interactive question, service startup and requests were **NOT RUN**.                              |
| Audit, prune, and local cleanup | Prune removed only the synthetic image-task prefix. Local purge and teardown with retained state succeeded after recovery.                                                                        | Guard objects, the bucket, and bootstrap resources survived pruning. Tag and name searches covered recognized ownership markers only.                      |
| HTTPS                           | LVX Deploy waited for certificate validation and endpoint DNS separately. TLS and authenticated API checks passed, redeploy made no changes, and teardown removed the expected DNS records.       | The November 19 replay used a public resolver to bypass a cached negative DNS response while preserving the hostname and SNI.                              |
| Cutover and rollback            | All 165 streaming requests succeeded during cutover and rollback.                                                                                                                                 | The November 19 replay followed [routing and rollback failures](#failures-and-corrections).                                                                |
| Teardown recovery               | The first deploy started service deletion without waiting. The second resumed deletion and the third completed cleanup.                                                                           | November 19 checks included pre- and post-deploy audits and direct verification that temporary roles, assignments, credentials, and DNS records were gone. |
| Scaling policies                | LVX Deploy applied fixed and elastic capacity bounds and created, updated, and removed scaling policies.                                                                                          | Tests included a retired latency policy. See [current autoscaling behavior](../../../docs/03-guides/service-autoscaling.md).                               |
| Autoscaling                     | At target 0.5, the T4 fleet scaled out and back in with 1,500 successful streams. At target 1.0, the A10G fleet handled 900 successful requests.                                                  | Targets were test inputs. A later run recorded an endpoint outage during instance replacement.                                                             |
| Fleet telemetry                 | One T4 instance published metrics and a temporary sidecar collected metrics from two. The fleet recovered above minimum capacity after workload changes, missing metrics, and collector loss.     | Insufficient capacity blocked two earlier launches.                                                                                                        |
| WAF controls                    | LVX Deploy enabled, updated, and disabled WAF. Managed rules blocked requests. The rate rule allowed 113 requests before the first HTTP 403. A request succeeded 324 seconds into the test.       | The December 17 rate test used an approximate limit of 100 requests per five minutes. CloudWatch attributed the blocks to `lvx-rate-limit`.                |
| WAF chat body policy            | Strict mode returned HTTP 200 at 8,191 bytes and HTTP 403 at 8,192 and 8,193 bytes. Count mode allowed all three sizes and longer streaming and non-streaming chats, with nine size-rule matches. | The December 17 synthetic probes used [corrected criteria](#failures-and-corrections).                                                                     |
| ECR runtime cache               | Deploy applied the 30-day policy to an existing repository. A new one inherited it on first pull. Preview retained fresh images. Repeated refreshes preserved the policy.                         | Conflict handling and project isolation checks passed on December 19.                                                                                      |
| Scheduled cache expiration      | ECR expired the tagged image index about 6 hours 17 minutes after eligibility. The repository survived and a pull restored the same digest under the same policy.                                 | A separate one-day policy exercised the scheduler. ECR deferred deletion of 20 images referenced by the index.                                             |
| Image build after cache miss    | The build repopulated ECR with the pinned digest, passed health checks, and produced an available AMI. The policy stayed attached and redeploy made no changes.                                   | The December 19 test forced a cache miss. Audit, purge inventory, and template lookup confirmed cleanup of the build and adoption projects.                |

## Failures and corrections

- **December 24 unrecognized image failure · FAIL.** The first build used an 8,192-token context and
  16,384 sequences on a single `g5.xlarge`. The container exited when vLLM rejected the sequence
  limit. The worker stopped without leaving an AMI or root snapshot in state. The CLI recognized no
  matching diagnosis. The prompt included the sequence limit, omitted the raw scheduler message and
  project ID, and left both project files and the empty Local catalog intact. The step to change the
  limit to 128 and retry failed after four seconds. The runner discarded the underlying error. The
  precise failing operation is unknown. A second worker never launched. Successful recovery, the
  contribution notice and draft, and the interactive prompt were **NOT RUN** on that attempt.
- **December 24 recovery replay · automated test FAIL, manual checks PASS.** The same scheduler
  failure and diagnosis checks passed. The CLI edited the image successfully. The private test then
  rejected the model entry that LVX Deploy adds to the plan when the weights become ready. This
  explains the replay failure. The first run did not retain enough evidence to confirm the same
  cause. The corrected test required exactly one ready model linked to the image, with the original
  repository and revision. Offline checks rejected an unrelated, extra or unready model and an
  enabled edge. The CLI binary stayed unchanged.

  The revised plan and strict preflight passed. Attempt 2 kept the same image and 8,192-token
  context and changed only `--max-num-seqs` from 16,384 to 128. The Go test timed out after 36
  minutes while EC2 was creating the snapshot. The operator extended the inspection period with the
  original cleanup watchdog active. EC2 confirmed the AMI was available and the root snapshot was
  complete. The deployed `lvx-auth` checksum matched the frozen binary.

  `lvx staging -v` reconciled the image to READY and the build to SUCCEEDED with matching
  fingerprints and no error. It showed one contribution notice without prompting. Two offline
  `lvx image contribute trial` processes using a copy of the completed project produced identical
  drafts. Both described the one change, marked the cause unconfirmed and limited verification to
  the build. The project files stayed unchanged, the Local catalog stayed empty and
  `lvx image diagnose trial` rejected the stale failure. No draft was sent. The interactive question
  and the notice on an attached deploy remain **NOT RUN**. For future runs, allow for the snapshot
  wait and resume observation of the same build if the test times out.

- **December 22 inference catalog recovery · BLOCKED.** Strict preflight passed for one `g6.2xlarge`
  in `us-east-1`. EC2 returned insufficient capacity in both project subnets during the first image
  build. The worker never started. The expected Mamba cache failure and retry, Local catalog save
  and reuse, and authenticated serving were **NOT RUN**. Cascade teardown, audit, and purge preview
  passed. Direct inventory found no nonterminated project instances, AMIs, or snapshots and
  confirmed the bootstrap stack was deleted.
- **December 22 three-zone retry · BLOCKED.** Editing the undeployed network's zone count left an
  `UPDATE` intent, so the test rejected the starting plan before provisioning. Re-adding the
  foundation restored `CREATE` with three zones. The corrected run passed strict preflight. EC2
  returned insufficient capacity in all three project subnets. The recovery and serving checks
  remained **NOT RUN**. Cascade teardown, audit, and purge preview passed. Direct inventory
  confirmed no nonterminated project instances, AMIs, snapshots, or bootstrap stack.
- **December 22 Oregon retry · BLOCKED.** The launcher and watchdog were updated to use the approved
  region in the run sheet. The same pinned Qwen3.5 9B workload passed strict preflight in
  `us-west-2`. EC2 returned insufficient `g6.2xlarge` capacity in all three project subnets. The
  worker never started and the recovery and serving checks remained **NOT RUN**. Cascade teardown,
  audit, and purge preview passed. Direct inventory confirmed no nonterminated project instances,
  AMIs, snapshots, or bootstrap stack.
- **December 22 Ohio retry · FAIL at diagnosis.** Strict preflight passed in `us-east-2` and EC2
  launched a `g6.2xlarge`. vLLM logged that the default 256 sequences exceeded 241 available Mamba
  cache blocks. The persisted error dropped that line from the final 20-line excerpt and kept the
  later generic engine shutdown traceback. The scenario stopped before suggesting or applying 128
  sequences. Retry, Local catalog save and reuse, and authenticated serving were **NOT RUN**.
  Cascade teardown, audit, purge preview, and direct inventory passed. The offline correction keeps
  up to three earlier exception lines from the bounded log capture. A regression replay classified
  the observed failure as Mamba cache and produced the 128-sequence suggestion. Offline CLI recovery
  and compressed user-data size checks passed. The corrected Ohio rerun passed all 14 checks. See
  [the corrected Ohio run](#december-22-inference-catalog-recovery).
- **October 29 baseline.** Code changed during the diagnostic, invalidating release qualification.
  The October 30 clean rerun and smoke test passed. Teardown of the separate October 29 G5 startup
  diagnostic (v5) remains unconfirmed.
- **November 16 autoscaling.** High-rate long streams exceeded the error threshold and short
  requests failed to establish saturation. The first capacity block left untracked worker IAM
  resources requiring manual removal. After a state persistence fix, cascade removed them on retry.
- **November 18 cutover.** Retargeting returned `401 no_route` on 5 of 150 streams. Another 160
  streams succeeded before rollback exposed an old target group's health-route defect. After the
  rollback fix, cascade advanced before services drained, leaving a reference to a deleted image.
  The November 19 manual replay passed. Standalone `TestLiveAWSScenarioPreflight` was **NOT RUN**.
  The operator checked account, session, quota, identity, DNS, and strict CLI preflight directly.
- **December 17 image build.** Compressed EC2 user data exceeded the 16,384-byte limit by 14 bytes.
  The CLI panicked after creating worker IAM and a security group, before launching a GPU. The
  diagnostic used best gzip compression and returned errors safely. Targeted tests, build, probes,
  scoped teardown, and purge preview passed.
- **WAF enforcement.** Association succeeded on retry after a propagation delay. The December 17
  test incorrectly required 200 at 8,192 bytes. The
  [corrected criteria](../runbook.md#waf-chat-body-probes) require rule attribution at that
  boundary. CloudWatch confirmed `SizeRestrictions_BODY` for both strict blocks and
  `lvx-block-oversize-non-chat` for the four oversized path or method variants that returned
  HTTP 403. Requests without a User-Agent returned HTTP 403. Missing authentication returned
  HTTP 401.
- **WAF rollback.** One 8,193-byte request passed immediately after rollback. A check 30 seconds
  later confirmed the block. The clean run verified a no-op, rollback with the same ALB, ACL, and
  instance, ACL removal, scoped teardown, and an empty purge preview.
- **Key exposure.** The first WAF run printed its disposable API key. The key was deleted and secret
  removal verified. The clean run redacted the key.
- **ECR policy checks.** Tagged manifest responses could differ from stored digests, so the probe
  used ECR inventory. Template creation required wildcard IAM checks for `ecr:CreateRepository` and
  `ecr:PutLifecyclePolicy`. Bootstrap now owns the template and ECR created the shared role. IAM
  simulation confirmed project-scoped deploy writes. The old bootstrap blocked changes. Preflight
  and deploy preserved a conflicting policy and passed after its removal. Direct inventory verified
  cleanup of failed fixtures.
- **ECR build.** An isolated Docker config resolved a credential-helper block. After a DNS outage,
  the build resumed in the same project and polling resumed on the original timed fixture. The
  snapshot required two wait extensions. The wrapper timed out, but direct AMI, ECR, and CLI checks
  verified the build before teardown.
- **ECR observation.** AWS SSO expired during polling. After sign-in, CloudTrail confirmed the
  scheduled action on the original digest. All 20 remaining digests matched the
  `ImageReferencedByManifestList` events. The test did not measure their eventual expiration.

## Outstanding qualification

- Docker Hub username edits, the full Hugging Face credential lifecycle, and certificate-deletion
  retry remain unverified. The additional-region decision was deferred.
- Maintainer review is pending for autoscaling and the December checks. Actual charges remain
  unreconciled.

## Tested configurations

### October and November

- **October 30.** Clean rerun `596a084` and supported-path smoke `0d1ce55` used pinned
  Qwen2.5-0.5B-Instruct, `vllm@v0.32.0`, and one x86_64 A10G on `g5.xlarge` in `us-west-2`.
- **November 19.** The combined access, HTTPS, cutover, and teardown replay used
  `7c544d2a387e1a0963eff9cad93c8964b80289c4`.

### December 17–21 WAF and ECR

- **December builds.** Both used one `g4dn.xlarge` T4 at a time in `us-east-1`,
  `Qwen/Qwen2.5-0.5B-Instruct` at `7ae557604adf67be50417f59c2c2f167def9a775`, and `vllm@v0.34.0` at
  `sha256:20fdb089454afbb324efa4110a2c025ff7b27cc1a086e07aa580b18df8ad1ce1`.
- **December 17 WAF chat body policy · PASS under corrected criteria.** Regional ALB, authenticated
  root chat via `lvx-auth`, 8,192-token context, $30 ceiling, eight hours plus two for cleanup. The
  original candidate was `6cdcc958557cab4985afca89535b0c40aeba6229` and the diagnostic used
  `3845bb89f4fed63b7ab7aad666c77d3dec490041`. The clean candidate
  `1d09460a4103466b6a04def257d163229a71322b` passed build, vet, the Go suite, four probe tests, and
  live preflight. CLI SHA-256 `9fe7fe2e71176384096064334322666d4eec6a7362b92497afaa9eb4f4c9af2b`.
- **December 19 ECR build after a cache miss · PASS.** Candidate
  `19035b150ab33748cb653931971e64cc3eed9dfc` used disposable projects, a $100 ceiling and 48 hours
  including cleanup. CLI SHA-256 `79d1479e8a5ea31df368b5d2c3795f4ef15fc149b806f1b7b5f15c940144e597`.
- **December 19–21 ECR scheduled expiration · PASS.** The one-day test used the December 19 ECR
  candidate in `us-east-1` without launching compute. ECR cached `library/hello-world:latest` at
  `sha256:8c1bdbe92e92a6c632bd8ece95b3547a40c7607df1e44fd91f649a030a4abdd1` on December 19 at
  21:57:24 UTC. CloudTrail recorded `PolicyExecutionEvent` on December 21 at 04:14:35 UTC. ECR
  confirmed refill at 07:31:39 UTC. Pre- and post-delete audits were clean. Purge found no
  candidates and direct checks confirmed removal of the ECR resources and project infrastructure.

### December 22 inference catalog recovery

- **Virginia, two zones.** Candidate `054f9d730dfb967f0466c63b2c310957abe7c6af`, CLI SHA-256
  `0366c4469ae7ac3c05a4f9f5b42f7416c6c36a7bb28ab9ae90964f435b25235b`. The `general-g6` row pinned
  Qwen3.5 9B at `c202236235762e1c871ad0ccb60c8ee5ba337b9a` and vLLM 0.34.0 at
  `sha256:20fdb089454afbb324efa4110a2c025ff7b27cc1a086e07aa580b18df8ad1ce1`. The first build used
  8,192 tokens and the runtime scheduler default. The planned retry used 128 sequences. The run
  stopped before GPU startup and finished teardown in under four minutes from launch.
- **Virginia, three zones.** Same source candidate and pinned inference inputs. CLI SHA-256
  `ad8570993f26f96aa1754e99f46f1604fe3ee54f38e4984bbc922da9d215741b`.
- **Oregon retry.** Candidate `761247e207915400a5bd548d79cf9ea5e9684923`, CLI SHA-256
  `12fcbc75f16e98516c35290ab7487eb9c97da0740a6e609d34e22214c827752b`. The pinned model, runtime,
  compute and inference settings matched the Virginia attempts.
- **Ohio retry.** Candidate `3cd7bf9456194ec70b1c8ccbfca6160441e301a9`, CLI SHA-256
  `a899dd8dde18a2590f832edfbdc4560e4ded7c3a876e256915ab3e04bae25dcb`. The run used the same pinned
  inputs as Oregon and Virginia. The Ohio worker reached vLLM startup on its first build and
  completed teardown within about 30 minutes of test launch.
- **Corrected Ohio run · PASS.** Candidate `f72e597892159c836efb10d012faffcc57074f1b`, CLI SHA-256
  `f2f76a075456494ac5183e8989023dcee95e4309fd5e15728334d5934566fedb`. The same pinned `general-g6`
  workload reproduced the failure at 256 sequences with 241 Mamba cache blocks. The 128-sequence
  retry built successfully and saved the Local entry. A fresh image retained 128 after the entry was
  removed and passed build, service, authenticated streaming, privacy, context boundary, and no-op
  checks. The run took about 3 hours and 50 minutes, including cascade teardown and audit. Direct
  inventory confirmed no project instances, AMIs, snapshots, VPC, or bootstrap stack.

### December 24 G5 checks

**Maintainer review pending.** All three runs used candidate
`40bc89e8f800b11841d9f86925d8f8ede6665d35` in `us-east-1`, CLI SHA-256
`f6a88ed03b0ad363b04ef65e6bf649b49af828b26bfb4d0f146020eb5ec37874` and Linux sidecar build SHA-256
`c407e08c602f1b0d17b9e8017c004b721431d833f85ce39ce4a586e55aad4527`. All selected
`Qwen/Qwen2.5-0.5B-Instruct` revision `7ae557604adf67be50417f59c2c2f167def9a775` and vLLM 0.34.0
digest `sha256:20fdb089454afbb324efa4110a2c025ff7b27cc1a086e07aa580b18df8ad1ce1`. The tests used the
pins from the [vLLM campaign](../../e2e/testdata/qualification/campaigns/vllm-0.34.0.json) (SHA-256
`69b398b445dba42552471be92a958be1b6eaed6ee8df3617126ddef7704110bb`). Each run allowed four hours of
work and two hours for cleanup with $10 reserved for cleanup. Detached local watchdogs supervised
the first two runs after macOS denied workspace access to the scheduled job. The replay ran under
direct observation with an independent cleanup watchdog. Strict preflight, cascade teardown, audits
and scoped purge previews passed. Follow-up inventory found zero remaining resources across 22
checks per project. Billing is pending.

- The initial recovery test and the replay each allowed one GPU, four G/VT vCPUs and $25. The replay
  ran two workers sequentially. Direct checks confirmed both instances terminated and the AMI and
  root snapshot were gone.
- The [quick start](vllm-0.34.0.md#december-24-quick-start) allowed two GPUs, eight G/VT vCPUs and
  $30.

### December 27 T4 regression

The [vLLM 0.36.0 T4 run](vllm-0.36.0.md#aws-t4-regression) owns the worker interruption and
retry check for this campaign. The CPU staging retry succeeded while the single T4 continued
serving the smaller model. The runtime summary records both pins, the candidate and cleanup.
