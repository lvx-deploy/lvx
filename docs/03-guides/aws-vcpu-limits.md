# AWS vCPU limits

Check how many **On-Demand vCPUs** your AWS account can use in the project region. Include other
workloads that run at the same time. Spot quotas are separate.

## Quotas LVX Deploy uses

| Work                                                          | EC2 On-Demand quota                  |
| ------------------------------------------------------------- | ------------------------------------ |
| GPU image-build workers and services using G-family instances | Running On-Demand G and VT instances |
| Optional CPU model-staging workers                            | Running On-Demand Standard instances |

- The image's `--instance-type` selects the temporary build worker.
- The service's `--instance-type` selects the fleet hardware. Compare
  [instance types](instance-types.md) for both roles.
- [Separate model staging](staging-and-image-build.md) uses a CPU worker. The preferred types
  require 16 Standard vCPUs. Alternatives require 8–16.

**Quota doesn't reserve capacity.** Check [hardware compatibility](supported-inference.md) and
availability in your region and Availability Zone.

## Estimate your vCPU requirements

1. Group instances by quota family. Count vCPUs for each instance that can run concurrently,
   including other projects.
2. Estimate the peak for each phase. Include simultaneous builds and the maximum instance count for
   services that can scale out.
3. Compare the highest total in each family with its applied quota.

### Example with G-family instances

A `g5.xlarge` uses 4 vCPUs and a `g5.2xlarge` uses 8. These examples assume no other G-family usage.

| What runs                                                            | Peak G and VT vCPUs |
| -------------------------------------------------------------------- | ------------------- |
| A `g5.xlarge` build worker exits before a `g5.xlarge` service starts | 4                   |
| A `g5.xlarge` build worker runs alongside a `g5.2xlarge` service     | 12                  |
| A service scales out to two `g5.2xlarge` instances                   | 16                  |

[Scaling to zero](../02-deployment/10-scaling-services.md#scaling-down) frees the service's vCPUs
once the change takes effect.

## Check before deploy

After bootstrap, LVX Deploy compares estimated peak demand with the regional quota when it can read
the required AWS data.

| Command         | Known shortfall                                              | Check unavailable                                                |
| --------------- | ------------------------------------------------------------ | ---------------------------------------------------------------- |
| `lvx plan`      | Warns and completes the preview.                             | Explains why the check couldn't run.                             |
| `lvx preflight` | Reports an EC2 capacity failure.                             | Reports a warning.                                               |
| `lvx deploy`    | Stops before confirmation, even with `--yes` or `--dry-run`. | Continues past the quota check. AWS may still reject the launch. |

Review the reported headroom before deploying. You must request any increase yourself.

## Request an increase

1. Open the
   [EC2 Service Quotas console](https://console.aws.amazon.com/servicequotas/home/services/ec2/quotas)
   and select the project region. LVX Deploy output can also provide a link to the relevant quota.
2. Find the matching **Running On-Demand** quota and check its applied value. Choose **G and VT**
   for G-family GPU instances or **Standard** for the CPU staging worker.
3. Request the **new total** required for the expected peak, including other usage. AWS replaces the
   current quota with that value.
4. Wait for AWS to approve and apply the increase, then run `lvx deploy` again.

For more detail, see AWS's
[On-Demand instance quota documentation](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-on-demand-instances.html#ec2-on-demand-instances-limits)
and
[quota increase instructions](https://repost.aws/knowledge-center/ec2-on-demand-instance-vcpu-increase).
