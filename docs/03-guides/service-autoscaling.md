# Service autoscaling

Each service runs in an EC2 Auto Scaling group (ASG). By default, it runs one instance. To enable
concurrency-based autoscaling, set a positive minimum and a higher maximum.

**The default concurrency target of `1.0` is a starting point.** It means an average of one
admitted, in-flight chat request per healthy instance.
[Test the target](#choose-and-validate-a-target) with your own traffic before relying on it in
production.

| Minimum | Maximum          | Behavior                                                            |
| ------- | ---------------- | ------------------------------------------------------------------- |
| `1`     | `1`              | Fixed at one instance (default)                                     |
| `1`     | `3`              | Scales between one and three instances                              |
| `0`     | `0`              | Stops all service instances                                         |
| `0`     | Greater than `0` | Invalid. The metric requires a healthy instance to trigger scaling. |

## Autoscaling requires workload-specific tuning

No single concurrency target works best for every workload. Each active chat request counts as one,
even though requests can put very different demands on a GPU. A short answer might finish in
seconds. A long streaming response can keep the same GPU busy for minutes. Even on the same model
and GPU, the right target depends on how long users can wait and what you want to spend.

| Workload                                | What to check                                                                      |
| --------------------------------------- | ---------------------------------------------------------------------------------- |
| Short support chats                     | Can one instance answer several requests at once while keeping response times low? |
| Long-form generation                    | Do long streams delay new requests as they overlap?                                |
| Interactive coding assistant            | How long do users wait for the first visible text when several people ask at once? |
| Background summarization                | Can you process more documents per GPU hour and still meet the batch deadline?     |
| Large model with little free GPU memory | Do longer prompts and overlapping requests cause delays or rejections?             |

For example, an interactive assistant and a background job might use the same model. The assistant
may benefit from adding capacity earlier, while the background job can tolerate a longer wait to
keep fewer instances running.

## Validation and limitations

[AWS tests](../../test/qualification/results/feature-coverage.md#operational-findings) observed
scale-out and scale-in on T4 and A10G GPUs. The T4 test used a target of `0.5`. The A10G test used
the default of `1.0` with one small model and limited workloads. These tests didn't establish an
optimal target for either GPU.

**A later test recorded an endpoint outage during instance replacement.** Maintainer review of
autoscaling is pending. Before relying on autoscaling in production, check that your service can
handle traffic while instances start or are replaced.

## Configure autoscaling

Additional instances, CloudWatch custom metrics, and S3 requests incur charges.

Allow an existing service to scale up to three instances.

```bash
lvx service edit my-api-name-or-id --min-instances 1 --max-instances 3
lvx plan
lvx deploy
```

You can use the same flags with `lvx service add`.

- `--min-instances` sets the capacity to keep running while new instances start.
- `--max-instances` caps the fleet size. Check your regional GPU quota and budget.
- `--concurrency-target` sets the target average number of admitted, in-flight chat requests per
  healthy instance. The default is `1.0`. To override it, use a value such as
  `--concurrency-target 2.5` after [testing your workload](#choose-and-validate-a-target).

## How the signal works

The `lvx-auth` sidecar on each instance counts each admitted chat request for as long as it remains
active. Amazon EC2 Auto Scaling compares the fleet metric with the target and adjusts the ASG's
desired capacity within your bounds. Autoscaling continues in your AWS account after the CLI exits.

Find the metric in CloudWatch using these values.

- **Namespace** `LVXDeploy/Service`
- **Metric** `ChatRequestsInFlightPerHealthyTargetMean`
- **Dimensions** `ProjectId` and `ServiceId`

The metric is a time-weighted average per healthy instance over the last complete minute.

- **Streaming requests** count for as long as they remain active.
- **Requests rejected before admission** to the upstream proxy never count. Low concurrency can
  coincide with errors, rate limits, or overload.
- **An idle fleet** can report zero. Missing or stale observations leave a gap in the metric so AWS
  doesn't act on a partial fleet average.

The target is an average. It doesn't cap requests per instance or guarantee latency. Bursts can
exceed the target while AWS evaluates the metric or launches capacity.

See the AWS requirements for
[custom target-tracking metrics](https://docs.aws.amazon.com/autoscaling/ec2/APIReference/API_CustomizedMetricSpecification.html).

## Choose and validate a target

For the same sustained traffic, a lower `--concurrency-target` asks AWS to spread the work across
more instances within your capacity bounds.

| Lower target                | Higher target                               |
| --------------------------- | ------------------------------------------- |
| Can add instances sooner    | Can wait longer before adding instances     |
| Leaves more room for bursts | Can use more of each GPU's capacity         |
| May reduce latency          | May increase latency or overload rejections |
| May increase AWS costs      | May reduce AWS costs                        |

Decide how long users can wait, how many requests must succeed, and what you can spend. Then compare
targets using the same mix of requests.

1. **Measure a fixed fleet.** Start with healthy instances and equal capacity bounds. Reproduce
   typical prompt and output lengths, streaming patterns, and traffic bursts.
2. **Find the workload's limit.** Compare concurrency with latency, throughput, HTTP errors,
   rate-limit events, and overload rejections. Identify when performance becomes unacceptable.
3. **Test a target below that limit.** Enable autoscaling and sustain the load. Check that adding a
   healthy instance reduces concurrency per instance and that scaling in leaves enough capacity.
4. **Test bursts separately.** AWS may require several one-minute reporting periods to decide to
   scale out. GPU instances can take many more minutes to start and pass health checks. Size the
   minimum to handle demand during that delay.

For streaming chat, compare
[time to first visible content](inference-usage-logging.md#first-visible-content) across targets.
The sidecar measures when the first answer text passes through it. Network and client delays can add
to the time users wait. Compare cost and performance over a long enough test to account for uneven
request sizes and slow startup.

**Retest whenever you change the model, GPU, runtime, or typical traffic.**

## Fixed and zero capacity

Set equal minimum and maximum counts with `lvx service edit`, then deploy. LVX Deploy removes the
scaling policy and saves your configured target for the next time you enable autoscaling.

- **Equal positive counts** keep the fleet at a fixed size.
- **Both counts at zero** stop the instances. The endpoint cannot serve requests until you restore
  positive capacity, deploy, and wait for healthy instances.

See [Scaling services](../02-deployment/10-scaling-services.md) for stop and restart commands.

## Validate and troubleshoot

Generate representative requests and check the service target group first. Without healthy targets,
the service cannot handle requests.

- **Missing metric data.** Verify the CloudWatch namespace, metric, and dimensions above. Check the
  sidecar logs for errors. Missing data cannot drive scaling decisions.
- **Alarm state looks stale.** Check the timestamps of the latest data points. CloudWatch alarms can
  retain their previous state during a gap.
- **Capacity stays flat under load.** Inspect the ASG target-tracking policy and its alarms. Check
  whether the fleet has reached `--max-instances`.
- **Instances fail to launch or become healthy.** Review ASG activities, GPU quota, regional
  capacity, startup logs, and target health. Raising the maximum alone cannot ensure capacity.

See [Usage logging](inference-usage-logging.md) for request-level data and
[AWS vCPU limits](aws-vcpu-limits.md) for capacity planning.
