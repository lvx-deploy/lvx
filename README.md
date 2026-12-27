# LVX Deploy

[![License: Apache 2.0](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

**Deploy language models in your own AWS account.**

LVX Deploy is an open-source deployment engine for language models on AWS. Use the `lvx` CLI to
deploy compatible text-generation models from [Hugging Face](https://huggingface.co/) as
authenticated APIs. [vLLM](https://vllm.ai/) runs the model and generates responses.

[Install](docs/01-getting-started/02-install-lvx-deploy-cli.md) ·
[Quick start](docs/01-getting-started/03-quick-start.md) · [Documentation](docs/index.md) ·
[Get help](docs/03-guides/troubleshooting-and-help.md)

## Why use LVX Deploy?

- **Choose your infrastructure.** Pick the AWS region, GPU instance type, and vLLM version. LVX
  Deploy sets up networking, GPU instances, and load balancing in your account.
- **Preview changes.** Run `lvx plan` to see which resources a deployment will create, change, or
  delete before you confirm.
- **Build once and reuse the image.** New instances start with the model and runtime already on
  disk, so startup requires no downloads.
- **Control access.** Give each client its own API key and set per-key rate limits. Each service
  instance enforces those limits independently.
- **Resume long operations.** Detach from an image build or service startup and run `lvx deploy`
  later to [resume watching](docs/03-guides/deploy-resume.md).

## How it works

After [setting up a project](docs/01-getting-started/03-quick-start.md#1-set-up-the-project), run
these commands from its directory. The first five commands update `lvx-plan.yaml`. `lvx plan`
previews the changes and `lvx deploy` asks you to confirm before applying them to AWS.

**AWS charges for the GPU build worker, service instances, and networking.** This example creates a
public HTTP endpoint. HTTP exposes the API key and request in transit. Use it only for a
non-sensitive test. For production,
[configure HTTPS](docs/02-deployment/06-endpoints.md#https-with-a-custom-hostname).

```bash
lvx image add Qwen/Qwen2.5-0.5B-Instruct --name qwen-img
lvx network edge add
lvx service add qwen-img --name my-api
lvx endpoint add my-api --name public-api
lvx key add public-api --name dev-key

lvx plan
lvx deploy
```

When deployment finishes, save the API key securely. Use the URL in the printed `curl` example to
[send a chat request](docs/01-getting-started/03-quick-start.md#4-try-a-request), then
[clean up the test deployment](docs/01-getting-started/03-quick-start.md#5-clean-up).

## Get started

Install the CLI with [Homebrew](https://brew.sh/) on macOS (Apple silicon or Intel) or Linux
(x86-64).

```bash
brew install lvx-deploy/tap/lvx
lvx version
```

The release includes `lvx-auth` and runs without Go or a source checkout. For direct downloads and
source builds, see the [installation guide](docs/01-getting-started/02-install-lvx-deploy-cli.md).

1. [Set up AWS](docs/01-getting-started/01-aws-setup.md) and check the GPU quota in your region.
2. [Follow the quick start](docs/01-getting-started/03-quick-start.md) to initialize the project,
   bootstrap AWS access, configure Docker Hub credentials, and deploy your first API.

## Supported configurations

LVX Deploy currently supports AWS `x86_64` instances with one NVIDIA GPU per instance. The API
supports model listing and chat completions, including streaming responses.

Check [supported inference](docs/03-guides/supported-inference.md) for model requirements and
[vLLM release status](docs/03-guides/supported-inference.md#vllm-release-status) for the recommended
runtime and versions under review. See
[tested deployments](docs/05-references/tested-deployments.md) for the exact model, precision, and
GPU combinations we tested on AWS.

## Documentation and help

- [User guides](docs/index.md) cover setup, deployment, scaling, and teardown.
- [Command reference](docs/05-references/commands.md) lists commands by task.
- [Troubleshooting and getting help](docs/03-guides/troubleshooting-and-help.md) covers common
  failures and how to ask for help safely.
- [GitHub Discussions](https://github.com/lvx-deploy/lvx/discussions) is a place to ask questions,
  share deployments, and discuss ideas.

## Contributing

[Report a bug](https://github.com/lvx-deploy/lvx/issues/new?template=bug_report.md),
[suggest a documentation improvement](https://github.com/lvx-deploy/lvx/issues/new?template=documentation.md),
or [find an open issue](https://github.com/lvx-deploy/lvx/issues). Regression tests and focused
fixes are welcome.

See [Contributing to LVX Deploy](CONTRIBUTING.md) for local checks and when to discuss a change
first. You can run the tests without AWS access.

See [Maintaining LVX Deploy](MAINTAINING.md) for runtime qualification, releases, and publishing.

Report vulnerabilities through the private process in [SECURITY.md](SECURITY.md).

## License

Copyright 2026 Lucas Verdante. Licensed under [Apache 2.0](LICENSE).
