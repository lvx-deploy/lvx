# Command reference

Use `--help` at any level to see the commands, flags, and defaults in your installed version.

```bash
lvx --help
lvx service --help
lvx service add --help
```

For a first deployment, follow the [quick start](../01-getting-started/03-quick-start.md). For
shortcuts to scaling, recovery, and cleanup, jump to [Common tasks](#common-tasks).

## Set up a project

| Command                  | What it does                                                                                                                                        |
| ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `lvx project init`       | [Create project files](../02-deployment/01-project-init.md) in the current directory.                                                               |
| `lvx project edit`       | Change [project settings](../03-guides/aws-access-and-team-setup.md), including the AWS profile.                                                    |
| `lvx project bootstrap`  | [Set up AWS access](../02-deployment/02-project-cloud-bootstrap.md) for deployment.                                                                 |
| `lvx preflight`          | Check AWS credentials, permissions, and [vCPU quotas](../03-guides/aws-vcpu-limits.md#check-before-deploy). Use `--strict` to fail on warnings.     |
| `lvx network foundation` | Configure the [VPC, subnets, and routing](../03-guides/network-foundation-and-edge.md).                                                             |
| `lvx network edge`       | Configure the [load balancer](../03-guides/network-foundation-and-edge.md). Use `lvx network edge waf` for [AWS WAF](../03-guides/aws-waf-edge.md). |
| `lvx credentials`        | Manage [Docker Hub and Hugging Face credentials](../03-guides/project-credentials.md). Use `lvx credentials refresh` to plan a token refresh.       |

## Define components

Choose a component, then a [verb](#component-verbs) such as `add` or `edit`.

| Command group  | What you configure                                                                                           |
| -------------- | ------------------------------------------------------------------------------------------------------------ |
| `lvx model`    | A reusable [model source](../02-deployment/04-models-and-images.md) with optional staging                    |
| `lvx image`    | A [launch image](../02-deployment/04-models-and-images.md) with a model, runtime, and temporary build worker |
| `lvx service`  | A [fleet of GPU instances](../02-deployment/05-services.md) running an image                                 |
| `lvx endpoint` | An [HTTP or HTTPS route](../02-deployment/06-endpoints.md) to a service                                      |
| `lvx key`      | An [API key and rate limit](../03-guides/keys-and-auth.md) for an endpoint                                   |

- **`--instance-type`** selects the temporary build worker on an image and the fleet hardware on a
  service. Check [instance types](../03-guides/instance-types.md) for regional availability and
  sizing.
- **`--runtime`** on an image accepts the recommended default, a specific version, or `vllm@latest`.
  See [supported inference](../03-guides/supported-inference.md) for the tested scope.
- **`--runtime-arg name=value`** or **`--runtime-arg name`** passes a value or switch to the
  runtime. Repeat it for different names on `lvx image add` or `lvx image edit`. Keep secrets out of
  arguments.
- **`--remove-runtime-arg name`** skips a catalog setting on add or removes an override on edit.
  Repeat it for multiple names. See
  [runtime arguments](../02-deployment/04-models-and-images.md#pass-runtime-arguments) for examples,
  reserved settings and validation limits.

## Inspect inference configurations

Run `lvx image diagnose <ref>` from the project directory to
[prepare a troubleshooting prompt](../03-guides/image-build-recovery.md#prepare-a-prompt-for-your-ai-assistant)
from a recorded failure. Use the image ID, name or unique prefix. The command reads local files and
sends nothing. In an interactive terminal, you can choose whether to prefill additional details.

After a successful retry, LVX Deploy can
[remember a fix across projects](../03-guides/image-build-recovery.md#which-changes-get-saved).
These commands work outside a project. Use `lvx ic` as a shortcut for `lvx inference-config`. For
example, `lvx ic show qwen3.5-9b-scheduler` explains the Qwen3.5 9B limit on `g6.2xlarge`. Use
`lvx ic show gemma-4-e4b-l40s` to inspect a hardware suggestion.

| Command                                | What it does                                                                                                                        |
| -------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `lvx inference-config update`          | [Refresh signed Community fixes](../03-guides/image-build-recovery.md#refresh-community-fixes) when the build has an update source. |
| `lvx inference-config list`            | List Community and Local entries with their type and ID.                                                                            |
| `lvx inference-config show <id>`       | Print one model rule or build fix as plain YAML.                                                                                    |
| `lvx inference-config remove <id>`     | Forget one local fix. Existing images keep their settings.                                                                          |
| `lvx inference-config contribute <id>` | Preview a draft for sharing a local fix. Nothing is uploaded.                                                                       |

See [Contribute a fix](../03-guides/image-build-recovery.md#contribute-a-fix) for an example draft
and the steps to submit it on GitHub.

## Deploy and monitor

**Deployment can create billable resources or delete existing ones.** Review the plan before
confirming.

| Command                | What it does                                                                                                              |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `lvx plan`             | Preview changes in [deployment order](plan-deploy-operation-order.md). Add `-v` for journal steps.                        |
| `lvx deploy --dry-run` | [Simulate deployment](cli-output.md#deploy-and-long-watches) without applying changes.                                    |
| `lvx deploy`           | [Apply changes](../02-deployment/08-plan-and-deploy.md) or [resume work in progress](../03-guides/deploy-resume.md).      |
| `lvx staging`          | Reconcile [staging and image build status](../03-guides/staging-and-image-build.md). Add `-v` for failure details.        |
| `lvx staging cancel`   | [Stop a worker](../03-guides/staging-and-image-build.md#cancel-in-progress-work) with `--model <ref>` or `--image <ref>`. |

## Clean up

**Check the project ID before deletion.** Prune and purge can delete AWS resources directly. Project
deletion takes effect in AWS when you deploy.

| Command               | When to use it                                                                                                                                     |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `lvx project audit`   | Find [orphaned resources](../02-deployment/11-audit-and-prune.md) no longer linked to project state.                                               |
| `lvx project prune`   | Review and confirm [orphan deletion](../02-deployment/11-audit-and-prune.md).                                                                      |
| `lvx project delete`  | Plan [project teardown](../02-deployment/12-project-teardown.md). Add `--cascade` to include components.                                           |
| `lvx project restore` | [Undo a pending project deletion](../02-deployment/12-project-teardown.md#restore-or-resume-a-deletion).                                           |
| `lvx aws purge`       | [Retire a deployment with lost or unreliable files](../03-guides/aws-purge.md). Specify account, region, and project ID. Preview with `--dry-run`. |

## CLI maintenance

| Command          | What it does                                                                                                                                                           |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `lvx version`    | Show the CLI version, commit, build time, and platform.                                                                                                                |
| `lvx update`     | Show the installed version and [source upgrade instructions](../04-advanced/build-from-source.md#upgrade-or-remove-the-cli). It doesn't check for or install releases. |
| `lvx completion` | Generate shell completions for Bash, Fish, PowerShell, or Zsh.                                                                                                         |

[`lvx-auth`](../04-advanced/lvx-auth-sidecar.md) runs as a separate binary on each service instance.

## Component verbs

Models, images, services, endpoints, and keys share `add`, `edit`, `delete`, and `restore`. Only
keys support `rotate`.

| Example               | Effect                                                                                 |
| --------------------- | -------------------------------------------------------------------------------------- |
| `lvx service add`     | Add a service to the plan.                                                             |
| `lvx service edit`    | Change a service's planned settings.                                                   |
| `lvx service delete`  | Request removal on deploy. Undeployed entries can disappear from the plan immediately. |
| `lvx service restore` | Undo a pending deletion. It can't recreate a deleted cloud resource.                   |
| `lvx key rotate`      | Request a new token for the next deploy.                                               |

**Removing a component from YAML never requests deletion.** Use the component's `delete` command,
review `lvx plan`, then deploy. See [Core concepts](../03-guides/core-concepts.md).

## Common tasks

| Goal                                 | Where to start                                                                                                                 |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------ |
| Deploy a first API                   | Follow the [quick start](../01-getting-started/03-quick-start.md).                                                             |
| Find tested models and GPUs          | Compare [recorded AWS deployments](tested-deployments.md).                                                                     |
| Configure team access                | Follow [AWS access and team setup](../03-guides/aws-access-and-team-setup.md) for initialization and bootstrap.                |
| Stop idle GPU instances              | [Set both capacity bounds to zero](../02-deployment/10-scaling-services.md#scaling-down) with `lvx service edit`, then deploy. |
| Keep a URL while switching services  | [Change the target service](../03-guides/endpoint-service-cutover.md) with `lvx endpoint edit` and `--service`, then deploy.   |
| Find and remove orphans              | [Audit and review](../02-deployment/11-audit-and-prune.md) before running `lvx project prune`.                                 |
| Retire a project without local files | [Preview the purge](../03-guides/aws-purge.md#preview-the-resources) with `--dry-run` before confirming permanent deletion.    |
| Resume a detached deploy             | [Run `lvx deploy` again](../03-guides/deploy-resume.md) to check progress and resume.                                          |
