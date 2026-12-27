# 08. Plan and deploy

Use `lvx plan` to preview changes from the project directory. Check the proposed operations,
instance types, and warnings before continuing.

```bash
lvx plan
```

**Deployment can create billable AWS resources.** Run `lvx deploy` and confirm the operations to
provision networking and storage, build images, launch services, or update endpoints and keys.

```bash
lvx deploy
```

For automation, `lvx deploy --yes` accepts the plan confirmation. Validation and checks for
conflicting work still apply.

## What `lvx plan` checks

| Check                  | When it runs                                                                                               |
| ---------------------- | ---------------------------------------------------------------------------------------------------------- |
| Local changes          | Always, even without AWS credentials                                                                       |
| Regional EC2 offerings | When the CLI can query EC2, including before bootstrap                                                     |
| Account vCPU quota     | After bootstrap, when the deploy role can read quotas and EC2 usage and the plan requires a capacity check |

### Local changes

The CLI compares `lvx-plan.yaml` with the last recorded `lvx-state.yaml` and lists the
[operations in deployment order](../05-references/plan-deploy-operation-order.md).

### Regional EC2 offerings

If the region doesn't offer an unchecked `g5.xlarge` default, the CLI can select an eligible
substitute and **save it to `lvx-plan.yaml`**. Review any
[instance type changes](../03-guides/instance-types.md#plan-and-deploy-reconcile). Regional
availability doesn't guarantee capacity at launch.

### Account vCPU quota

The CLI checks capacity for image builds, staging workers, new services, and increases to a
service's maximum instance count. Changes limited to endpoints or keys skip this check.

For each affected On-Demand quota family, the estimate includes pending and running instances across
the account in that region.

For example, other workloads use 4 G-family vCPUs throughout this deployment.

| Phase                                  | Existing usage | Additional usage  | Total   |
| -------------------------------------- | -------------- | ----------------- | ------- |
| Image build                            | 4              | 4 for the worker  | 8 vCPUs |
| Service startup after the worker exits | 4              | 4 for the service | 8 vCPUs |

The estimated peak is **8 vCPUs** because the worker and service run at different times.

- **Quota shortfall.** The preview succeeds with a warning. Deployment stops on a known shortfall.
  Check [AWS vCPU limits](../03-guides/aws-vcpu-limits.md) before retrying.
- **Check unavailable.** The preview explains why. Run `lvx preflight` to inspect capacity and
  permissions before deploying.

## Progress and recovery

**AWS work can continue and incur charges after you leave the CLI.**

- **Detach from a live watch.** Press **Enter** when prompted. **Ctrl+C** can also detach during a
  watch. Outside a watch, **Ctrl+C** interrupts the current CLI operation.
- **Resume.** Run `lvx deploy` again to check AWS and continue from saved progress.
- **Control service startup in automation.** A non-interactive session can detach automatically.
  Choose `--wait-services` to wait for health checks or `--no-wait-services` to detach.
- **Resolve a blocked deployment.** Wait for conflicting work to finish or cancel the relevant job.
  See [Detach and resume deploy](../03-guides/deploy-resume.md#while-work-is-in-flight).
- **Resolve a DNS wait.** If an endpoint shows `WAITING`,
  [add the requested DNS record](06-endpoints.md#resolve-a-waiting-status) and rerun `lvx deploy`.

### Inspect or cancel a build

Run `lvx staging` to check build and staging jobs. If an image fails, run `lvx staging -v` for
captured diagnostics and follow the CloudWatch link for that attempt. See
[Image build recovery](../03-guides/image-build-recovery.md) to review suggestions and check whether
you can retry in place.

Choose the command for the job you want to stop.

| Job           | Command                                       |
| ------------- | --------------------------------------------- |
| Image build   | `lvx staging cancel --image image-name-or-id` |
| Model staging | `lvx staging cancel --model model-name-or-id` |

Cancellation leaves the image or model in the plan. A later deploy can usually retry it. If the
build already registered an AMI, delete the failed image and deploy its cleanup before creating a
replacement.

See [CLI output reference](../05-references/cli-output.md) for examples of plan and deploy output.
