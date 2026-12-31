# Staging and image build

For most deployments, start with [`lvx image add`](../02-deployment/04-models-and-images.md). A
temporary worker downloads the model and runtime, checks inference, and builds a launch AMI.
Services start from that AMI using `image_id`.

| Worker            | When to use it                                              | Output                                                                  |
| ----------------- | ----------------------------------------------------------- | ----------------------------------------------------------------------- |
| CPU model staging | Stage large downloads in S3 before starting the GPU worker. | Model data and a manifest under `models/<model-id>/` in project storage |
| GPU image build   | Add an image from a model reference or staged model.        | Launch AMI for service instances                                        |

```mermaid
flowchart TD
    Source[Hugging Face] -->|Direct build| Worker
    Source -->|Separate staging| CPU[CPU worker]
    CPU --> Staged[Model in project S3]
    Staged --> Worker
    Runtime[vLLM runtime via ECR cache] --> Worker
    subgraph Build[Temporary GPU image build worker]
        Worker[Acquire model and runtime] --> Check[Start and check inference]
        Check --> Bake[Bake launch image]
    end
    Bake --> AMI[Launch AMI]
    AMI --> Service[Service instances start from AMI]
```

The image's `--instance-type` selects the build worker. The service's `--instance-type` sizes the
fleet. The worker is temporary and the AMI remains available for service launches. See
[Core concepts](core-concepts.md#two-layers-of-staging).

## Choose a staging worker

For very large models,
[deploy the model first](../02-deployment/04-models-and-images.md#stage-a-model-before-building-an-image)
to move the Hugging Face download and S3 upload off the GPU worker. If a transfer fails, you can
retry staging before paying for GPU time. Once the weights are in S3, each image build can copy them
from there.

| Worker                        | Instance type  | Baseline network bandwidth |
| ----------------------------- | -------------- | -------------------------- |
| First choice for CPU staging  | `c6in.4xlarge` | 25 Gbps                    |
| Second choice for CPU staging | `c7i.4xlarge`  | 6.25 Gbps                  |
| Default GPU image build       | `g5.xlarge`    | 2.5 Gbps                   |

AWS lists these baselines for
[compute optimized](https://docs.aws.amazon.com/ec2/latest/instancetypes/co.html) and
[accelerated computing](https://docs.aws.amazon.com/ec2/latest/instancetypes/ac.html) instances.
Higher bandwidth can speed up staging when the network is the bottleneck. Actual transfer rates also
depend on the source and disk throughput.

**Check the regional On-Demand price before deploying.** LVX Deploy doesn't look up prices. Worker
cost and download throughput can vary.

- **Alternatives.** If neither preferred CPU worker is suitable and offered, the CLI looks for
  CPU-only `x86_64` instances with 8–16 vCPUs, 16–64 GiB of memory, and known minimum network and
  EBS baseline bandwidth. This broader search hasn't been validated in live staging runs.
- **Availability.** The search uses the project's public-subnet Availability Zones when known.
  Otherwise, it checks regional offerings and marks subnet availability unverified. An offering
  doesn't guarantee capacity.

### Accept an alternative instance type

1. Check the proposed type and specifications in `lvx plan`, `lvx preflight`, or `lvx deploy`.
   [Quota checks](aws-vcpu-limits.md) use that worker's vCPU count.
2. For an alternative outside the two preferred types, accept the **exact type** shown. This is
   required even with `--yes`.

```bash
lvx deploy --accept-staging-type proposed-instance-type
```

Deploy checks the type again. If the recommendation changes, review and accept the new choice.

- **Capacity error after confirmation.** The CLI retries the same type in other eligible public
  subnets. It keeps the confirmed type fixed.
- **New network lacks a suitable zone.** Launch fails. Run `lvx deploy` again to evaluate the actual
  subnet zones.

## Check image compatibility

New builds and retries require a [supported configuration](supported-inference.md). Choose a
compatible text-generation model hosted on Hugging Face, a pinned vLLM runtime, and an `x86_64`
instance with one NVIDIA GPU.

The [configuration catalog](image-build-recovery.md#how-new-images-use-saved-fixes) can apply a
known setting or suggest another build instance. See the
[image build recovery examples](../05-references/image-build-recovery-examples.md) for two models
that failed on the same GPU and required different fixes.

## Runtime image caching

Build workers pull runtimes from Docker Hub through an Amazon ECR pull-through cache.

- **First pull.** ECR creates a repository using the template installed by project bootstrap.
- **Later builds.** Workers reuse the cached image when available. Pulling it doesn't reset its age.
- **Expiration.** Tagged and untagged images become eligible **30 days after the push**. ECR usually
  removes them within 24 hours of eligibility. A referencing manifest list can delay removal. Empty
  repositories remain visible.
- **After expiration.** ECR can fetch the image again if the project still has access to the pinned
  digest on Docker Hub.

Existing AMIs already include the runtime. Cache expiration leaves running services and new
instances launched from those AMIs unaffected.

## Watch status

From your project directory, check staging and build progress.

```bash
lvx staging
```

The command reconciles queues with S3 and `lvx-state.yaml`, then shows status, task IDs, and hints.
It can clear stale `on_deploy` markers when state confirms the work is complete.

| During `lvx deploy`                        | What you see                                                                                 |
| ------------------------------------------ | -------------------------------------------------------------------------------------------- |
| Model staging                              | A worker line and one row per model, refreshed when the queue changes                        |
| Image build                                | Journal lines per image. `[ ]` means running, `[✓]` means complete, and `[-]` means skipped. |
| [Resume after detaching](deploy-resume.md) | Rerunning `lvx deploy` replays recorded progress.                                            |

### Why steps finish out of order

The runtime pull and model download run in parallel. A new model upload can continue during
container startup and health checks.

- `Waiting for runtime image pull before starting the inference container…` means the model may
  already be available while the runtime is still downloading.
- `Waiting for model upload to project storage before baking the launch image…` means the worker
  must finish the background upload before creating the AMI.

## Cancel in-progress work

**Cancellation stops workers** and marks tasks cancelled in cloud storage. The model or image stays
in `lvx-plan.yaml`.

| Scope                                                        | Command                                       |
| ------------------------------------------------------------ | --------------------------------------------- |
| One model download                                           | `lvx staging cancel --model model-name-or-id` |
| One image build                                              | `lvx staging cancel --image image-name-or-id` |
| All in-progress staging and build jobs, without confirmation | `lvx staging cancel --all --yes`              |

Run `lvx deploy` to retry after fixing the cause. If the failed build already registered an AMI,
[clean it up first](#recover-from-a-failed-build).

Active workers or services in `DEPLOYING` can block `lvx project delete --cascade` and some deletion
operations. Wait for services to settle and finish or cancel active jobs before retrying teardown.

## Build logs and console links

Run `lvx staging -v` for captured diagnostics. In `lvx deploy --verbose`, look for **Build logs in
AWS CloudWatch** under **Building Images**. The link appears once when worker log metadata becomes
available. For a failed build, follow the CloudWatch link to the attempt stream. If LVX Deploy only
knows the log group, the link opens that group so you can find the attempt by image ID.

| CloudWatch log group                                  | Contents                                                |
| ----------------------------------------------------- | ------------------------------------------------------- |
| `/lvx-deploy/<project-id>/image-build`                | All image worker and build attempt streams              |
| `/lvx-deploy/<project-id>/service/<service-id>`       | Service startup and container logs                      |
| `/lvx-deploy/<project-id>/service/<service-id>/usage` | [Usage events](inference-usage-logging.md) when enabled |

### Find a build attempt

- **Named image.** `<image-name>-<image-id>-<attempt>`, for example `tiny-img-a1b2c3d4-001`.
- **Unnamed image.** `img-a1b2c3d4-001`.
- **Retries.** Look for suffixes `002`, `003`, and so on. Each new worker captures the name when its
  attempt starts. Running workers keep their existing streams.

LVX Deploy limits image names to 80 characters. It sanitizes and, if necessary, truncates the name
while preserving the ID and attempt.
[CloudWatch stream names](https://docs.aws.amazon.com/AmazonCloudWatchLogs/latest/APIReference/API_CreateLogStream.html)
allow up to 512 characters and exclude `:` and `*`.

### Diagnose startup delays

- During inference health checks, new workers send `container.logs` and `health.wait.progress`
  events about every 30 seconds to the attempt stream.
- Workers scan up to 1,000 lines per read and keep the first exception they find and up to two
  recent exceptions across reads. An earlier error can still fall outside the scan.
- Each `container.logs` event holds up to 100 lines or 12 KB. Failed builds keep the exceptions and
  the last 20 available lines in diagnostics, with up to 500 bytes per line.
- An exited or out-of-memory container fails the build immediately. Otherwise, the inference health
  timeout is 30 minutes.
- An AMI snapshot can remain pending for more than an hour.

### Recover from a failed build

Run `lvx staging -v` for captured diagnostics. Wait for the worker to stop. If the build registered
an AMI or left snapshots, deploy the failed image's deletion before adding a replacement.
[Check whether you can retry in place](image-build-recovery.md#check-whether-you-can-retry-in-place).

### Retry with different settings

[Review the suggested change](image-build-recovery.md#review-the-suggestion), then
[edit one setting and retry](image-build-recovery.md#apply-a-fix-and-retry). Each retry can start a
billable GPU worker. See the
[Qwen recovery walkthrough](../05-references/image-build-recovery-examples.md#mamba-cache-allocation-failure-with-qwen35-9b)
for the commands and output.

### Find successful resources

Verbose deployment shows
[AWS console links](../05-references/cli-output.md#aws-console-links-in-verbose-deploys) once per
resource per invocation when the ID and region are known. Normal output and dry runs omit them.

- **Image in AWS** opens the AMI, including when completion occurred before the watch or was
  discovered on resume.
- **Service in AWS** opens the Auto Scaling group after finalization. If you detached during
  startup, rerun `lvx deploy --verbose` to finalize and see the link.

## When to rebuild images

- **New model or runtime.** Build a new image and deploy a new service.
- **Different fleet instance type.** Deploy a new service with the desired type. Reuse the image if
  compatible.

In both cases, [move the endpoint](endpoint-service-cutover.md) after verifying the new service.

## How image fingerprints work

LVX Deploy calculates a SHA-256 fingerprint locally and saves it in the image's
`resolved.fingerprint` field in `lvx-plan.yaml`. When you add an image, LVX Deploy uses the
fingerprint to flag duplicates. If a ready image's recorded fingerprint differs from the one in the
plan, `lvx plan` shows a rebuild.

| What changes                                       | Changes the fingerprint? |
| -------------------------------------------------- | ------------------------ |
| Pinned model revision                              | Yes                      |
| Runtime image digest                               | Yes                      |
| CPU architecture                                   | Yes                      |
| Runtime arguments, including switches and values   | Yes                      |
| Text-only mode or reasoning parser                 | Yes                      |
| Image name or description                          | No                       |
| Component IDs                                      | No                       |
| Build instance type with the same CPU architecture | No                       |
| Order of runtime arguments                         | No                       |

For example, adding `--runtime-arg enforce-eager` changes the fingerprint. Removing it with
`--remove-runtime-arg enforce-eager` restores the original fingerprint if all other inputs stay the
same. Recalculating the fingerprint doesn't start a build or incur AWS charges. Running `lvx deploy`
can start a billable build.

## Deploy order (pointer)

Deployment prepares the network foundation before launching workers. Model staging and image builds
finish before the service and endpoint phases. See
[Deployment order](../05-references/plan-deploy-operation-order.md).

## Related

- [Supported inference](supported-inference.md)
- [Quick start](../01-getting-started/03-quick-start.md)
- [Staging commands](../05-references/commands.md#deploy-and-monitor)
- [AWS vCPU limits](aws-vcpu-limits.md)
