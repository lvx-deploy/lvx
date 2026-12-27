# 10. Scaling services

Use `lvx service edit` to change how many instances run your service.

| Goal                       | Minimum  | Maximum             |
| -------------------------- | -------- | ------------------- |
| Stop the service instances | `0`      | `0`                 |
| Run a fixed fleet          | Positive | Same as minimum     |
| Enable autoscaling         | Positive | Higher than minimum |

## Scaling down

**The endpoint cannot serve requests while the service has no healthy instances.** Other services
can keep running.

To stop this service's GPU instances, set both bounds to zero and deploy.

```bash
lvx service edit my-api-name-or-id --min-instances 0 --max-instances 0
lvx plan
lvx deploy
```

- Keep the model, image, service, endpoint, and keys to restart without staging or building again.
- Storage, images, logs, and other retained resources can still incur charges.

### Optionally disable the network edge

The load balancer and NAT gateways can incur charges even when all instances are stopped.
[Removing the edge](../03-guides/network-foundation-and-edge.md#disable-and-restore-the-edge)
retains the network foundation.

**First deploy zero capacity for every service.** Edge deletion stays blocked until all services
reach zero. Once that deployment finishes, remove the edge in a separate deployment.

```bash
lvx network edge delete
lvx plan
lvx deploy
```

## Scaling up

### Restore the edge if you removed it

Skip this step if the edge is still running. Otherwise, recreate it and wait for deployment to
finish before restoring service capacity.

```bash
lvx network edge add
lvx plan
lvx deploy
```

LVX Deploy reconnects existing endpoints to the new load balancer. **Its DNS name changes.**

- **Default HTTP URL.** Update clients to use the new load balancer hostname.
- **Custom hostname.** Update the DNS record to point to the new load balancer. You may have to
  [repeat DNS validation](06-endpoints.md#resolve-a-waiting-status).

### Restore or resize the fleet

Check your [regional GPU quota](../03-guides/aws-vcpu-limits.md) and budget first. **Additional
instances increase costs.** This example starts with a minimum of one instance and allows up to
three. You can also use it to resize a running service.

```bash
lvx service edit my-api-name-or-id --min-instances 1 --max-instances 3
lvx plan
lvx deploy
```

Wait for startup and health checks to finish before sending traffic.

## How autoscaling works

The Auto Scaling group launches instances from the service image. The Application Load Balancer
(ALB) sends requests to healthy instances. The second instance below illustrates how the fleet can
grow within your bounds.

```mermaid
flowchart LR
    Client --> ALB[Application Load Balancer]
    ALB --> TG[Service target group]
    subgraph ASG[Service Auto Scaling group: min to max instances]
        I1[Instance: lvx-auth and vLLM]
        I2[Additional instances as capacity changes]
    end
    TG --> I1
    TG --> I2
    AMI[Launch AMI] --> ASG
    I1 -. concurrency metric .-> Policy
    Policy -. intended capacity adjustment .-> ASG
```

- **Equal bounds** disable the scaling policy.
- **Concurrency-based autoscaling** requires a positive minimum and a higher maximum. AWS uses a
  target-tracking policy to adjust capacity.
- **`--concurrency-target`** defaults to an average of `1.0` admitted, in-flight chat request per
  healthy instance. **Treat this as a starting point.** Verify that the policy receives data and
  [test scaling under typical load and bursts](../03-guides/service-autoscaling.md#choose-and-validate-a-target).
  Retest when your model, GPU, runtime, or traffic mix changes.

To change the image or instance type while keeping the URL and keys, follow
[Endpoint service cutover](../03-guides/endpoint-service-cutover.md). For permanent removal, see
[Project teardown](12-project-teardown.md).
