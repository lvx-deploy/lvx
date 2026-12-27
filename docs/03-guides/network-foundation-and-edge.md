# Networking: foundation and edge

Each project has one AWS network. Keep the foundation for builds and add the edge to serve public
requests. You can remove the edge while keeping the foundation and images for later.

## What each layer provides

| Layer      | Resources                                                                                                                | Used by                                                    |
| ---------- | ------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------- |
| Foundation | VPC, public and private subnets, internet gateway, public routes, and baseline security groups                           | Staging workers, image builders, and services              |
| Edge       | Internet-facing Application Load Balancer (ALB), edge security group, NAT gateways, private routes, and optional AWS WAF | Public endpoints and outbound traffic from private subnets |

The diagram groups subnets across Availability Zones. The ALB uses public subnets in distinct zones.
Security groups restrict inbound service traffic to the load balancer.

```mermaid
flowchart LR
    Client[API client] --> ALB
    Internet[Internet and AWS public endpoints]
    subgraph VPC[Foundation: project VPC]
        IGW[Internet gateway]
        subgraph Public[Public subnets]
            ALB[Edge: application load balancer]
            NAT[Edge: NAT gateway]
            Worker[Temporary staging and image-build workers]
        end
        subgraph Private[Private subnets]
            Service[Service instances: lvx-auth and vLLM]
        end
    end
    WAF[Optional edge WAF] -. protects .-> ALB
    ALB -->|Endpoint routing| Service
    Service -->|Outbound| NAT
    NAT --> IGW
    Worker -->|Outbound| IGW
    IGW --> Internet
```

## Request and outbound paths

### Inbound inference requests

1. Optional [AWS WAF](aws-waf-edge.md) filters requests at the ALB.
2. The [endpoint's listener rule](../02-deployment/06-endpoints.md) selects a target group. The ALB
   forwards the request to port `8080` on a healthy instance.
3. The `lvx-auth` sidecar checks [API keys](keys-and-auth.md) and
   [request limits](abuse-protection.md) independently of WAF. It forwards accepted requests to vLLM
   on `127.0.0.1:8000`.

### Outbound connections

- **Temporary workers** use public subnets to reach external model and runtime sources.
- **Service instances** normally run in private subnets. Their outbound traffic goes through NAT.
  NAT doesn't expose them to incoming API requests.

## Create and configure the network

1. [Initialize the project](../02-deployment/01-project-init.md). The local plan defaults to VPC
   CIDR `10.77.0.0/16` and two Availability Zones.
2. Choose a non-overlapping CIDR and zone count before deployment. Run
   `lvx network foundation edit --help` for flags. **After deployment, the CIDR is fixed and the
   zone count can only increase.**
3. [Bootstrap the project](../02-deployment/02-project-cloud-bootstrap.md) and plan your models or
   images. Deployment creates the foundation before starting any workers.
4. Add the edge before serving an endpoint. You can plan the service, endpoint, and key in the same
   deployment as shown in the [quick start](../01-getting-started/03-quick-start.md).

   ```bash
   lvx network edge add
   lvx plan
   lvx deploy
   ```

If another deployment is running, [resume it](deploy-resume.md) before applying unrelated changes.

### NAT topology

| `--nat-mode`       | Routing                            | Tradeoff                                           |
| ------------------ | ---------------------------------- | -------------------------------------------------- |
| `single` (default) | Private subnets share one gateway. | One billable gateway and a dependency on one zone. |
| `per_az`           | Each zone uses a local gateway.    | Better zone isolation with more billable gateways. |

Set the mode on `lvx network edge add` or switch a running edge with `lvx network edge edit`.

**Changing modes can interrupt outbound connections and change public egress IPs.**

- **From `single` to `per_az`.** LVX Deploy keeps the original gateway and adds one in each
  remaining zone. Connections can drop and the IP changes for subnets that switch gateways.
- **From `per_az` to `single`.** LVX Deploy removes the gateways and private route tables and
  releases the Elastic IPs before creating the shared setup. Expect an outbound interruption across
  all private subnets and a new egress IP.

Healthy instances can continue serving requests over the VPC. Auth refreshes and startup can be
delayed while S3 or Secrets Manager is unreachable.

To switch to one gateway per zone, review the change to `network.edge.egress.nat.mode` and the
edge's `on_deploy: UPDATE` in `lvx-plan.yaml` before confirming.

```bash
lvx network edge edit --nat-mode per_az
lvx plan
lvx deploy
```

### Optional WAF

With the edge enabled, run `lvx network edge waf enable`, review the plan, and deploy to attach a
regional web ACL. You can also manage an ACL independently. See [AWS WAF](aws-waf-edge.md) for rule
choices, ownership, and costs.

## Disable and restore the edge

**Endpoints require the edge and healthy instances to serve requests.** Edge deletion removes the
load balancer and NAT resources. It retains the foundation, images, services, endpoints, and keys.

1. Set the minimum and maximum instance counts to zero for **every service**.
2. Deploy those changes and wait until all services reach zero. Edge deletion stays blocked until
   then.
3. Plan and deploy edge deletion separately.

```bash
lvx network edge delete
lvx plan
lvx deploy
```

- **Cancel a pending deletion** with `lvx network edge restore` before deploying it.
- **Restore a deleted edge** by adding and deploying it first, then
  [restoring service capacity](../02-deployment/10-scaling-services.md#scaling-up).
- **Update clients and DNS.** The recreated ALB has a new DNS name. Update clients using the ALB
  hostname or change the custom hostname's DNS record. Repeat validation if prompted.

Deleting the foundation is a separate operation that removes the VPC and related resources. Deployed
services can block it. Follow [Project teardown](../02-deployment/12-project-teardown.md) for full
cleanup.

## Costs

- **Idle edge.** The ALB and NAT gateways can incur charges even at zero service capacity.
- **Traffic.** NAT adds data-processing charges. WAF adds ACL, rule, and request charges.
- **After edge deletion.** Images, storage, and logs can still incur charges. Review regional
  pricing before choosing an idle or teardown strategy.
