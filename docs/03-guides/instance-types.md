# Instance types

Choose a build worker and a service fleet separately. Both require an eligible `x86_64` EC2 instance
with exactly one NVIDIA GPU in the project region.

| Where you set `--instance-type`         | What it controls                                                                       |
| --------------------------------------- | -------------------------------------------------------------------------------------- |
| `lvx image add` or `lvx image edit`     | The temporary worker that loads the model, checks inference, and builds the launch AMI |
| `lvx service add` or `lvx service edit` | Every instance in the service's Auto Scaling group                                     |

The image pins the model, vLLM runtime, and CPU architecture. A service can use a different
compatible instance type. Check [Supported inference](supported-inference.md) before choosing
hardware.

## Regional defaults

- **Flag omitted.** LVX Deploy starts with `g5.xlarge` (one A10G, 4 vCPUs). Without AWS credentials
  it keeps that default unchecked.
- **Default unavailable.** The CLI looks for an eligible regional GPU closest to the A10G in memory,
  then closest to 4 vCPUs. An informational line names both types and their hardware.
- **Much larger alternative.** Review the confirmation before saving the plan. **`--yes` won't
  accept this change.** Use `--instance-type` to make an explicit choice.
- **Explicit type.** When EC2 can be queried, an unavailable type fails the command and the CLI
  suggests nearby GPUs. Multi-GPU and non-`x86_64` types are ineligible.

## Plan and deploy reconcile

If the CLI couldn't check `g5.xlarge` when you added an image or service, `lvx plan` and
`lvx deploy` check again when EC2 becomes available.

| Result                            | What happens                                                                                                        |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| Close eligible replacement        | The CLI **writes the replacement to `lvx-plan.yaml`**. Look for an `(ℹ)` note with the name and ID or the ID alone. |
| Replacement requires confirmation | The CLI keeps the current value and prints a `<!>` warning with an edit command.                                    |
| Credentials still missing         | The plan keeps the unchecked default.                                                                               |

This check leaves `READY` images, builds in progress, and services with recorded state unchanged.
Sizing warnings use the hardware recorded for each component.

- **Image.** Check `instance_type`, `resolved.gpu`, and `resolved.architecture` for the build
  worker.
- **Service.** Check `instance_type` and `gpu` for the fleet.

To override a suggested replacement before deployment, use
`lvx image edit <id> --instance-type <type>` or `lvx service edit <id> --instance-type <type>`.

## Compare GPU memory

**A larger instance doesn't always give you more GPU memory.** Moving from `g5.xlarge` to
`g5.2xlarge` doubles the vCPUs and system memory. Both have one A10G with the same amount of GPU
memory. Switching to `g6.xlarge` changes the GPU to an L4 but still gives you the same capacity.

| Instance type         | vCPUs | System memory | NVIDIA GPU | GPU memory |
| --------------------- | ----- | ------------- | ---------- | ---------- |
| `g5.xlarge` (default) | 4     | 16 GiB        | A10G       | 22 GiB     |
| `g5.2xlarge`          | 8     | 32 GiB        | A10G       | 22 GiB     |
| `g6.xlarge`           | 4     | 16 GiB        | L4         | 22 GiB     |
| `g6e.2xlarge`         | 8     | 64 GiB        | L40S       | 44 GiB     |

If the weights and runtime require more GPU memory, a single-GPU G6e instance gives you twice the
capacity of the default. Check the
[AWS instance specifications](https://docs.aws.amazon.com/ec2/latest/instancetypes/ac.html) and
regional pricing for both the build worker and the service.

## Tested model and instance type combinations

[Recorded deployments](../05-references/tested-deployments.md) include the same pinned Qwen3.5 9B
checkpoint on G5 and G6, plus other model families and precisions on A10G, L4, and L40S. Results
apply only to the recorded inputs.

## How to choose

1. **Estimate weight memory.** FP16 uses about two bytes per parameter. A 7B model requires roughly
   14 GB for weights alone.
2. **Leave room for the runtime and KV cache.** As a starting estimate, allow 1.3–1.5 times the
   weight size in GPU memory. The KV cache grows with sequence length and concurrency, even if you
   use 4-bit or 8-bit weights.
3. **Size each stage.** The build worker must run the model for the build checks. Choose the fleet
   for your workload's memory, latency, and throughput requirements. Compare regional pricing before
   committing to a larger GPU.
4. **Check quota and capacity.** Include running workloads and concurrent builds in your
   [vCPU estimate](aws-vcpu-limits.md). An offering in a region doesn't guarantee capacity in a
   project subnet.
5. **Test representative traffic.** Measure bursts and latency before relying on
   [autoscaling](service-autoscaling.md).

### Tips

- A `g5.xlarge` uses 4 G and VT vCPUs. A `g5.2xlarge` uses 8. An 8-vCPU quota can cover either one
  on its own. A multi-GPU `g5.12xlarge` is ineligible regardless of quota.
- Burstable `t*` instances don't meet the GPU requirement.
- At worker launch, deployment checks EC2 again. If only other zones offer the type, compare the
  listed project public-subnet zones with the offering zones. Use `lvx deploy -v` for the EC2
  request ID.

### Example

To use `g5.xlarge` for both stages, add the image and service to the plan.

```bash
# g5.xlarge for image build and service.
lvx image add \
  Qwen/Qwen2.5-0.5B-Instruct \
  --runtime vllm \
  --instance-type g5.xlarge \
  --name qwen

lvx service add qwen --name api --instance-type g5.xlarge
```

## Changing fleet size after deploy

To change the **number of instances**,
[edit the capacity bounds](../02-deployment/10-scaling-services.md).

To change the **instance type** after a service has state, deploy a new service. Use
`lvx endpoint edit <endpoint> --service <new-service>` and follow
[Endpoint service cutover](endpoint-service-cutover.md) to switch traffic safely.

## FAQ

### Can one service mix instance types?

No. Each instance in a service uses the same `instance_type`.

### Can one image back different GPU sizes?

Yes. Each service can choose a compatible single-NVIDIA-GPU `x86_64` instance offered in its region.

### What if the model barely fits?

Leave room for memory fragmentation and the KV cache. Consider more GPU memory, a shorter context,
lower concurrency, or a compatible quantized checkpoint. See
[GPU sizing hints](../05-references/cli-output.md#gpu-sizing-hints-image--service).

### What if my region lacks `g5.xlarge`?

Review the [regional default](#regional-defaults), explicitly choose another eligible type, or use a
region that offers `g5.xlarge`.
