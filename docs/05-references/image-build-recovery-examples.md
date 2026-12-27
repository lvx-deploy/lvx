# Image build recovery examples

Qwen3.5 9B and Gemma 4 E4B-it both failed to start on a `g6.2xlarge` with an NVIDIA L4. The error
message pointed to a different fix in each case. Match your error to the examples below, then follow
[Image build recovery](../03-guides/image-build-recovery.md) to check whether you can retry safely.

| Startup error                                                                | What worked                               | What happens on a matching `lvx image add`                          |
| ---------------------------------------------------------------------------- | ----------------------------------------- | ------------------------------------------------------------------- |
| [Too few Mamba cache blocks](#mamba-cache-allocation-failure-with-qwen35-9b) | Lower the sequence limit on the same GPU. | An exact Community match can apply the limit automatically.         |
| [Insufficient KV cache](#insufficient-kv-cache-with-gemma-4-e4b-it)          | Switch to a GPU with more memory.         | The CLI suggests a different instance and leaves the choice to you. |

Both AWS tests used vLLM 0.34.0, BF16 weights, text-only serving and an 8,192-token context. Results
apply to the [tested configurations](tested-deployments.md). To inspect the exact model revisions
and runtime digests without starting a build, run these commands from any directory.

```bash
lvx ic show qwen3.5-9b-scheduler
lvx ic show gemma-4-e4b-l40s
```

## Mamba cache allocation failure with Qwen3.5 9B

The default scheduler requested 256 sequences. In the original test, `Qwen/Qwen3.5-9B` had only 238
Mamba cache blocks. The build passed with `--runtime-arg max-num-seqs=128`, so the Community catalog
now applies that limit to matching builds.

We disabled the fix in a later test to verify recovery. This time vLLM had 241 blocks. These
examples use the current CLI syntax and illustrative IDs. You can leave the Community fix enabled.

### 1. Read the error

The compact `lvx deploy` output identifies the failed image and suggests a change. During a live
watch, the container summary and CloudWatch link can appear earlier in the progress output.

```text
[✗] Image build failed
  Deployment stopped before creating services that require the failed images.

recovery-trial (img-xvftw3r3): Inference container exited with code 1 (OOM-killed: no)
  CloudWatch logs: <attempt link>

  Qwen/Qwen3.5-9B / vllm@v0.34.0 / g6.2xlarge

  [✗] Mamba cache allocation failure
      vLLM requested 256 sequences but had only 241 Mamba cache blocks.

  Suggested fix

      Reduce the maximum sequence count
      lvx image edit img-xvftw3r3 --runtime-arg max-num-seqs=128

      This may reduce throughput.

  After making changes, review lvx plan and retry with lvx deploy.

  <!> Retrying can incur additional GPU charges.

Run `lvx staging -v` for captured diagnostics
```

Run `lvx staging -v` to compare the settings used in the failed attempt with the alternatives. In
this example, lowering the sequence count lets you keep the same GPU. Switching GPUs can change the
price.

```text
  Configuration

      Model             Qwen/Qwen3.5-9B
      Runtime           vLLM v0.34.0
      Instance          g6.2xlarge
      Runtime arg       max-model-len=8192

  Fixes

    1. Reduce the maximum sequence count

        lvx image edit img-xvftw3r3 --runtime-arg max-num-seqs=128

        This may reduce throughput.

    2. Use a GPU with more memory

        Check instance pricing and GPU memory for both the build and service.

  Retry

      lvx plan
      lvx deploy

  <!> Retrying can incur additional GPU charges.

  Diagnostics

      Container         exited
      Exit code         1
      OOM killed        No
      Launch image      Not created

      CloudWatch logs: <attempt link>

  Container startup errors and recent logs

      ValueError: max_num_seqs (256) exceeds available Mamba cache blocks (241).
```

vLLM required one block per sequence. When it reports both counts, LVX Deploy suggests half the
requested sequences, capped at the available blocks. Here that gave 128. The GPU and context limit
stayed the same.

### 2. Edit the failed image and retry

After checking that the worker stopped and left no AMI or snapshots, change the limit and review the
plan. **Confirm the deployment only if you're ready to pay for another build.**

```bash
lvx image edit img-xvftw3r3 --runtime-arg max-num-seqs=128
lvx plan
lvx deploy
```

The retry succeeded. When the image reached `READY` with a launch AMI, the CLI printed this notice.
If you detached, run `lvx staging` or `lvx deploy` to refresh the result.

```text
Image img-xvftw3r3 recovered after a Mamba cache allocation failure.
Saved the change to --runtime-arg max-num-seqs in the local catalog. Review with lvx ic show f09e105d0a49 or preview a draft with lvx ic contribute f09e105d0a49.
```

### 3. Inspect the saved fix

Use the **Local** ID from the notice or `lvx ic list`. The fix ID differs from the image ID.

```bash
lvx ic list
lvx ic show f09e105d0a49
```

The YAML includes the model revision, runtime digest and time of recording. Here are the fields that
explain the change.

```yaml
instance_type: g6.2xlarge
failure: mamba_cache
inference:
  runtime_args:
    max-num-seqs: "128"
```

### 4. Check the next image

Add a new image with the same model revision, runtime digest and build instance. Leave the sequence
limit out so the CLI can check the catalogs.

```bash
lvx image add Qwen/Qwen3.5-9B --name catalog-replay \
  --runtime vllm@v0.34.0 --instance-type g6.2xlarge --runtime-arg max-model-len=8192
lvx plan
```

If your Local suggestion matches, the CLI asks whether to apply it. In a noninteractive session,
pass `--runtime-arg max-num-seqs=128` explicitly to reproduce the successful retry. With only the
matching Community entry, the CLI applies the reviewed fix automatically.

```text
(ℹ) Applied configuration fixes for Qwen/Qwen3.5-9B with vllm@v0.34.0 on g6.2xlarge.
Community catalog • --runtime-arg max-num-seqs=128
```

The tested image with that sequence limit built successfully and served authenticated requests. If
the model revision has changed, the old fix won't match.

The [matching rules](../03-guides/image-build-recovery.md#how-new-images-use-saved-fixes) also
account for the build instance. We tested the same model on `g5.xlarge` (A10G) with
`--runtime-arg max-num-seqs=128`, but we didn't establish that the default fails there. Pass the
limit explicitly to reproduce that configuration.

## Insufficient KV cache with Gemma 4 E4B-it

On `g6.2xlarge`, vLLM couldn't allocate enough key-value (KV) cache for `google/gemma-4-E4B-it` at
8,192 tokens. A shorter context can reduce the cache requirement. We wanted to keep the full 8,192
tokens, so we tested whether a lower sequence limit would help.

### 1. Check what the retry established

| Build instance       | Sequence limit  | Result                                                               |
| -------------------- | --------------- | -------------------------------------------------------------------- |
| `g6.2xlarge` (L4)    | Runtime default | KV cache allocation failed.                                          |
| `g6.2xlarge` (L4)    | 64              | Container creation timed out before we could check cache allocation. |
| `g6.2xlarge` (L4)    | 64              | With a longer timeout, vLLM reached the same KV cache error.         |
| `g6e.2xlarge` (L40S) | Runtime default | The build passed with 24.65 GiB available for KV cache.              |

The timeout alone left the result unclear. The next attempt confirmed that reducing the sequence
limit to 64 still left too little memory for the requested context. We removed the override and
switched to an L40S.

### 2. Review the hardware change

For a matching L4 build, the Community catalog suggests `g6e.2xlarge`. The CLI keeps your selected
instance until you change it. The catalog entry records the failed build type and the alternative
that worked.

```yaml
instance_type: g6.2xlarge
failure: kv_cache
alternative_instance_type: g6e.2xlarge
```

**A different instance can change the hourly cost.** Check regional availability, pricing and
[GPU memory](../03-guides/instance-types.md#compare-gpu-memory). Before editing, confirm the
[worker has stopped and no build artifacts remain](../03-guides/image-build-recovery.md#check-whether-you-can-retry-in-place).

For a failed image that still uses the default scheduler, replace `trial` with its name or ID.
Review the plan before confirming another billable build.

```bash
lvx image edit trial --instance-type g6e.2xlarge
lvx plan
lvx deploy
```

If you previously set a sequence limit, `--remove-runtime-arg max-num-seqs` restores the runtime
default. Changing both the limit and instance in one retry won't produce a
[Local fix](../03-guides/image-build-recovery.md#which-changes-get-saved).

### 3. Check the service GPU

Changing the build worker leaves the
[service instance type](../02-deployment/05-services.md#--instance-type) unchanged. The tested
service also used `g6e.2xlarge`. Check that the GPU you choose for the service can load the image
and serve requests at the configured context length.
