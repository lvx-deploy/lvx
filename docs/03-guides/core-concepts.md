# Core concepts in LVX Deploy

You can use the same deployment pipeline to launch your first model, add capacity, or switch to a
new model behind an existing endpoint.

## How the CLI and deployment engine work together

Use the `lvx` CLI to configure your project, preview changes, and start a deployment. The deployment
engine determines what needs to change, applies changes to AWS in dependency order, and records
progress.

For example, `lvx service add` specifies which image a service uses. When you run `lvx deploy`, the
engine waits for the image build to finish before configuring the service's EC2 Auto Scaling group.
The group uses that image whenever it launches an instance, even after the CLI exits.

## Project files

The CLI reads two files from your project directory.

| File             | What it records                                                            |
| ---------------- | -------------------------------------------------------------------------- |
| `lvx-plan.yaml`  | Desired components, settings, names, and changes to apply                  |
| `lvx-state.yaml` | Observed AWS resource IDs, status, deployment journal, and worker progress |

LVX Deploy combines these files in memory when a command runs.

## Architecture at a glance

- **Build path.** A temporary worker prepares a launch image in your AWS account.
- **Request path.** An Application Load Balancer (ALB) routes requests to instances launched from
  that image. Optional [AWS WAF](aws-waf-edge.md) filters requests at the ALB.

```mermaid
flowchart LR
    Model[Model source] --> Build
    Runtime[vLLM runtime] --> Build
    subgraph AWS[Your AWS account]
        Build[Image build worker] --> AMI[Launch AMI]
        AMI -. launch image .-> ASG[EC2 Auto Scaling group]
        ASG -. launches instances running .-> Auth
        WAF[Optional WAF] --> ALB[Application Load Balancer]
        ALB --> Auth[lvx-auth on each instance]
        Auth --> Inference[vLLM on each instance]
    end
    Client --> WAF
```

Without WAF, clients reach the ALB directly. See
[Staging and image build](staging-and-image-build.md) and [Abuse protection](abuse-protection.md)
for details.

## Plan vs state in practice

1. Change the plan with component commands such as `lvx service add`.
2. Run `lvx plan` to review differences and the
   [order of operations](../05-references/plan-deploy-operation-order.md).
3. Run `lvx deploy` to apply the changes and record progress in state.

If deployment stops partway through, keep both files. Run [`lvx deploy` again](deploy-resume.md) to
check AWS and continue from saved progress.

## `on_deploy` intent

Component commands set `on_deploy` in the plan when you request a change.

| Value    | Meaning                           |
| -------- | --------------------------------- |
| `CREATE` | Added or marked for first deploy  |
| `UPDATE` | Edited since last deploy          |
| `DELETE` | Marked for removal on next deploy |

Successful operations clear the corresponding intent. State can still show work that requires a
retry even without a new marker.

**Removing a component from YAML never requests deletion.** Use the component's `delete` command or
[plan a cascade teardown](../02-deployment/12-project-teardown.md).

## Component model (what you configure)

The main dependency chain is **image → service → endpoint → key**. Add the network edge before
serving traffic. The [quick start](../01-getting-started/03-quick-start.md) plans them together.

```text
Project (AWS account and region)
  ├── Network foundation and edge
  ├── Credentials for Docker Hub and, when required, Hugging Face
  ├── Model (optional separate staging)
  ├── Image (model and runtime packaged in a launch AMI)
  ├── Service (fleet running one image)
  ├── Endpoint (public URL routing to a service)
  └── Key (access to one endpoint)
```

If you deploy in stages, wait for in-flight work to finish before adding unrelated changes.

### Model vs image vs service

| Component | What you choose                                                | What deployment does                               |
| --------- | -------------------------------------------------------------- | -------------------------------------------------- |
| Model     | A reference to a model hosted on Hugging Face                  | Optionally starts a worker to stage weights in S3. |
| Image     | Model revision, vLLM runtime, and build worker `instance_type` | Starts a GPU worker to build a reusable AMI.       |
| Service   | Image ID, fleet `instance_type`, and capacity bounds           | Configures the Auto Scaling group for the fleet.   |

[Supported inference](supported-inference.md) requires a compatible text-generation model hosted on
Hugging Face, vLLM, and one NVIDIA GPU per `x86_64` instance. Choose the
[build and fleet hardware](instance-types.md) separately.

### Network (singleton)

Each project has one network with two layers.

- **Foundation.** `lvx project init` sets defaults for the VPC, subnets, and security groups. Manage
  them with `lvx network foundation`.
- **Edge.** `lvx network edge add` plans the ALB and NAT resources. You can also enable WAF.

```mermaid
flowchart LR
    Client --> ALB
    subgraph Foundation[Network foundation]
        VPC[VPC and subnets]
        SG[Baseline security groups]
    end
    subgraph Edge[Network edge]
        WAF[Optional WAF] -. protects .-> ALB[Application Load Balancer]
        NAT[NAT for outbound connectivity]
    end
    VPC --- ALB
    VPC --- NAT
    VPC --- Workers[Build and staging workers]
    VPC --- Services[Service instances]
    SG --- Workers
    SG --- Services
    ALB --> Services
```

The diagram groups resources by layer. See [Networking](network-foundation-and-edge.md) for subnet
placement, traffic paths, NAT options, and teardown.

## Two layers of “staging”

1. **Project workers** download models and build images when required. Inspect jobs with
   `lvx staging` or [stop a worker](staging-and-image-build.md#cancel-in-progress-work) with
   `lvx staging cancel`.
2. **Service instances** start from the built image. They don't download the model or pull the
   runtime at boot.

The first download, build, and service startup can take time. Detach from the live watch when
prompted and run `lvx deploy` to resume.

## Exposure and auth

- **Endpoint.** The default ALB URL uses unencrypted HTTP. For sensitive traffic, configure
  [HTTPS with a custom hostname](../02-deployment/06-endpoints.md#https-with-a-custom-hostname).
- **Key.** Each [Bearer token](keys-and-auth.md) belongs to one endpoint. AWS Secrets Manager stores
  the token.
- **Sidecar.** [`lvx-auth`](../04-advanced/lvx-auth-sidecar.md) listens on port 8080 and enforces
  authentication and rate limits on each instance.

**Authentication is required by default.** Use `--require-auth=false` only if you accept
[anonymous GPU use](abuse-protection.md).

## When to run which command

| Goal                                                    | Command                                                                               |
| ------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| Verify AWS access after bootstrap or credential changes | `lvx preflight`                                                                       |
| Review planned operations                               | `lvx plan`                                                                            |
| Apply changes or resume work                            | `lvx deploy`. In automation, `--yes` accepts confirmation.                            |
| Inspect model and image jobs                            | `lvx staging`                                                                         |
| Find and remove project orphans                         | [`lvx project audit` and `lvx project prune`](../02-deployment/11-audit-and-prune.md) |
| Retire a deployment with lost local files               | [`lvx aws purge`](aws-purge.md)                                                       |

## Related

- [Quick start](../01-getting-started/03-quick-start.md)
- [Supported inference](supported-inference.md)
- [Command index](../05-references/commands.md)
- [AWS setup](aws-access-and-team-setup.md)
- [CLI output reference](../05-references/cli-output.md)
