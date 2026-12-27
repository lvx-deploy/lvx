# 03. Quick start

Deploy `Qwen/Qwen2.5-0.5B-Instruct` as an authenticated API in your AWS account, send a chat
request, then remove the deployment.

- **Cost.** AWS charges for the GPU build worker, service instances, and networking.
  [Clean up](#5-clean-up) when you finish.
- **Time.** Building the image and starting the service can take tens of minutes.
- **Security.** This walkthrough creates a public HTTP endpoint. Use it only for a non-sensitive
  test. HTTP exposes the API key and request in transit.

## Prerequisites

- [Set up AWS](01-aws-setup.md) and confirm that your region has enough GPU quota.
- [Install the CLI](02-install-lvx-deploy-cli.md). Keep `lvx` on your `PATH`.
- Have your Docker Hub username and personal access token ready. The runtime image build requires
  [Docker Hub credentials](../03-guides/project-credentials.md) even for public images.

## 1. Set up the project

### Initialize the local plan

If you installed with Homebrew or downloaded a release, start in any writable directory. With a
development build, start at the root of the LVX Deploy checkout and keep Go on your `PATH` so the
CLI can build `lvx-auth`. The checkout ignores the `.lvx-deploy/` directory used below.

```bash
mkdir -p .lvx-deploy/my-lvx-project
cd .lvx-deploy/my-lvx-project
lvx project init --name my-project --region my-aws-region --aws-profile my-aws-profile
```

Run the remaining commands from this project directory.

### Connect the project to AWS

Sign in with the same profile. Bootstrap binds the project to your AWS account and creates the
[roles and runtime cache template](../02-deployment/02-project-cloud-bootstrap.md).

```bash
aws sso login --profile my-aws-profile
lvx project bootstrap
```

### Configure Docker Hub credentials

Keep your token out of shell history and logs. In Bash or Zsh, run this line, paste your Docker Hub
token at the prompt, and press **Enter**. The terminal hides your input.

```bash
printf 'Docker Hub token: ' && read -rs DOCKER_HUB_TOKEN && printf '\n'
```

Keep this shell open so the token stays available through deployment.

```bash
export DOCKER_HUB_TOKEN
lvx credentials add dockerhub --username my-dockerhub-username
lvx preflight
```

Resolve any failed preflight checks before continuing. If a check or a later step fails, see
[Troubleshooting and getting help](../03-guides/troubleshooting-and-help.md).

## 2. Plan the image and API

These commands update `lvx-plan.yaml`. You can review and deploy after each change or plan all five
components together.

```bash
lvx image add Qwen/Qwen2.5-0.5B-Instruct --name qwen-img
lvx network edge add
lvx service add qwen-img --name my-api
lvx endpoint add my-api --name public-api
lvx key add public-api --name dev-key
```

- **Image.** LVX Deploy pins the model revision when you add `qwen-img`.
- **Network edge.** The load balancer receives requests from the internet.
- **Service and endpoint.** The load balancer routes requests for `public-api` to healthy instances
  of `my-api` running the image.
- **Key.** Clients use the token for `dev-key` to authenticate with `public-api`.

This example uses the
[recommended starting model](../03-guides/supported-inference.md#recommended-starting-point). See
[tested deployments](../05-references/tested-deployments.md) for other model and GPU combinations.

## 3. Review and deploy

Check the planned resources and instance types before confirming. **Deployment creates billable AWS
resources.**

```bash
lvx plan
lvx deploy
```

- **While the image builds**, run `lvx staging` to check progress.
- **If the image build fails**, run `lvx staging -v` and follow
  [Image build recovery](../03-guides/image-build-recovery.md) before starting another paid build.
- **If you detach**, run `lvx deploy` again to [resume watching](../03-guides/deploy-resume.md). AWS
  work can continue while you're away.
- **When deployment finishes**, save the API key securely and note the chat completions URL in the
  printed `curl` example.

See [Plan and deploy](../02-deployment/08-plan-and-deploy.md) for quota checks and recovery.

## 4. Try a request

**The default load balancer URL uses unencrypted HTTP.** For sensitive or production traffic,
configure a [custom HTTPS hostname](../02-deployment/06-endpoints.md#https-with-a-custom-hostname)
and review the [production checklist](../02-deployment/09-going-to-production.md).

In Bash or Zsh, enter the API key for `dev-key` at the prompt.

```bash
printf 'API key: ' && read -rs API_KEY && printf '\n'
```

Use the full chat completions URL from the deployment output, including any path prefix and
`/v1/chat/completions`.

```bash
curl -N http://your-alb.example.com/v1/chat/completions \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [{"role": "user", "content": "Tell me a joke"}],
    "max_tokens": 64,
    "stream": false
  }'
```

Expect a JSON response with the model's reply. Change `"stream": false` to `"stream": true` to see
the reply as it arrives.

## 5. Clean up

**Cascade deletion removes the whole project and its components.** Successful teardown also removes
the local plan and state files by default. To keep the project and temporarily stop the GPU
instances, follow [Scaling down](../02-deployment/10-scaling-services.md#scaling-down) instead.

To delete the walkthrough project, check that you're in its directory and review the plan before
confirming.

```bash
lvx project delete --cascade
lvx plan
lvx deploy
```

- [Project teardown](../02-deployment/12-project-teardown.md) covers interrupted deletions and
  cleanup checks.
- [Audit and prune](../02-deployment/11-audit-and-prune.md) helps identify orphaned project
  resources.
- [The full deployment guide](../02-deployment/01-project-init.md) walks through each component and
  its options.
