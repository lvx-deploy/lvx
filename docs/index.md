# Introduction

LVX Deploy is an open-source deployment engine for language models on AWS. Use the `lvx` CLI to
deploy compatible text-generation models from [Hugging Face](https://huggingface.co/) as
authenticated APIs in your own AWS account. These APIs use [vLLM](https://vllm.ai/) to serve chat
completions, including streaming responses.

Suppose you're building a chat feature and you've found a model you'd like to try. How do you get
from the model's page on Hugging Face to a URL your app can call? LVX Deploy sets up a GPU service
and a public endpoint in your AWS account. Your app sends a message to the endpoint with an API key.
On the GPU instance, `lvx-auth` checks the key and vLLM generates the reply. The API keeps running
after the CLI exits.

**Deployments incur AWS charges.** AWS is the only supported provider. Check
[supported inference](03-guides/supported-inference.md) for model, runtime, and GPU requirements.

## Get started

1. [Set up AWS](01-getting-started/01-aws-setup.md) and check your GPU quota.
2. [Install the CLI](01-getting-started/02-install-lvx-deploy-cli.md).
3. [Run the quick start](01-getting-started/03-quick-start.md) to deploy a model, send a request,
   and clean up.

New to AWS infrastructure? You can use the defaults in the quick start and learn how each component
works as you go. The [deployment guides](02-deployment/01-project-init.md) explain decisions such as
[which GPU to use](02-deployment/05-services.md#--instance-type) and
[how to control access to your API](02-deployment/07-keys.md).

Already have a project? Find a command by task in the [command reference](05-references/commands.md)
or [troubleshoot a problem and get help](03-guides/troubleshooting-and-help.md).

You can also [browse the source on GitHub](https://github.com/lvx-deploy/lvx),
[ask a question](https://github.com/lvx-deploy/lvx/discussions/categories/q-a), or
[share your deployment](https://github.com/lvx-deploy/lvx/discussions/categories/show-and-tell).

## Why use LVX Deploy?

Getting a model running once is only part of the work. You might want to stop the GPU instances
overnight, start them again tomorrow, or add capacity as more people use your app. LVX Deploy
records what you've deployed in `lvx-state.yaml` so you can make those changes without repeating the
initial setup.

- **Control the deployment.** Choose a compatible model, runtime version, and GPU. Apply your own
  access controls to the resources in your AWS account.
- **Review changes.** Preview which resources LVX Deploy will create, change, or delete.
- **[Recover from a failed image build](03-guides/image-build-recovery.md).** Review suggestions for
  recognized startup errors and reuse fixes that worked on matching builds.
- **Reuse work.** For a large model,
  [stage the weights in S3](02-deployment/04-models-and-images.md#choosing-whether-to-stage-a-model)
  with a high-bandwidth CPU worker before starting the GPU build. You can reuse the weights across
  builds and launch additional instances from the same image.
- **Resume long operations.** Detach from an image build or service startup and
  [resume watching](03-guides/deploy-resume.md) later.

If you already use Terraform, you may have the networking and compute covered. The remaining work is
to get the model onto the image, check that it loads, and connect API keys to the endpoint.
[See how LVX Deploy compares with building your own deployment pipeline](https://lvxdeploy.com/why-lvx-deploy/).

### Is LVX Deploy a good fit for your use case?

Start with how often you expect to use the GPU. A chat app that handles requests throughout the day
can put a running instance to good use. A tool that summarizes a few documents each morning could
leave the same GPU idle for hours. AWS charges for the time the instance runs, even between
requests.

| Consider LVX Deploy when…                                    | Consider a hosted API when…                                        |
| ------------------------------------------------------------ | ------------------------------------------------------------------ |
| Steady traffic keeps a GPU busy.                             | Requests are sporadic and you prefer to pay per use.               |
| You want to run a compatible model hosted on Hugging Face.   | You require a proprietary model available only through a provider. |
| You want to manage AWS infrastructure or learn how it works. | You want infrastructure operations handled for you.                |

When you run the model in your account, your team manages AWS permissions, monitors costs, and keeps
the service available. Factor that work into your comparison with a hosted service such as Amazon
Bedrock. Check how each option fits your data handling and access requirements.

[Scaling to zero](02-deployment/10-scaling-services.md#scaling-down) stops the GPU instances.
Restarting takes time, and retained resources can still incur charges. For occasional requests that
require a fast response, factor in the cost of keeping instances ready.

## Tested deployments

We've successfully tested seven different model and GPU combinations on AWS. Other combinations may
also be compatible.

- **Model families** include Qwen, Ministral, Llama, and Gemma.
- **Weight formats** include BF16 and native FP8.
- **GPUs** include NVIDIA A10G, L4, and L40S.

See [tested deployments](05-references/tested-deployments.md) for exact configurations, test
results, and limitations.

## Components

A **project** groups the resources for your deployment in one AWS account and region. You manage
them through **components** such as services, endpoints, and keys. Each component has a specific
job, so you can give a second application its own API key without launching another copy of the
model.

### How a model becomes an API

Here's what happens when you deploy the chat API in the
[quick start](01-getting-started/03-quick-start.md).

1. **Build an image.** A temporary worker downloads the Qwen model and packages it with vLLM in
   `qwen-img`, a reusable Amazon Machine Image (AMI). Each new server starts with the model and
   runtime already on disk, so it can skip downloading them again.
2. **Start a service.** The Auto Scaling group for `my-api` launches an EC2 instance from
   `qwen-img`. On that instance, vLLM loads the model into GPU memory.
3. **Connect your application.** The load balancer routes requests for the `public-api` URL to
   healthy instances of `my-api`. Your app sends the token for `dev-key` with each request. On the
   instance, `lvx-auth` checks the token before passing the request to vLLM.

The quick start uses HTTP for a non-sensitive test. **HTTP exposes the token and request in
transit.** Configure
[HTTPS with a custom hostname](02-deployment/06-endpoints.md#https-with-a-custom-hostname) before
sending sensitive data.

### What each component manages

You can plan all of these components together. LVX Deploy handles the order in which AWS resources
are created. For example, it waits for the image build to finish before launching the service.

To see how the components map to your AWS account, use `lvx deploy --verbose` for the quick start's
deployment step. As the image and service finish, follow the
[AWS console links](05-references/cli-output.md#aws-console-links-in-verbose-deploys) to inspect the
AMI and the Auto Scaling group that launches instances from it.

| Component                                                                        | Resources                                                                 | Description                                                              |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| [Network foundation](03-guides/network-foundation-and-edge.md)                   | VPC, subnets, internet gateway, security groups                           | Provides the shared network for workers and services.                    |
| [Network edge](03-guides/network-foundation-and-edge.md)                         | Application Load Balancer, NAT gateways, optional AWS WAF                 | Receives public requests and lets services reach the internet.           |
| [Model](02-deployment/04-models-and-images.md#choosing-whether-to-stage-a-model) | Model weights in Amazon S3                                                | Lets you stage a model once and reuse it across image builds.            |
| [Image](02-deployment/04-models-and-images.md)                                   | Amazon Machine Image (AMI)                                                | Packages the model, runtime, operating system, and `lvx-auth` for reuse. |
| [Service](02-deployment/05-services.md)                                          | EC2 instances, Auto Scaling group, optional scaling policy                | Sets the image and capacity bounds for the Auto Scaling group.           |
| [Endpoint](02-deployment/06-endpoints.md)                                        | Load balancer listener rule, optional custom hostname and TLS certificate | Routes requests from a public URL to a service.                          |
| [Key](02-deployment/07-keys.md)                                                  | Token in AWS Secrets Manager, key reference in the service auth manifest  | Authorizes a client to call an authenticated endpoint.                   |

You can
[disable the network edge](02-deployment/10-scaling-services.md#optionally-disable-the-network-edge)
when all services are at zero capacity. The foundation can stay in place between deployments.
Retained resources can still incur charges.

See [Core concepts](03-guides/core-concepts.md) for how the components fit together and
[Service autoscaling](03-guides/service-autoscaling.md) for how the fleet responds to traffic.

## Plan and deploy workflow

The `add`, `edit`, and `delete` commands below change your local plan in `lvx-plan.yaml`. You choose
when to apply those changes to AWS.

Here are three separate changes you might make over the lifetime of `my-api`.

| Task               | Command                                                       |
| ------------------ | ------------------------------------------------------------- |
| Add a service      | `lvx service add qwen-img --name my-api`                      |
| Stop its instances | `lvx service edit my-api --min-instances 0 --max-instances 0` |
| Plan its removal   | `lvx service delete my-api`                                   |

Suppose you're done testing for the day and want to stop paying for idle GPU time. The second
command sets both instance counts to zero in the plan. **Your instances are still running.** From
the project directory, preview the change and deploy it.

```bash
lvx plan
lvx deploy
```

`lvx plan` compares what you've requested in `lvx-plan.yaml` with the resources recorded in
`lvx-state.yaml`. Look for an **update** to `my-api`. You're changing how many instances run the
service, so the service itself stays in place.

`lvx deploy` asks you to confirm the changes, applies them to AWS, and records progress in
`lvx-state.yaml`. Once the instances stop, the endpoint can't serve requests. Tomorrow you can
[restore capacity](02-deployment/10-scaling-services.md#scaling-up) using the same image.

You can keep both files in version control. LVX Deploy stores tokens separately in AWS Secrets
Manager. Keep your local AWS profile settings private.

Follow the [full deployment guide](02-deployment/01-project-init.md) to set up each component.
