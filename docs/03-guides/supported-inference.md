# Supported inference

LVX Deploy configures vLLM to serve compatible text-generation models from Hugging Face in your AWS
account. The `lvx-auth` sidecar authenticates API requests by default. Start with the
[recommended configuration](#recommended-starting-point) or check your model, runtime, and instance
against the requirements below.

## Capabilities

| Area     | Supported configuration                                                                                   |
| -------- | --------------------------------------------------------------------------------------------------------- |
| Provider | AWS                                                                                                       |
| Model    | A text-generation model hosted on Hugging Face and compatible with the selected vLLM version              |
| Access   | Public, private, and gated repositories. Release approval for private and gated delivery remains pending. |
| Runtime  | vLLM with the recommended default, latest stable release, or an explicit version                          |
| Hardware | One NVIDIA GPU per `x86_64` instance, tensor parallel size `1`                                            |
| API      | `GET /v1/models` and `POST /v1/chat/completions`, including streaming chat responses                      |

Other routes may pass through vLLM or `lvx-auth`. LVX Deploy doesn't validate their behavior.

You can manage image builds, services, endpoints, and API keys through the CLI.

- **Access and usage.** Authenticate requests, limit rates, rotate keys, and record usage metadata.
- **Capacity.** Configure [concurrency-based autoscaling](service-autoscaling.md), scale to zero,
  and restore capacity. Review
  [autoscaling validation and limitations](service-autoscaling.md#validation-and-limitations) before
  relying on it in production.
- **Operations.** Detach and resume deployments, audit resources, and tear down projects.

## Tested deployments

The [v0.1.0 quick start](../05-references/tested-deployments.md#quick-start) passed with
`Qwen/Qwen2.5-0.5B-Instruct` on `g5.xlarge` using the default `vllm@v0.34.0`.
[Earlier tests](../05-references/tested-deployments.md#tested-configurations) used different CLI
revisions. Those results apply only to the recorded configurations and revisions.

Separate candidate runs have exercised private and gated model delivery. See
[Project credentials](project-credentials.md) for access requirements and qualification limits.

## Choosing a configuration

### Model

LVX Deploy accepts models tagged `text-generation` without a model-name allowlist. Check
architecture, custom code, quantization, tokenizer, and chat template requirements against your vLLM
version.

The CLI checks Hugging Face pipeline metadata when you add or edit an image and before starting an
AWS worker.

| Pipeline metadata           | What to do                                                                                                                                            |
| --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `text-generation`           | Check runtime compatibility and GPU memory before deploying.                                                                                          |
| Missing                     | The CLI warns you. Verify text-generation compatibility, then specify `--runtime vllm` or an explicit vLLM version.                                   |
| Known incompatible pipeline | The CLI blocks inference image creation unless the text-only integration below applies. Other non-text models can still be staged as reusable assets. |

#### Text-only integration for selected architectures

With the recommended `vllm@v0.34.0`, LVX Deploy can automatically configure recognized Qwen 3.5,
Ministral 3, and Gemma 4 vision-language architectures for **text input only**.

- **Qualification.** This integration remains unqualified. Test the exact checkpoint and instance
  type before production. Individual checkpoints may fail to load or fit.
- **Inputs.** Image, audio, video, and multimodal embedding inputs remain unsupported.
- **Reasoning output.** For the recognized Qwen and Gemma architectures, the image records the
  matching vLLM reasoning parser. It separates generated reasoning output without switching thinking
  on or off. Validate thinking options against the model's chat template.

### vLLM release status

LVX Deploy reviews stable vLLM releases before recommending a new default. A newer version can be
available through `vllm@latest` while we check its compatibility. Existing images keep their pinned
runtime.

| vLLM                                                 | Status       | What this means                                                                           |
| ---------------------------------------------------- | ------------ | ----------------------------------------------------------------------------------------- |
| [0.36.0](https://github.com/lvx-deploy/lvx/issues/8) | Under review | We're checking text-only serving. AWS tests haven't started.                              |
| [0.35.0](https://github.com/lvx-deploy/lvx/issues/7) | Deferred     | The 0.36.0 review covers these changes, so we're skipping a separate GPU test run.        |
| 0.34.0                                               | Recommended  | Default for new images. See [tested deployments](../05-references/tested-deployments.md). |

### Runtime

| Selection                                 | Behavior                                                     |
| ----------------------------------------- | ------------------------------------------------------------ |
| Omit `--runtime`, or use `--runtime vllm` | Use the recommended default, currently `vllm@v0.34.0`        |
| `--runtime vllm@latest`                   | Discover the latest stable vLLM release designated by GitHub |
| `--runtime vllm@<version>`                | Use the specified version                                    |

The default matches the [tested deployments](../05-references/tested-deployments.md). You can select
another vLLM release for compatible text-generation models. The CLI shows a notice when you select a
version outside the tested baseline.

**Use vLLM 0.34.0 for the recommended text-only configuration.** The
[0.36.0 qualification candidate](https://github.com/lvx-deploy/lvx/issues/8) also recognizes Qwen
3.5, Ministral 3 and Gemma 4 for text-only testing when the resolved version is exactly
`vllm@v0.36.0`. This candidate is unverified. Other versions still block the image build for these
architectures. The automatic 0.34.0 scheduler fix does not carry over to 0.36.0.

Even on the tested version, startup can depend on runtime settings. During testing, Qwen3.5 9B
failed to start on `g6.2xlarge` (L4) because vLLM couldn't allocate enough cache. The test passed
with
[vLLM configured for at most 128 active sequences](../05-references/image-build-recovery-examples.md#mamba-cache-allocation-failure-with-qwen35-9b).
You can
[tune scheduling and memory](../02-deployment/04-models-and-images.md#tune-memory-and-scheduling)
for other configurations. User settings and shared reports do not expand tested coverage.

Before changing versions,
[test the new runtime with your workload](../02-deployment/04-models-and-images.md#before-switching-vllm-versions).

- **Pinning.** The image definition records the concrete version and container digest. Later builds
  and deployments reuse the digest, even with `vllm@latest`.
- **Discovery.** Latest selection requires GitHub and container registry access. If the release's
  container isn't available yet, retry later or select a different version.
- **Before a build.** Run `lvx image edit <image-id> --runtime vllm@latest` to refresh the
  selection.
- **After a build.** Create a new image and service, then
  [move the endpoint](endpoint-service-cutover.md).

### Instance type

Choose the [build worker and service fleet](instance-types.md) separately. The default is
`g5.xlarge` when offered in the project region. Otherwise, LVX Deploy can select a nearby eligible
alternative.

- Allow GPU memory for weights, runtime overhead, and the KV cache.
- Check runtime compatibility, regional availability, [vCPU quota](aws-vcpu-limits.md), and price.

## Recommended starting point

The [quick start](../01-getting-started/03-quick-start.md) uses these settings.

| Setting                  | Value                        |
| ------------------------ | ---------------------------- |
| Model                    | `Qwen/Qwen2.5-0.5B-Instruct` |
| Runtime                  | `vllm@v0.34.0`               |
| Image worker and service | `g5.xlarge` when available   |

Adjust these choices for your workload. Maintainers record exact revisions, results, and limitations
in the [release test evidence](../../test/qualification/README.md).

## Current limitations

The v0.1 inference contract excludes the following configurations.

- **Providers** other than AWS
- **Runtimes** other than vLLM, including vLLM-Omni
- **Hardware and execution** using CPU inference, ARM, AMD GPUs, multiple GPUs, or tensor
  parallelism across GPUs
- **Workloads** including embeddings, reranking, speech, image, video, diffusion, omni, and
  arbitrary multimodal inference

Review model licensing and validate latency, throughput, capacity, and cost for your configuration.

You can inspect and clean up existing files with unsupported configurations. The CLI blocks builds
and rollouts for them.

- [Cancel staging or builds](staging-and-image-build.md#cancel-in-progress-work)
- [Remove project resources](../02-deployment/12-project-teardown.md)
- [Inspect build logs](staging-and-image-build.md#build-logs-and-console-links)
- [Resume deployment](deploy-resume.md)
