# Image build recovery

If `lvx deploy` reports **Image build failed**, run this command in your project directory, even
after the worker stops.

```bash
lvx staging -v
```

Find the **FAILED** row under **Image Build**. It identifies the image by name and ID. LVX Deploy
stops before creating services that depend on the failed image. **Each retry can start a billable
GPU worker.** You decide whether to retry.

- **`lvx deploy` and `lvx staging`** show the diagnosis and a suggested fix when available. If the
  CLI can't identify a fix, follow **Next steps** to investigate the failure.
- **`lvx staging -v`** adds the build configuration, numbered fixes, retry commands and captured
  diagnostics when available. Check **Diagnostics** for container status and the CloudWatch link.
  The startup errors and recent logs appear below it.

If you already know the cause, [apply a fix and retry](#apply-a-fix-and-retry) or
[compare recovery examples](#recovery-examples).

## Diagnose the failure

1. Find the failed image name or ID in `lvx deploy`. If several builds failed, `lvx plan` lists a
   reason for each retry.
2. In `lvx staging -v`, check the container status, exit code, out-of-memory flag, Docker error and
   last health-check error when available. The captured output can include earlier startup
   exceptions and the last 20 log lines. The CLI reports log collection failures.
3. If the cause is unclear, follow the
   [CloudWatch link for that attempt](staging-and-image-build.md#find-a-build-attempt). A generic
   engine shutdown message can follow the error that caused it. If the worker never launched or
   couldn't download the model, check [capacity and credentials](troubleshooting-and-help.md) before
   changing inference settings.

### Prepare a prompt for your AI assistant

If you want help investigating a recorded failure, replace `trial` with the image name or ID.

```bash
lvx image diagnose trial
```

This command reads your local project files and prints a prompt. It works for known and unrecognized
failures without AWS credentials or an AI service. LVX Deploy sends nothing. If the saved inputs are
missing or the plan has changed, the prompt marks unavailable details as unknown.

In an interactive terminal, the CLI offers to fill in details when it has more information.

```text
Include model details, runtime argument values and a sanitized error excerpt in the troubleshooting prompt? [Y/n]:
```

- **Enter or Y** includes the model and revision when they match the failed attempt, simple runtime
  values and one short error line when available. The CLI skips suspected secrets, paths, URLs and
  complex values. **Review the text before sharing.** A private model name or sensitive error detail
  can still appear.
- **N** keeps placeholders for those details. This is also what you get in CI or when input or
  output is redirected. The prompt still includes option names, available hardware and container
  status.

Copy the text between the two `---` lines. Fill in any missing details you're comfortable sharing.
Use `lvx staging -v` to find a short error and remove private information. Save the symptom before
retrying because the next attempt replaces the error. Answering yes only changes this preview. It
doesn't change a saved fix or a contribution draft.

The prompt asks the assistant to check the model, vLLM version, settings and GPU memory. If a
setting could help, it asks for one change in native `vllm serve` syntax. Check that your pinned
version supports the suggestion. For example, translate `--max-model-len 4096` into
`lvx image edit trial --runtime-arg max-model-len=4096`. For a switch such as `--enforce-eager`, use
`--runtime-arg enforce-eager`. See
[runtime arguments](../02-deployment/04-models-and-images.md#pass-runtime-arguments) for reserved
settings. Check [supported inference](supported-inference.md) and review `lvx plan` before starting
another billable build.

### Check whether you can retry in place

- **Worker still running.** Wait for it to stop. Check progress with `lvx staging`.
- **AMI or snapshots left behind.** LVX Deploy keeps the resource IDs for cleanup. Use
  `lvx image delete <id>` with the failed image ID, review `lvx plan`, then deploy the deletion
  before adding a replacement. Retrying in place could lose track of those resources.
- **Failed or cancelled build with a stopped worker and no AMI or snapshots.** Use `lvx image edit`
  to change the build instance or
  [inference settings](../02-deployment/04-models-and-images.md#tune-memory-and-scheduling). A retry
  keeps the model and runtime pinned. Create a new image to change either one.
- **Image already ready.** If a service fails to start, check the
  [service logs](staging-and-image-build.md#build-logs-and-console-links) and the service GPU. The
  image's instance type controls the temporary build worker only.

### Review the suggestion

For recognized errors, `lvx deploy` and `lvx staging -v` explain what to check. A suggested value is
a starting point. Check the tradeoff before changing one setting at a time.

| Symptom                                         | What to try                                                                                                      |
| ----------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| Too few Mamba cache blocks                      | Lower `max-num-seqs`. This can reduce throughput.                                                                |
| Insufficient KV cache for the context           | Lower `max-model-len` only if your prompts and outputs fit the shorter limit.                                    |
| Free GPU memory below the requested reservation | Check other GPU processes or lower `gpu-memory-utilization`.                                                     |
| CUDA out of memory                              | Check the model size and runtime overhead. Compare GPU memory on the build and service instances.                |
| Container killed for memory pressure            | Check system RAM and container limits. A container kill alone doesn't establish a GPU shortage.                  |
| Unsupported model architecture                  | Check [runtime compatibility](supported-inference.md#runtime). Use a new image for a different model or runtime. |

The CLI can suggest an edit command for a cache error when it has enough information. If the plan
has changed since the attempt, review `lvx plan` before making another edit.

## Apply a fix and retry

Once you've [checked that you can retry in place](#check-whether-you-can-retry-in-place), use the
suggested `lvx image edit` command or choose one change based on the startup error. For example, if
the build ran out of KV cache and your prompts and outputs fit within 4,096 tokens combined, try a
shorter context. Replace `trial` with your failed image's name or ID.

**Each retry can start a billable GPU worker.** Review the plan before confirming deployment.

```bash
lvx image edit trial --runtime-arg max-model-len=4096
lvx plan
lvx deploy
```

Check for `READY` and a launch AMI. If you detached, run `lvx staging` or `lvx deploy` to refresh
the result. When LVX Deploy saves a fix, it prints a Local fix ID. Use that ID with
`lvx ic show <id>`. If the build fails again, check the latest attempt with `lvx staging -v` before
changing anything else.

## Community and Local catalogs

- **Community** entries include model rules and reviewed build fixes. The CLI always uses its
  bundled model rules for text-only serving and reasoning parsers. A build with a configured
  [Community update source](#refresh-community-fixes) can also download new build fixes.
- **Local** entries are build fixes saved in `~/.lvx-deploy/inference-configs.yaml`. The file
  appears when the CLI first saves a fix. It applies across your projects and survives project
  deletion. **Keep this file private.** It can contain private model names, revisions and runtime
  argument values.

### Refresh Community fixes

Run `lvx ic update` from any directory to check for new build fixes immediately. **This pre-launch
build has no public update source configured.** It uses the bundled catalog and reports that status
if you request an update.

With a configured source, `lvx image add` checks for updates if there's no verified cache or the
cache is at least 24 hours old. It downloads the same signed YAML file from GitHub for every
project. The request contains no model name, runtime arguments, project files or credentials. The
CLI verifies the signature and catalog format before replacing `~/.lvx-deploy/community-v1.yaml`. If
the download or verification fails, image addition continues with the last valid cache or the
bundled catalog.

Set `LVX_COMMUNITY_OFFLINE=1` to prevent Community downloads. This setting still allows other
operations such as resolving models and runtimes. Listing, inspecting, contributing, editing and
retrying never refresh the catalog. Updates affect future image additions only.

### Which changes get saved?

When a failed inference startup is followed by a successful build on the same image, LVX Deploy
compares the attempts. **The cause can be unknown.** A container exit, failed startup or health
check timeout can qualify even when the CLI has no specific diagnosis. It saves a Local suggestion
if the model and runtime stayed pinned and you made exactly one of these changes.

- Added or changed one
  [runtime argument](../02-deployment/04-models-and-images.md#pass-runtime-arguments), including a
  standalone switch.
- Switched the build instance type.

The CLI skips successful first attempts, cancellations, infrastructure failures, option removals and
retries with multiple changes. It records the change and the pinned target, without copying raw logs
into the catalog. A successful retry doesn't prove the cause. `lvx ic list` labels these suggestions
**Unclassified retry**. Review the suggestion before accepting it on a new image.

## How new images use saved fixes

`lvx image add` checks both catalogs for the same model repository, revision and runtime engine. The
CLI still checks [compatibility](supported-inference.md). A fix can't enable a blocked combination.
For each setting, the closest match takes priority.

| What differs from the saved build?              | What happens on image add                                                                                  |
| ----------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| Nothing                                         | Only Community fixes marked automatic apply without confirmation. The CLI asks about Local suggestions.    |
| Only the vLLM version                           | The CLI shows the original version and asks before applying an unverified setting. Press Enter to decline. |
| Only the build instance type                    | The CLI can show settings that worked on the other instance. It keeps your settings unchanged.             |
| Both version and instance type                  | The CLI skips the fix silently.                                                                            |
| Same version tag but a different runtime digest | The CLI skips the fix silently.                                                                            |

- **Hardware is always your choice.** Check the price and set `--instance-type` yourself. Choose
  [service hardware](../02-deployment/05-services.md#--instance-type) separately.
- **Explicit flags win.** For example, pass `--remove-runtime-arg max-num-seqs` to use the runtime
  default and suppress saved sequence limits. For an exact match on the same setting, Local takes
  priority over Community.
- **With `--yes`, in CI or without an interactive terminal**, automatic fixes still apply.
  Suggestions that require confirmation stay unapplied. Pass the flag explicitly to accept one.
- **Existing images keep their plan.** Edits and retries use `lvx-plan.yaml`. Changing the catalog
  doesn't retune an image you've already added.

## Inspect and manage fixes

Run `lvx ic list` from any directory to see each entry's source, type and ID. The list labels each
build fix as automatic or a suggestion. Use `lvx ic show <id>` to read its YAML. See the
[command reference](../05-references/commands.md#inspect-inference-configurations) for the full
`lvx inference-config` commands.

To forget a Local fix for future images, run `lvx ic remove <id>` with its Local ID. A matching
Community fix can still apply. You can't remove Community entries.

## Contribute a fix

Only share a fix if you're comfortable making the details public. Sharing a fix does not require
another billable deployment.

1. **Preview the draft.** After a new Local save, an interactive session may ask the following
   question. Answering yes only displays the draft.

   ```text
   Show a draft for contributing this fix to the Community catalog? Nothing will be sent. [y/N]:
   ```

   To preview it later, replace the example ID with the Local fix ID from `lvx ic list`.

   ```bash
   lvx ic contribute f09e105d0a49
   ```

   For example, the draft for a lower sequence limit includes this section.

   ```text
   What worked?
   The next image build succeeded after this change.
   --runtime-arg max-num-seqs=[add sanitized value]
   [Describe any other changes. The cause is unconfirmed.]
   ```

2. **Review the text.** The draft leaves out the model identity, raw diagnostics and resource IDs.
   Replace value placeholders with details safe to share. Add the model and revision only if public.
   Omit credentials, account identifiers, project files, raw logs and request or response contents.
   Don't paste the Local YAML.
3. **Open an issue.** Follow the
   [Inference configuration](https://github.com/lvx-deploy/lvx/issues/new?template=inference_configuration.md)
   link in the CLI output. Describe the original settings and symptom, include `lvx version` output,
   and paste the reviewed draft under **What worked?** Mention any other changes.
4. **Describe what you verified.** Distinguish a successful build from service startup and
   successful requests. Include the service instance type if you tested one. Review the issue, then
   submit it on GitHub.

Maintainers review suggestions before adding fixes to the Community catalog. Accepted fixes can ship
with a CLI release or a [signed catalog update](#refresh-community-fixes). Your Local entry stays on
your machine.

## Frequently asked questions

### Why is there no Local entry after a successful retry?

Check [which changes qualify](#which-changes-get-saved) and refresh a detached build with
`lvx staging`. An identical saved fix doesn't trigger a new notice. If the Local file is invalid,
the CLI warns you, leaves it untouched and continues with the Community catalog.

### Why did a fix marked automatic get skipped?

Compare the revision, version, digest and build instance in `lvx ic show <id>` with your new image.
Check for an explicit flag or a higher-priority match. Review the settings in `lvx plan` before you
deploy.

### Can I report a fix without a Local entry?

Yes. Use the
[Inference configuration issue template](https://github.com/lvx-deploy/lvx/issues/new?template=inference_configuration.md)
to describe the change yourself. Include the runtime version, build instance and relevant settings
when safe to share. Follow the same
[privacy precautions](troubleshooting-and-help.md#what-to-include).

If an unrecognized startup failure led to a saved suggestion, use `lvx ic list` and
`lvx ic contribute <id>` from any directory. The draft remains available after project deletion
until you remove or replace the Local entry.

## Recovery examples

- [Mamba cache allocation failure with Qwen3.5 9B](../05-references/image-build-recovery-examples.md#mamba-cache-allocation-failure-with-qwen35-9b)
  shows the failed build, suggested edit, Local save and how a Community fix applies to a new image.
- [Insufficient KV cache with Gemma 4 E4B-it](../05-references/image-build-recovery-examples.md#insufficient-kv-cache-with-gemma-4-e4b-it)
  shows when reducing the sequence count didn't help and how to review a hardware suggestion.
