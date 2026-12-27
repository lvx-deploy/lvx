# 05. Services

A service runs a [built image](04-models-and-images.md) on an EC2 Auto Scaling group. You can plan
the service as soon as you add the image. Deployment waits for the build to finish before launching
instances.

## Add a service

This example plans one `g5.xlarge` instance. Check
[GPU memory and cost](../03-guides/instance-types.md) before choosing the fleet hardware.

```bash
lvx service add image-name-or-id --name my-api --instance-type g5.xlarge
```

You can [add an endpoint](06-endpoints.md) before deploying. When you run `lvx deploy`, LVX Deploy
configures the Auto Scaling group to launch instances from your image, then checks instance and
inference health. Startup can take several minutes.

## Options

### `--instance-type`

Sets the EC2 instance type for the service fleet. Choosing a larger GPU for the image build doesn't
change the service default.

- **Default.** LVX Deploy uses `g5.xlarge` when the region offers it. Otherwise it can select
  another eligible single-GPU instance.
- **Larger models.** Each instance must fit the entire model on its own GPU. Adding instances lets
  you handle more requests, but their GPU memory doesn't combine. Compare
  [GPU memory by instance type](../03-guides/instance-types.md#compare-gpu-memory) and check
  [tested model and GPU combinations](../05-references/tested-deployments.md).
- **After deployment.** To change the image or instance type, deploy a new service,
  [move the endpoint](../03-guides/endpoint-service-cutover.md), and verify traffic before deleting
  the old service.

### `--min-instances` (`-i`) and `--max-instances` (`-I`)

Both flags default to `1`, which keeps one instance running.

| Minimum  | Maximum             | Result                                            |
| -------- | ------------------- | ------------------------------------------------- |
| Positive | Same as minimum     | Fixed capacity, no scaling policy                 |
| Positive | Higher than minimum | Autoscaling within these bounds                   |
| `0`      | `0`                 | All service instances stop                        |
| `0`      | Positive            | Invalid. Autoscaling requires a positive minimum. |

See [Scaling services](10-scaling-services.md) to stop, restart, or resize a fleet.

### `--concurrency-target`

Sets the target for [concurrency-based autoscaling](../03-guides/service-autoscaling.md). The metric
averages admitted, in-flight chat requests per healthy instance over the previous complete minute.

**The default of `1.0` is a starting point.** The best target depends on your model, GPU, runtime,
typical requests, and latency goals. Even on the same GPU, long streams can keep an instance busy
much longer than short answers.

- **Override.** Supply a finite number greater than zero.
- **Cost.** A lower target can launch more instances sooner. A higher target can reduce costs but
  leave less capacity for bursts.
- **Performance.** The target doesn't limit requests or guarantee latency. Test scaling, latency,
  errors, rejections, and cost under
  [representative load](../03-guides/service-autoscaling.md#choose-and-validate-a-target).

### `--usage-logging`

Usage logging is **on by default**. Set `--usage-logging=false` to disable it.

- The `lvx-auth` sidecar records a structured event for each completed inference request. The
  CloudWatch agent sends the events to a dedicated log group.
- Events include status, latency, API key ID when available, and token counts only when the runtime
  reports them.
- Usage logs never include prompts, responses, or credentials.

### `--usage-log-retention`

For new services, LVX Deploy sets the CloudWatch Logs retention period to **7 days** by default.
Choose a different supported period with a flag such as `--usage-log-retention 30` for 30 days.

See [Usage logging](../03-guides/inference-usage-logging.md) for retention values and CloudWatch
queries. The [usage log reference](../05-references/inference-usage-log-reference.md#event-fields)
explains each field and when older images require a rebuild.
