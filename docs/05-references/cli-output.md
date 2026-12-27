# CLI output reference

For a quick check, read **Result** and the warnings below it. Before deploying, compare the
[plan diff](#plan-diff-lvx-plan--deploy-preview) with the
[order of operations](#order-of-operations). If a command is still running, look for
[progress and detach prompts](#deploy-and-long-watches).

## Headers

Check the project and AWS account before confirming any changes.

```text
LVX Deploy
my-project (prj-abc12345) • AWS us-west-2 (123456789012)
```

The first line names the command or LVX Deploy. The second shows the project name and ID, provider,
region, and account when available.

Commands that require AWS data print the header first. Muted activity lines stay visible after the
results load. Some checks run in parallel.

| Command                                  | Activity after the header                                                                                             |
| ---------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `lvx plan`                               | Resolves credentials and checks regional EC2 offerings together, then fetches quota and usage together when required. |
| `lvx deploy`                             | Reuses the deploy session for the quota check. Expect quota lines without a second credential lookup.                 |
| `lvx preflight`                          | Checks AWS access and permissions.                                                                                    |
| `lvx project audit`, `lvx project prune` | Scans for orphans. Prune then streams confirmation and deletion progress.                                             |
| `lvx staging`                            | Reconciles queues from cloud storage before showing **Model Staging** and **Image Build**.                            |

## Status marks

| Mark            | Meaning                                      |
| --------------- | -------------------------------------------- |
| `[✓]`           | Success or ready                             |
| `[✗]` or `FAIL` | Blocked or failed check                      |
| `<!>`           | Warning. Check whether it blocks deployment. |
| `(ℹ)`           | Information or next step                     |
| `→ …`           | Step in progress                             |

Bootstrap steps and deployment journal lines include timestamps such as `16:04:02`. Components
appear as `name (id)`, for example `q-img (img-e4jnbp8j)`, or just the ID when unnamed.

## Command shapes

- **Plan, preflight, audit, and staging** group results into sections. Look for a result line and a
  suggested next command.
- **Add, edit, delete, and restore** show a short outcome, then a YAML diff and review hints when
  applicable. Model and image commands can also show [resolution progress](#resolve-debug).
- **Bootstrap, deploy, and prune** stream progress as work runs. Bootstrap and deploy can finish
  with a result block or success summary.

One blank line separates blocks, including activity lines, diffs, and command hints. Three or more
consecutive blank lines in static output can indicate a formatting issue.

### Plan Diff (`lvx plan` / deploy preview)

`lvx plan` and the preview in `lvx deploy` use the same layout. Look for **Plan Diff Summary**
before **Order of Operations** when pending work has YAML changes. The summary appears with or
without `-v`.

```text
  Stage model

  + name: hf
  + id: mdl-test
  + ref: org/demo
```

The title names the action. The YAML identifies the component.

| Marker    | Meaning                              |
| --------- | ------------------------------------ |
| `+`       | Added line                           |
| `-`       | Removed line                         |
| `~`       | Changed value, shown as `old -> new` |
| No marker | Unchanged context                    |

#### Which values are compared?

- **After a component command**, the diff compares the same entry before and after the edit to
  `lvx-plan.yaml`.
- **In a plan preview**, the diff shows the expected effect of each operation. It omits `meta`, full
  resolution details, and `on_deploy` lines.

For example, scaling a service to zero compares its last reconciled capacity with the plan. Both
instance counts change to `0`. A network create can show `enabled: false -> true` before deployment
updates the file. An image build can show a changed
[fingerprint](../03-guides/staging-and-image-build.md#how-image-fingerprints-work).

#### Why the counts differ

Use **Order of Operations** to check all pending work. Some steps have no YAML block.

- **Endpoint and key updates.** State doesn't keep the old plan fields. Review the diff printed by
  the edit command.
- **Key rotation and endpoint rewiring.** These actions can run without a YAML comparison.
- **Worker and storage setup.** Tasks such as preparing project storage have no matching plan entry.

Run `lvx plan -v` for a note when only some operations have YAML blocks. Multiple models can also
[share one staging step](#order-of-operations) while retaining separate diffs.

### Order of Operations

Read the numbered list in dependency order. For example, in this plan the model stages before the
service is created.

```text
Order of Operations

  1/2 Stage model hf (mdl-test)
  2/2 Create service api (srv-test)

Result: PENDING (2 operations)
```

- **Grouped staging.** A step such as `Stage 4 models with one ephemeral worker` lists the models
  underneath. Each has its own YAML block. A note after **Result** explains the grouping.
- **Journal steps.** `-v` expands each operation without changing its order. Look for
  `Launch model staging ephemeral worker` when a launch is planned.
- **Mixed changes.** Key and endpoint deletions run before service changes. Unused images can be
  removed before builds. Model deletions follow service work. See
  [Plan and deploy operation order](plan-deploy-operation-order.md) for the full sequence and
  exceptions.

### Results, warnings, and blockers

After **Result**, look for **Resume State** if present, then `(ℹ)` notes, `<!>` warnings, and any
command hint. `lvx plan` uses the heading `LVX Deploy Plan` and can suggest running `lvx deploy`.
The deploy preview uses `LVX Deploy` and omits that hint.

- **Compatibility errors.** Before resolving AWS credentials or starting workers, plan and deploy
  check pending image builds and service rollouts against
  [supported inference](../03-guides/supported-inference.md). Known violations appear together with
  a fix or cleanup command for each component. The command exits nonzero without rewriting the plan.
  Delete-only cleanup remains available.
- **Plan warnings.** Check credentials, network foundation and edge, project deletion, and
  [vCPU quotas](../03-guides/aws-vcpu-limits.md). A warning in `lvx plan` can block `lvx deploy`.
  Run [preflight](#preflight-and-audit) before deploying.
- **Image retries.** One note lists the reason for each retry. On failure, deploy shows the image,
  cause, and CloudWatch link when available. Look for **Suggested fix** in `lvx deploy` or
  `lvx staging`. Run `lvx staging -v` to see the build settings, alternative fixes and captured
  container diagnostics. The
  [Qwen recovery walkthrough](image-build-recovery-examples.md#mamba-cache-allocation-failure-with-qwen35-9b)
  shows the suggested edit, the Local save notice and the setting applied to the next image.

## Deploy and long watches

### Simulate a deployment

A dry run simulates phases, journal steps, and watches without changing AWS resources. **Check the
local plan afterward.** With AWS access, the CLI can still
[save a regional replacement](../03-guides/instance-types.md#plan-and-deploy-reconcile) for an
unchecked `g5.xlarge` default in `lvx-plan.yaml`.

```bash
lvx deploy --dry-run
```

An apply session includes the plan preview. A resume-only session skips it.

- **AWS session available.** Live checks can add work to the preview, such as a network repair.
- **Session unavailable.** The preview can use local plan and state alone. Look for the
  `(ℹ) Dry Run Preview` note.
- **Known vCPU shortfall.** Deployment stops before confirmation, even with `--dry-run` or `--yes`.

On completion, the **Dry Run** line confirms that no deployment operations ran.

### Follow a live deployment

**Detaching leaves AWS work running and can incur charges.** Press **Enter** when the live footer
offers to detach. Run `lvx deploy` again to [resume](../03-guides/deploy-resume.md) when safe.

| Output                         | What to look for                                                                                                   |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------ |
| Phase title and timestamps     | Current work and elapsed time for each step                                                                        |
| **Launching Ephemeral Worker** | IAM, security group, then EC2. The success line names the subnet and identifies the primary subnet after failover. |
| **Staging Models**             | The queue updates in place in a terminal. Redirected output repeats the queue when it changes.                     |
| **Starting service**           | Instance health checks. Press **Enter** to detach while service startup continues in AWS.                          |
| `<!>` on standard error        | Nonfatal notices about skipped optional work, limited permissions, or cleanup                                      |
| Failed journal step            | Deployment stopped. Fix the cause before retrying.                                                                 |

**Save new API tokens securely.** Deploy prints each token once when creating or rotating a key. It
can also print a `curl` example after an endpoint deploy or key change. A service scaled to zero
gets no example.

### AWS console links in verbose deploys

`lvx deploy --verbose` links to each completed image and service once per invocation. Service links
open the Auto Scaling group in the regional EC2 console, even after you scale to zero.

| Label             | Destination               | When it appears                                                   |
| ----------------- | ------------------------- | ----------------------------------------------------------------- |
| `Image in AWS:`   | AMI in the project region | After a build completes, including on resume                      |
| `Service in AWS:` | Auto Scaling group        | After service finalization, even when no startup wait is required |

If you detach during service startup, the link appears when a later verbose deploy finalizes the
service. Polling won't repeat a link. Normal verbosity, dry runs, and missing resource metadata omit
these links.

For ongoing builds, use **Build logs in AWS CloudWatch** near the start of **Building Images**. It
opens the
[shared build log group](../03-guides/staging-and-image-build.md#build-logs-and-console-links).

## Preflight and audit

`lvx preflight` groups checks by credentials, operator access, and permissions. Look under **Fixes**
for suggested corrections.

### EC2 capacity

Image builds, model staging workers, and new or scaled services can trigger a capacity check. Each
On-Demand family gets a row comparing the regional quota, vCPUs already in use, and estimated peak
demand. Usage includes pending and running instances across the account in that region.

| Status | Meaning                                            | Next step                                                                                     |
| ------ | -------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `OK`   | The estimated peak fits the quota.                 | Check regional and subnet availability separately.                                            |
| `FAIL` | The peak exceeds the quota.                        | Use **Fixes** for the requested total, headroom, Service Quotas link, and retry instructions. |
| `WARN` | The CLI couldn't read Service Quotas or EC2 usage. | Check permissions. A warning alone exits zero unless you use `--strict`.                      |

`lvx plan` warns and exits zero on a known shortfall when it can assume the automation role. Review
the quota, usage when known, estimated peak, and build or service details. See
[AWS vCPU limits](../03-guides/aws-vcpu-limits.md#check-before-deploy) before retrying.

### Project audit

`lvx project audit` looks for AWS resources no longer linked to project state, mostly by tag.

- **`Result: CLEAN`** means the scan found no orphans.
- **Orphans listed.** Review the inventory before following the
  [`lvx project prune` hint](../02-deployment/11-audit-and-prune.md).

## Color and automation

Set `NO_COLOR=1` or redirect output to disable ANSI color. Status symbols such as `[✓]` remain.

```bash
NO_COLOR=1 lvx preflight --strict
```

For automation, check the exit status. This reference covers human-readable terminal output. It
doesn't define a `--json` or `--yaml` format.

## Verbose flag (`-v`) by command

`-v` and `--verbose` are equivalent. The extra detail depends on the command.

| Command                           | What verbose output adds                                                                                                 |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `lvx plan`                        | Journal steps and a note when only some operations have YAML diffs                                                       |
| `lvx deploy`                      | Verbose preview, deployment progress, and [AWS console links](#aws-console-links-in-verbose-deploys)                     |
| `lvx staging`                     | Saved worker diagnostics for failed image builds                                                                         |
| `lvx model add`, `lvx model edit` | Request URLs and **Resolved model** details                                                                              |
| `lvx image add`, `lvx image edit` | Request URLs and available model and runtime summaries, including the runtime tag, digest, image size, and catalog entry |

## Resolve debug

On model and image `add` and `edit` commands, use `-v` for summaries and `--debug` for raw HTTP
responses. The flags work independently. Combine them for both.

| Option    | Hugging Face model lookup       | Runtime lookup on image commands                                                |
| --------- | ------------------------------- | ------------------------------------------------------------------------------- |
| Default   | `Resolving model …`             | `Resolving runtime …`                                                           |
| `-v`      | `GET` URL and model summary     | `HEAD` and `GET` URLs, catalog entry, and runtime summary                       |
| `--debug` | `GET` URL and Hugging Face JSON | Each request with the `HEAD` digest or full Docker Hub or GitHub `GET` response |

- `LVX_RESOLVE_VERBOSE=1` or `true` enables `-v`.
- `LVX_RESOLVE_DEBUG=1` or `true` enables `--debug`.
- Combine an environment setting with a flag, such as `LVX_RESOLVE_VERBOSE=1` and `--debug`, to get
  both kinds of output.

Resolve diagnostics omit authorization headers and tokens. Review raw metadata responses before
sharing a capture.

## GPU sizing hints (image / service)

Check which GPU the message names. Image commands evaluate the **build worker**. Service commands
evaluate the **fleet**. Each uses its own `--instance-type`.

| Message                            | What the estimate includes                                          |
| ---------------------------------- | ------------------------------------------------------------------- |
| `Estimated model weight size …`    | Serialized weights from Hugging Face safetensors parameter metadata |
| `Resolved model repository size …` | Fallback to `used_storage_bytes`, including non-weight files        |

Neither number predicts exact runtime VRAM use. Leave room for the runtime and KV cache. The image
build checks that the model loads and passes its health check.

### When you see each kind of output

#### Model and runtime checks

LVX Deploy accepts model names without an allowlist. On image add or edit, it checks Hugging Face
pipeline metadata before resolving the runtime or saving the change.

- **Known non-text pipeline.** The command stops. Choose a `text-generation` model. Selecting vLLM
  explicitly can't override an incompatible `pipeline_tag`.
- **Missing pipeline metadata.** Verify the model supports text generation, then use the suggested
  command with `--runtime vllm`. Explicit selection allows the change with a `<!>` notice.
- **Non-default vLLM version.** An informational message shows the selected version and recommended
  default. A version outside the tested baseline doesn't trigger a confirmation.

#### Model size exceeds GPU memory

- **Image add or edit.** When you add an image or change its model, runtime, or worker type, review
  the `<!>` warning before saving. One `[y/N]` prompt can cover both a large download and GPU fit.
  Declining prints `Operation cancelled` and leaves the plan unchanged.
- **Service add or edit.** The fleet sizing warning appears after the change. It doesn't block the
  plan write.
- **Suggested instance.** If EC2 offerings were checked, the warning can suggest an available
  single-GPU NVIDIA `x86_64` type that fits the estimate.

`--yes` (`-y`) skips image download and sizing confirmations. It can't override a pipeline error or
approve a much larger instance automatically.

### Other rules

#### No sizing warning

A warning requires a GPU snapshot and an estimate larger than one GPU's memory. When weight metadata
is available, it takes precedence even if the full repository is much larger.

- **Image.** Check `instance_type` and `resolved.gpu` in `lvx-plan.yaml`.
- **Service.** Check `instance_type` and `gpu` on the service.
- **Missing weight metadata.** Resolve the model again with `lvx image add` or a model source change
  through `lvx model edit` to refresh the metadata.

Multi-GPU instances and tensor parallelism are outside the
[supported inference scope](../03-guides/supported-inference.md).

#### Regional instance selection

When you omit `--instance-type` on image or service creation, the CLI starts with `g5.xlarge`. Look
for `Fetching EC2 availability for us-west-1…` with your project region.

| What you see                              | What happens                                                                                           |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `(ℹ) Using g4dn.xlarge …`                 | A close, eligible regional substitute replaces the unavailable default.                                |
| `<!>` and a confirmation                  | A much larger GPU requires approval before saving. With `--yes`, specify `--instance-type` explicitly. |
| `(ℹ) Region availability was not checked` | Without credentials, the unchecked default stays in the plan.                                          |
| Explicit type unavailable                 | The command fails and lists nearby NVIDIA choices. Multi-GPU and non-`x86_64` types are ineligible.    |

With working credentials, `lvx plan` or `lvx deploy` can recheck an unchecked default.

- **`(ℹ) Updated image …` or a service update.** The CLI **saves a close replacement** to the plan.
- **`<!>` with an edit command.** A large change or architecture mismatch leaves the plan unchanged.
  Set `--instance-type` with `lvx image edit` or `lvx service edit`.
- **Launch failure.** Check the reported Availability Zones against the project public subnets.
  `lvx deploy -v` adds the EC2 request ID.

See [Instance types](../03-guides/instance-types.md#plan-and-deploy-reconcile) for the rules that
protect existing builds and services.

## When output looks wrong

1. Check `NO_COLOR` and whether output goes to a terminal.
2. If a deploy watch ended early, check the
   [detach and resume hints](../03-guides/deploy-resume.md).
3. For reproducible spacing issues or missing results, include a `NO_COLOR=1` capture in your
   report. **Remove tokens, credentials, and private project details before sharing.**
