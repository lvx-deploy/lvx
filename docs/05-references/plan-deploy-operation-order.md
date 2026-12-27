# Plan and deploy operation order

Read **Order of Operations** in `lvx plan` or the deploy preview to see what will run next. Creates,
updates, and deletes can appear together because LVX Deploy orders work by dependency.

## Read the deployment sequence

The CLI skips phases that have no work. Within a phase, several operations can run concurrently.

1. **Prepare the network.** Reconcile staging and prepare the foundation. Remove the edge early only
   for a same-deployment recreation.
2. **Prepare models and images.** Set up storage and credentials, stage models, remove eligible
   unused images, and build images.
3. **Configure access.** Create or update the edge, delete keys and endpoints, synchronize
   authentication when required, and reconnect existing endpoint routes. Before starting a new
   service, LVX Deploy writes its authentication manifest to the project bucket, even when the
   same deployment creates the bucket.
4. **Run service changes.** Delete affected services, provision instances, and watch readiness. Then
   delete models, remaining images, and network layers scheduled for removal.
5. **Finish routing and keys.** Create or update endpoints, then create, rotate, or update keys.
   Synchronize auth manifests, remove the project shell if requested, and save the result.

The numbered list omits some checkpoints, watches, and authentication checks. One watch can cover
several services. **Detaching stops later phases from running in that session.** AWS work already
started can continue. Run [`lvx deploy` again](../03-guides/deploy-resume.md) to resume.

## Staging and image builds

- **Shared model queue.** The plan groups models under one step and indents their names. Worker
  launch appears as a substep when required. Use `-v` for journal details.
- **Image builds.** The plan shows one `lvx-auth` preparation step. Deployment determines the
  required architectures and uploads only missing or changed binaries.
- **Preview and resume.** Planning doesn't compile binaries or inspect S3 for them. Resuming a watch
  skips worker and binary preparation.

## Delete timing

| Resource                                | When deletion runs                                                              |
| --------------------------------------- | ------------------------------------------------------------------------------- |
| Key or endpoint                         | Before service changes                                                          |
| Image with no planned service reference | Before pending image builds, or after service work if no builds are pending     |
| Image still used by a service           | After service teardown                                                          |
| Model                                   | After service work and before late image cleanup                                |
| Network edge                            | Before recreation in the same deploy, otherwise after service and asset cleanup |
| Foundation                              | After dependent resources and the edge                                          |
| Project shell                           | After component deletions                                                       |

## Auth and routing barriers

- **Before service startup**, deploy synchronizes authentication when key or endpoint deletions
  require it. It can reconnect existing routes before services start.
- **During a [service cutover](../03-guides/endpoint-service-cutover.md)**, deploy saves the old
  target before any auth sync and keeps its policy active. It switches the listener only after the
  new instances confirm the required policy revision. A failed check leaves the listener unchanged.
- **After services**, deploy applies endpoint and key changes. HTTPS endpoints can enter
  [`WAITING` for DNS](../02-deployment/06-endpoints.md#resolve-a-waiting-status). Auth
  synchronization can also run on its own to reconcile state.

## Changing the order

For contributors, `internal/deploy/pipeline/sequence.go` defines the sequence used by the planner,
dry run, and deployment. `internal/deploy/orchestrator.go` binds the execution steps.

Preserve checkpoints, authentication checks, teardown dependencies, and detach behavior when
changing the sequence. Local previews and simulations can't verify live AWS outcomes.

## Project shell teardown

Run `lvx plan -v` to inspect the cleanup steps that follow component deletion.

- Drain staging workers and remove worker security groups and IAM roles.
- Remove staging log groups, ECR runtime cache repositories, and the pull-through rule.
- Empty and delete the project bucket.
- Delete the bootstrap CloudFormation stack, including its ECR repository creation template.

See [Project teardown](../02-deployment/12-project-teardown.md) to keep local files for an audit or
resume interrupted cleanup.
