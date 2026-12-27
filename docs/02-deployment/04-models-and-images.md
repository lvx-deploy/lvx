# 04. Models and images

Use `lvx image add` to plan a service image from a model hosted on Hugging Face. Run `lvx deploy` to
build it. For very large models,
[staging the weights in S3 first](#choosing-whether-to-stage-a-model) can shorten the GPU build.

## Build an image

Check [model and runtime compatibility](../03-guides/supported-inference.md) before you deploy. The
build uses a **billable GPU instance**. Larger models may require more GPU memory than the default
instance provides.

```bash
lvx image add Qwen/Qwen2.5-0.5B-Instruct --name qwen
lvx plan
lvx deploy
```

The temporary GPU worker starts vLLM and waits for it to load the model and pass a health check.
Only then does the worker create the Amazon Machine Image (AMI) that services launch from. If the
model runs out of GPU memory during startup, the build fails without creating an AMI.

### Choose a build worker with `--instance-type`

The default build worker is `g5.xlarge` (one NVIDIA A10G) when AWS offers it in your project region.
Otherwise, LVX Deploy may select another eligible type.

**The model must fit on the build GPU**, even if you stage the weights in S3 first. Leave room for
the weights, vLLM, and the cache for your chosen context length. Moving from `g5.xlarge` to
`g5.2xlarge` doubles the vCPUs and system memory but keeps the same GPU. If you require more GPU
memory, consider a single-GPU G6e instance with an NVIDIA L40S.

Set `--instance-type` on the image for the build worker and
[on the service](05-services.md#--instance-type) for the instances that serve requests. Compare
[GPU memory by instance type](../03-guides/instance-types.md#compare-gpu-memory) and check
[tested deployments](../05-references/tested-deployments.md) for examples.

### Choose a runtime with `--runtime`

LVX Deploy defaults to **vLLM 0.34.0** because that's the version used in our
[tested deployments](../05-references/tested-deployments.md). It gives you a consistent starting
point across new images. You can choose another release if your model requires a newer feature or a
specific fix.

| Selection                             | Version used                                 |
| ------------------------------------- | -------------------------------------------- |
| Omit the flag or use `--runtime vllm` | Recommended default, currently `v0.34.0`     |
| `--runtime vllm@latest`               | Latest stable release when you add the image |
| `--runtime vllm@v0.34.0`              | The specified version, here `v0.34.0`        |

To select a runtime explicitly, choose one of these commands.

```bash
lvx image add Qwen/Qwen2.5-0.5B-Instruct --runtime vllm@latest --name qwen-latest
lvx image add Qwen/Qwen2.5-0.5B-Instruct --runtime vllm@v0.34.0 --name qwen-pinned
```

LVX Deploy saves the model revision, runtime version, and container digest when you add the image.
**Even with `vllm@latest`, later builds and deploys reuse the saved digest.**

#### Before switching vLLM versions

Even a small version bump can change how vLLM loads a model, allocates GPU memory, or formats chat
responses. The same model could fail to start on a GPU it previously fit on, or your client could
receive reasoning and answer text in different fields.

The CLI shows a notice for versions outside the tested baseline. Some models also depend on
[version-specific settings](../03-guides/supported-inference.md#runtime).

1. Read the [vLLM release notes](https://github.com/vllm-project/vllm/releases) and the model card.
   Check the model architecture, quantization, and chat template.
2. Build a separate image and deploy a test service. Keep the model revision, GPU type, and context
   limit the same so you can isolate the effect of the version change.
3. Send representative requests through your client, including long prompts and streaming. Compare
   response fields, errors, and latency before
   [switching the endpoint](../03-guides/endpoint-service-cutover.md).

### Pass runtime arguments

Use `--runtime-arg` once per option on `lvx image add` or `lvx image edit`. Supply the runtime's
long option name without leading dashes. Use `name=value` for a value or just `name` for a switch.

```bash
lvx image add Qwen/Qwen2.5-0.5B-Instruct --name trial \
  --runtime-arg max-model-len=8192 --runtime-arg enforce-eager
lvx image edit trial --runtime-arg max-model-len=4096 --remove-runtime-arg enforce-eager
lvx plan
```

The edit changes the context limit and removes the switch. Other arguments stay in place. On
`image add`, `--remove-runtime-arg` skips a catalog setting for that name. On `image edit`, it
restores the runtime default. **`0` is a literal value.**

You can edit runtime arguments offline. When you change only these arguments, LVX Deploy reuses the
model, runtime, and build hardware saved in `lvx-plan.yaml`. It checks EC2 again if you change the
instance type or if the saved hardware details are incomplete or belong to a different type.

Adding, changing, or removing an argument updates the
[image fingerprint](../03-guides/staging-and-image-build.md#how-image-fingerprints-work). Reordering
arguments leaves it unchanged.

- Specify each name once per command. LVX Deploy converts underscores in the top-level option name
  to dashes. It preserves nested keys and everything after the first `=`.
- Quote the whole argument if your shell would interpret it, for example
  `--runtime-arg 'rope-scaling={"rope_type":"linear","factor":2.0}'`. LVX Deploy passes each option
  as one argument, in name order. It doesn't split values on spaces or commas.
- LVX Deploy reserves the model and tokenizer selection, served name, listening address and port,
  URL root, TLS and API key settings, text-only controls, reasoning parser and `config` file. Use
  the image's `--runtime` and `--instance-type` flags to choose the runtime and build worker.

**Use only trusted arguments and never pass secrets.** Values can appear in the plan, state, Local
catalog, CLI output and launch command. LVX Deploy accepts unfamiliar options. Your pinned runtime
checks whether it supports them and their values. A typo can cause a **billable build** to fail at
startup. Check the runtime documentation and review `lvx plan` before deploying. Custom settings
don't expand [supported inference](../03-guides/supported-inference.md).

### Tune memory and scheduling

These examples use vLLM options. Try one change at a time so you can compare the result.

| Example                                    | What it changes                                                                                                      |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------- |
| `--runtime-arg max-model-len=8192`         | Limits the combined prompt and output to 8,192 tokens, including the chat template. Check the model's context limit. |
| `--runtime-arg max-num-seqs=128`           | Caps the sequences scheduled per iteration. A lower limit can free memory and reduce throughput.                     |
| `--runtime-arg gpu-memory-utilization=0.9` | Sets vLLM's GPU memory fraction to 90%. A lower fraction leaves less space for the cache.                            |

### Reuse fixes from successful retries

When you add an image, LVX Deploy checks the
[Community catalog](../03-guides/image-build-recovery.md#refresh-community-fixes) and your Local
fixes in `~/.lvx-deploy/inference-configs.yaml`. Only reviewed Community fixes marked automatic can
apply without confirmation on an exact match. Local fixes require confirmation. Choose hardware
yourself and check the applied settings in `lvx plan`.

Use `lvx ic list` to inspect both catalogs. See
[Image build recovery](../03-guides/image-build-recovery.md) to
[check matching rules](../03-guides/image-build-recovery.md#how-new-images-use-saved-fixes),
[manage Local fixes](../03-guides/image-build-recovery.md#inspect-and-manage-fixes) or
[preview a Community contribution](../03-guides/image-build-recovery.md#contribute-a-fix).

### Change the runtime or context limit

**Before the build**, you can change these settings with `lvx image edit`.

```bash
# Refresh the pinned version and digest to the latest stable vLLM release
lvx image edit image-name-or-id --runtime vllm@latest

# Restore the runtime's default context limit
lvx image edit image-name-or-id --remove-runtime-arg max-model-len
```

**After a failed build**, you can change tuning and the build instance once the worker stops if
there are no registered images or snapshots. Keep the model and runtime pinned for the retry.

**After a successful build**, create a new image and service to change inference settings. To keep
the same URL, [move the endpoint to the new service](../03-guides/endpoint-service-cutover.md).

## Choosing whether to stage a model

**Build directly for most models.** When you add the image, LVX Deploy records the model revision.
During the build, the GPU worker downloads that revision from Hugging Face while it pulls the
runtime. The worker saves the weights in the project's S3 bucket for reuse.

**Consider separate staging for very large models.** A temporary _CPU_ worker downloads the weights
from Hugging Face and uploads them to S3 before you start the GPU build. LVX Deploy prefers
`c6in.4xlarge`, then `c7i.4xlarge`. Both have higher baseline network bandwidth than the default
`g5.xlarge` GPU worker, which can speed up the transfer to S3.

The GPU worker then copies the weights from S3 and skips the Hugging Face download and S3 upload.
This can shorten the image build, especially when the download would otherwise keep a GPU waiting.
The extra worker takes time to start, so total deployment time can still be longer.

### Stage a model before building an image

**Deploy the model before adding the image.** If you plan both together, the GPU worker can download
the model directly and LVX Deploy can skip the separate CPU worker.

Check the proposed worker in `lvx plan`. Both preferred types require
[16 Standard vCPUs](../03-guides/aws-vcpu-limits.md) in the region. Instance and storage charges
apply. Review
[worker selection and costs](../03-guides/staging-and-image-build.md#choose-a-staging-worker) before
accepting an alternative.

```bash
lvx model add Qwen/Qwen3-8B --name qwen3-8b
lvx plan
lvx deploy
```

Once the model is `READY`, add an image using the model's name, ID, or model reference. This example
uses a larger GPU worker. Check model compatibility, GPU memory, regional availability, quota, and
price before choosing an instance.

```bash
lvx image add qwen3-8b --name qwen3-8b-img --instance-type g6e.xlarge
lvx plan
lvx deploy
```

## Instance and build progress

Image builds can take tens of minutes. You can plan a service while its image builds. Deployment
waits for the image before launching the service.

- **Check progress** with `lvx staging`.
- **Resume after detaching** with `lvx deploy`. The CLI reconciles progress with AWS.
- **If the build fails**, run `lvx staging -v` and follow
  [Image build recovery](../03-guides/image-build-recovery.md) before retrying.
- **Stop a build** by following the
  [cancellation and recovery steps](../03-guides/staging-and-image-build.md#cancel-in-progress-work).
