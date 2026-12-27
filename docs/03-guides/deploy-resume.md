# Detach and resume deploy

Press **Enter** when the live watch prompts you to detach. Run `lvx deploy` again to resume.

**AWS work can continue and incur charges** after you detach or interrupt the CLI. LVX Deploy saves
progress in `lvx-state.yaml`.

## Detach from a live watch

You can detach while watching model staging, an image build, service startup, or deletion of a
service's Auto Scaling group.

| Action                                | Effect                                       |
| ------------------------------------- | -------------------------------------------- |
| Press **Enter** at the detach prompt  | Leave the watch and return to your terminal. |
| Press **Ctrl+C** during a live watch  | You can detach from the watch.               |
| Press **Ctrl+C** outside a live watch | Interrupt the current CLI operation.         |

During service startup, look below the elapsed timer for the **Enter** prompt. It also appears when
you run `lvx deploy --yes` in an interactive terminal.

## Resume watching

From the project directory, run the same command again.

```bash
lvx deploy
```

LVX Deploy checks AWS against the saved journal. If there's no new work ready to run, the CLI skips
plan confirmation and reopens the watch.

For example, a service, endpoint, and key waiting on an image build can stay queued while you resume
the build. Once it finishes, run `lvx deploy` again to review and apply the queued changes.

### How the elapsed timer works

- **Same deployment.** The timer starts when the confirmed deployment begins. It includes time spent
  detached or fixing an error before a retry.
- **No saved start time.** The timer shows how long you've been watching since you resumed or
  started the retry.
- **Unrelated changes.** Applying new, unrelated work starts a new timer.

## While work is in flight

Run `lvx plan` to see which changes are queued. During a build, staging job, or service startup,
what happens next depends on the planned changes.

- **Only dependent changes are queued.** Run `lvx deploy` to resume the watch.
- **New work could start immediately.** Deploy blocks until the current work finishes or you cancel
  it. **`--yes` cannot bypass this check.**
- **You plan to delete the image that's building.** You can deploy the deletion to stop its worker,
  provided no other changes block deployment.

To stop a build or staging job, use
[`lvx staging cancel`](staging-and-image-build.md#cancel-in-progress-work). Cancellation stops the
worker and leaves the planned image or model in place.

An image marked `BUILDING` with no task and no worker is a placeholder. You can deploy its deletion
or mark it cancelled with `lvx staging cancel --image <ref>`.

### Finish a detached project teardown

If you detached during service deletion in a cascade teardown, new or unrelated work stays blocked
until the service deletions finish.

1. Run `lvx deploy --wait-services` to finish deleting the services. Image, model, network, and
   project deletions stay queued.
2. Run `lvx deploy` again to review and apply the remaining deletions.

### Recover from an interrupted service health check

If **Ctrl+C** interrupts a health check, the CLI may record the service as `ERROR` while its EC2
instances continue starting. Run `lvx deploy` to retry from the saved journal.

Two time limits apply during startup.

- **75 minutes for startup.** GPU checks, storage preparation from the launch image, and model
  loading share this window. A running inference process has the remaining time to become healthy.
  If it exits before becoming healthy, the instance's startup script retries within the same window,
  up to three attempts in total.
- **85 minutes for the deploy watch.** This covers overall service readiness, including the
  authentication sidecar and health checks.

## Typical flow

1. Run `lvx deploy` to start an image build or service deployment.
2. Press **Enter** when the live watch offers to detach.
3. Run `lvx deploy` to resume watching until the work finishes.
4. Run `lvx deploy` again if you have new plan changes to apply.

To test detach and resume in a new project, deploy in three passes. Finish the image build first,
then deploy the network edge, then deploy the service, endpoint, and key together. Adding the edge
during the build can block resume because the edge could deploy immediately.

### How deploy decides whether to resume

```mermaid
flowchart TD
    Plan[Plan: desired configuration] --> Deploy[lvx deploy]
    State[State: deployed resources and progress] --> Deploy
    Deploy --> Reconcile[Reconcile in-flight work]
    Reconcile --> Decision{Session}
    Decision -->|No conflicting in-flight work| Apply[Review and apply planned operations]
    Decision -->|In-flight work only or queued dependents| Resume[Resume watch]
    Decision -->|In-flight work plus new work that would run now| Blocked[Wait or cancel in-flight work]
    Apply --> AWS[AWS resources and workers]
    Resume --> AWS
    AWS --> State
```

See [Plan and deploy operation order](../05-references/plan-deploy-operation-order.md) for how LVX
Deploy orders creates and deletes.
