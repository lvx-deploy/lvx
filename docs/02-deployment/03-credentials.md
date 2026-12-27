# 03. Credentials

Use `lvx credentials add` to configure access to runtime images and models.

| Provider     | When it's required                                         | Token variable       |
| ------------ | ---------------------------------------------------------- | -------------------- |
| Docker Hub   | Image builds through the ECR cache, even for public images | `DOCKER_HUB_TOKEN`   |
| Hugging Face | Downloads from private or gated model repositories         | `HUGGING_FACE_TOKEN` |

**Keep tokens out of source control, shell history, and logs.** The examples use hidden input in
Bash or Zsh. Enter each token at the prompt and press **Enter**.

## Add Docker Hub credentials

Create a Docker Hub personal access token, then run this line.

```bash
printf 'Docker Hub token: ' && read -rs DOCKER_HUB_TOKEN && printf '\n'
```

```bash
export DOCKER_HUB_TOKEN
lvx credentials add dockerhub --username my-dockerhub-username
```

## Add Hugging Face credentials for private or gated models

Skip this step for public models that allow anonymous downloads. For a private or gated model, use a
token with access to the repository.

```bash
printf 'Hugging Face token: ' && read -rs HUGGING_FACE_TOKEN && printf '\n'
```

Enable Hugging Face access in the plan.

```bash
export HUGGING_FACE_TOKEN
lvx credentials add huggingface
```

[Candidate tests](../05-references/tested-deployments.md) exercised gated model access. Release
approval for private and gated delivery is still pending.

## Deploy the credentials

Keep the token variables available in the same shell through deployment. Review all pending changes
before confirming.

```bash
lvx plan
lvx deploy
```

- `lvx-plan.yaml` stores configuration such as your Docker Hub username. It never contains tokens.
- `lvx deploy` reads the tokens from the environment and stores them in AWS Secrets Manager.
- To replace an existing token,
  [plan a credential refresh](../03-guides/project-credentials.md#deploy-behavior). Changing the
  environment variable alone won't update the stored secret.

Next, [add a model or image](04-models-and-images.md).
