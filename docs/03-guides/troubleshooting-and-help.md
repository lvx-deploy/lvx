# Troubleshooting and getting help

Find the symptom below, or [ask for help](#ask-for-help-on-github) if you're unsure what failed. Run
`lvx` commands from the directory that contains your project's `lvx-plan.yaml`.

**AWS work can continue and incur charges after you close the terminal.** Keep `lvx-state.yaml` so
you can resume deployment or finish cleanup.

## AWS denies access

- **During bootstrap**, check that you're signed in to the intended account and have the
  [permissions to set up the project](../02-deployment/02-project-cloud-bootstrap.md#sign-in-and-bootstrap).
- **After bootstrap**, run `lvx preflight`. If the operator access check fails, verify
  [which AWS profile the CLI selected](aws-access-and-team-setup.md#profile-resolution) and
  [whether your role can assume the automation role](aws-access-and-team-setup.md#if-preflight-fails-operator-access).

## EC2 can't launch a GPU instance

Run `lvx preflight` and check the EC2 capacity result for the project region.

- **Quota shortfall.** Compare the required vCPUs with the available quota. Include other running
  workloads when you [request an increase](aws-vcpu-limits.md#request-an-increase).
- **Insufficient capacity despite enough quota.** Quota doesn't reserve GPUs. Check which
  [instance type](instance-types.md) failed to launch. For a build, check the image's
  `--instance-type`. For service startup, check the service's `--instance-type`. Capacity can vary
  by Availability Zone and change over time.

## Model staging or an image build fails

Check the failed step and any captured diagnostics, even if the worker has already stopped.

```bash
lvx staging -v
```

- **Hugging Face returns `401`.** Check that the account has access to the model and follow the
  [Hugging Face token instructions](project-credentials.md#when-credentials-are-required).
- **The runtime image won't download.** Check the project's
  [Docker Hub credentials](project-credentials.md). Public runtime images also require them.
- **The worker exits or runs out of memory.** Check the
  [build logs](staging-and-image-build.md#build-logs-and-console-links) and compare the model,
  runtime, and GPU with [supported inference](supported-inference.md).

For an inference startup error, follow [Image build recovery](image-build-recovery.md). Check
whether the worker stopped and whether an AMI or snapshots require cleanup before you edit the
failed image. The guide explains [suggested changes](image-build-recovery.md#review-the-suggestion)
and [when new images reuse a fix](image-build-recovery.md#how-new-images-use-saved-fixes). For
optional help from your own AI assistant,
[prepare a troubleshooting prompt](image-build-recovery.md#prepare-a-prompt-for-your-ai-assistant)
with `lvx image diagnose <ref>`.

## Deployment stops showing progress

Run `lvx plan -v` to see the recorded steps and queued changes.

- **You detached from a watch.** Run `lvx deploy` to
  [resume watching](deploy-resume.md#resume-watching). Review any proposed changes before
  confirming.
- **Deployment is blocked.** Wait for the current work to finish or
  [cancel the staging job or image build](staging-and-image-build.md#cancel-in-progress-work).
  [Conflicting changes](deploy-resume.md#while-work-is-in-flight) stay blocked even with `--yes`.
- **Service startup shows `ERROR` after Ctrl+C.** Instances may still be starting. Follow the
  [interrupted health check instructions](deploy-resume.md#recover-from-an-interrupted-service-health-check).

## The endpoint doesn't respond or rejects requests

- **`WAITING`.** Check which [DNS record](../02-deployment/06-endpoints.md#resolve-a-waiting-status)
  the CLI requested. Certificate validation and traffic routing use different records.
- **No response after scaling down.** Check that the service has healthy instances. If you
  [restored the network edge](../02-deployment/10-scaling-services.md#scaling-up), update clients or
  DNS to use the new load balancer hostname.
- **`401`.** Check the URL, including any path prefix. Send the
  [key for that endpoint](keys-and-auth.md) in the `Authorization: Bearer <token>` header.
- **`403` on a chat request.** If AWS WAF is enabled, check
  [which rule blocked the request](aws-waf-edge.md#diagnose-a-403-on-a-chat-request).
- **`429`.** Check `error.type` in the response to identify the
  [rate limit you reached](../04-advanced/lvx-auth-sidecar.md#limits-enforced).

## Project teardown stops before cleanup finishes

Check the project ID and remaining deletions with `lvx plan`. If you detached during service
deletion, [finish deleting the services](deploy-resume.md#finish-a-detached-project-teardown) first.
Otherwise, follow the
[teardown recovery steps](../02-deployment/12-project-teardown.md#restore-or-resume-a-deletion).

[Verify cleanup](../02-deployment/12-project-teardown.md#verify-cleanup) and check AWS for resources
that could still incur charges.

## Ask for help on GitHub

**[Report security vulnerabilities privately](https://github.com/lvx-deploy/lvx/security/advisories/new).**
Follow the [security policy](../../SECURITY.md). Keep vulnerability details out of public
discussions and issues.

- [Ask a question](https://github.com/lvx-deploy/lvx/discussions/categories/q-a) about setup or
  diagnosing a deployment.
- [Report a bug](https://github.com/lvx-deploy/lvx/issues/new?template=bug_report.md) when the CLI
  behaves differently from what you expected.
- [Suggest a documentation improvement](https://github.com/lvx-deploy/lvx/issues/new?template=documentation.md)
  for missing, unclear, or outdated instructions.
- [Share an inference configuration](https://github.com/lvx-deploy/lvx/issues/new?template=inference_configuration.md)
  that fixed an image build. Use `lvx ic list` to find the Local ID, then preview the draft with
  `lvx ic contribute <id>`, even after an unrecognized startup failure.
  [Review the draft](image-build-recovery.md#contribute-a-fix) before sharing.
- [Propose a feature](https://github.com/lvx-deploy/lvx/issues/new?template=feature_request.md) to
  suggest a change or describe a use case.

### What to include

Share the command that failed, what you expected, and the shortest relevant error message. Include
`lvx version` output, the failed step, and what you've already tried. For deployment problems, add
the AWS region, instance type, and runtime version if relevant.

**Remove credentials, API keys, account identifiers, private model details, and request or response
contents.** Don't upload project files or raw cloud logs. Reporting a problem does not require
repeating a billable deployment.
