# Contributing to LVX Deploy

Thanks for helping improve LVX Deploy! We especially welcome small changes that make the current AWS
workflow easier to use and more reliable.

## Where to start

- **Need help?** Ask a question in
  [GitHub Q&A](https://github.com/lvx-deploy/lvx/discussions/categories/q-a).
- **Found a bug?** [Report it](https://github.com/lvx-deploy/lvx/issues/new?template=bug_report.md)
  with the steps to reproduce it, what you expected, what happened, and your `lvx version` or source
  commit. Filing a report does not require repeating a billable deployment.
- **Have a small fix?** Send a pull request directly for a documentation correction, a regression
  test, or a focused fix that restores documented behavior. For example, if a command ignores an
  explicit `false` flag, a fix and a test that distinguishes it from an omitted flag make a good PR.
- **Want to add a feature or change how something works?**
  [Open a feature proposal](https://github.com/lvx-deploy/lvx/issues/new?template=feature_request.md)
  and wait for maintainer approval before coding, even for a minor feature. Describe the task you're
  trying to complete and the smallest change that would help.

For a first contribution, look for
[open issues labeled **help wanted**](https://github.com/lvx-deploy/lvx/issues?q=is%3Aissue%20is%3Aopen%20label%3A%22help%20wanted%22).
If you're unsure whether a change fits, ask in an issue first.

## Share an image build fix

If a configuration change helped a model start, open an
[Inference configuration issue](https://github.com/lvx-deploy/lvx/issues/new?template=inference_configuration.md).
You can suggest a fix without a pull request or another paid deployment.

1. Run `lvx ic list` and use the Local fix ID with `lvx ic contribute <id>` to preview a draft. This
   also works for unrecognized startup failures. If there is no saved suggestion, describe the
   change yourself.
2. Tell us what failed, which settings changed, and whether you verified image creation, service
   startup or successful requests. Include your CLI version and the build instance type.
3. Follow [Contribute a fix](docs/03-guides/image-build-recovery.md#contribute-a-fix) to review the
   details and submit the issue. Share only public model information. Keep your Local catalog,
   project files, credentials, account IDs, raw logs and request or response contents private.

Maintainers review the evidence before including a fix in the Community catalog. A successful image
build alone doesn't establish support for a new configuration.

## Project direction

This roadmap is tentative. What we learn from deployments and community feedback may change our
priorities. We haven't committed to specific features or timelines.

**Current focus**

- Make AWS deployments more reliable and easier to manage.
- Test more combinations of models, runtimes, and hardware.
- Make deployment failures easier to diagnose and recover from.

**Ideas we're exploring**

- Support for additional cloud providers.
  - Runpod
  - Azure
- More inference runtimes and workloads.
- Better ways to see what a deployment costs and how much of its resources it uses.

To help shape these priorities,
[share an idea](https://github.com/lvx-deploy/lvx/discussions/categories/ideas). Tell us what you
want to deploy, where, and what gets in your way.

## What's out of scope for now

We're still deciding how resources from different clouds should fit into the LVX Deploy model. For
now, maintainers are handling new providers, changes to the provider abstraction, and large
architectural refactors. We'll close PRs in those areas. Maintainers make the final call on project
direction and scope.

## Working locally

For code changes, fork the repository, clone your fork, and create a branch. Install the Go version
listed in [`go.mod`](go.mod) or newer. Run these commands from the checkout root.

```bash
go build ./...
go run . --help
go fmt ./...
NO_COLOR=1 go vet ./...
env -u LVX_E2E_AWS NO_COLOR=1 go test ./... -count=1 -timeout 20m
```

The default tests run locally without AWS credentials, Docker, or a GPU. Use a temporary directory
for CLI experiments. Copy the Apache 2.0 header from a neighboring file when adding a Go file.

For vLLM release reviews, AWS qualification, and publishing, see the
[maintainer guide](MAINTAINING.md).

## Documentation

The website builds `lvxdeploy.com/docs` from [`docs/index.md`](docs/index.md) and the Markdown files
in the numbered folders under `docs/`. New pages in those folders appear automatically in the
sidebar.

Edit the guides here and submit one pull request to this repository. Maintainers handle publishing.
For problems with the website's layout or navigation,
[open a documentation issue](https://github.com/lvx-deploy/lvx/issues/new?template=documentation.md)
and include the page URL.

For documentation-only changes, you can skip Go. Prettier wraps Markdown prose at 100 characters.
Use format on save or run `npx --yes prettier@3.9.10 --write path/to/guide.md` on the files you
edit.

Check Markdown and local links with Node.js 20+ and Python 3.9+.

```bash
npx --yes markdownlint-cli2@0.20.0
python3 scripts/check-doc-links.py
git diff --check
```

### Documentation writing style

Write for someone switching between a guide and a terminal. Lead with the action readers can take or
the answer they came for. Use headings that name the task, flag, or symptom a reader will look for.

- **Commands.** Show a copyable example in a fenced code block. Explain what to replace and what to
  expect. Put prerequisites and warnings about cost, security, or data loss before the command.
- **Procedures.** Number steps when order matters. Start each step with an action.
- **Options and conditions.** Use bullets for independent facts. Lead with the flag or condition so
  readers can skip to the one that applies.
- **Comparisons.** Use a compact table to help readers compare defaults, choices, or outcomes. If
  the cells require paragraphs, use subheadings instead.
- **Explanations.** Keep each paragraph to one idea. Explain why a constraint matters and link to
  the guide that covers the details.

Use inline code for commands, flags, filenames, and literal values. Reserve bold for key warnings
and short labels. Preserve defaults, exceptions, and the limits of what has been tested.

For examples, see [Models and images](docs/02-deployment/04-models-and-images.md) for options,
[Service autoscaling](docs/03-guides/service-autoscaling.md) for configuration and troubleshooting,
and [Detach and resume deploy](docs/03-guides/deploy-resume.md) for recovery steps.

## Sending a pull request

Keep each PR focused on one problem. Explain what changed, link the approved issue when required,
and tell us what you tested and what you couldn't verify. Include a regression test for a bug fix,
show before and after output for CLI changes, and update any affected user guides.

AI-assisted contributions are welcome. You're responsible for understanding and testing what you
submit. Be ready to explain and revise it during review. We'll close automated bulk submissions.

Keep credentials, project files, raw cloud logs, and customer data out of issues and PRs.
[Report security vulnerabilities privately](SECURITY.md).
