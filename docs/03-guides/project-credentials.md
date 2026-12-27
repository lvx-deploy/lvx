# Project credentials (Docker Hub and Hugging Face)

Configure Docker Hub access for image builds, including public runtime images. For private or gated
models, also supply a Hugging Face token with repository access.

**Keep tokens out of Git, logs, and shell history.** Use the
[interactive setup commands](../02-deployment/03-credentials.md) or inject secrets into your CI
environment.

## Commands

| Task                                   | Command                                                                          |
| -------------------------------------- | -------------------------------------------------------------------------------- |
| Add Docker Hub access                  | `lvx credentials add dockerhub --username <user>`                                |
| Enable Hugging Face access             | `lvx credentials add huggingface`                                                |
| Change the Docker Hub username         | `lvx credentials edit dockerhub --username <user>`                               |
| Replace the Docker Hub token only      | `lvx credentials refresh docker_hub`                                             |
| Replace the Hugging Face token         | `lvx credentials refresh huggingface`                                            |
| Plan removal or undo a pending removal | `lvx credentials delete` or `lvx credentials restore` with the credential target |

For Docker Hub, use `dockerhub` with add, edit, delete, and restore. **Refresh uses `docker_hub`**.
For Hugging Face, use `huggingface`. See `lvx credentials --help` for subcommands.

## Environment variables (deploy time)

Set the variable printed by the add command in the shell that runs `lvx deploy`. Check configured
credentials with `lvx preflight`.

| Variable             | Used for                                                                                      |
| -------------------- | --------------------------------------------------------------------------------------------- |
| `DOCKER_HUB_TOKEN`   | Pulling the runtime through the [ECR cache](staging-and-image-build.md#runtime-image-caching) |
| `HUGGING_FACE_TOKEN` | Resolving and downloading private or gated models                                             |

## When credentials are required

- **Public model and public runtime.** The ECR pull-through cache still requires Docker Hub
  credentials.
- **Private or gated model.** Make sure the Hugging Face account has access to that repository.
- **Hugging Face returns `401` on `lvx image add`.** Enable Hugging Face in the plan, export
  `HUGGING_FACE_TOKEN`, and retry the command.

Candidate runs exercised private and gated delivery, including the
[gated Llama test](../05-references/tested-deployments.md#tested-configurations). Release approval
remains pending. Those runs didn't qualify the entire credential lifecycle. See
[Supported inference](supported-inference.md).

## Deploy behavior

| Location            | Contents                                                          |
| ------------------- | ----------------------------------------------------------------- |
| `lvx-plan.yaml`     | Usernames and configuration flags                                 |
| `lvx-state.yaml`    | Secret references under `provider.aws.secrets.*`                  |
| AWS Secrets Manager | The actual tokens, retrieved by staging and image workers at boot |

Deployment reads a new token from the environment only when that credential's `on_deploy` is
`CREATE` or `UPDATE`.

### Replace an existing token

1. Run `lvx credentials refresh docker_hub` or `lvx credentials refresh huggingface`. Refresh keeps
   the Docker Hub username unchanged.
2. Export the replacement token using the matching variable above.
3. Run `lvx plan`, review all changes, then run `lvx deploy`.

Deploy rewrites the secret before image builds. For Docker Hub, it also updates the ECR pull-through
rule so ECR reloads the token.

### Remove access

Plan removal with `lvx credentials delete` and deploy the change. Removing a line from the plan
doesn't revoke the stored secret. See
[Deployment order](../05-references/plan-deploy-operation-order.md).

## Related

- [Quick start](../01-getting-started/03-quick-start.md)
- [Model staging and image builds](staging-and-image-build.md)
- [Command reference](../05-references/commands.md)
- [AWS access and team setup](aws-access-and-team-setup.md)
