# 12. Project teardown

Use `lvx project delete --cascade` to plan removal of the whole project. Use
[component commands](#delete-components-individually) to remove only selected resources.

Check that you are in the correct project directory before planning any deletion.

- **Temporary shutdown.** To stop GPU instances and keep the deployment,
  [scale to zero](10-scaling-services.md#scaling-down).
- **Active deployment.** Staging jobs, image builds, and services still deploying can block
  deletion. Wait for them to finish or
  [cancel the staging or build worker](../03-guides/staging-and-image-build.md#cancel-in-progress-work).
- **Missing or unreliable project files.** To retire the entire deployment,
  [AWS project purge](../03-guides/aws-purge.md) can identify and remove discoverable resources
  directly in AWS.

## Delete the whole project

**Cascade deletion targets the project and all its deployed components.** Planning the deletion also
removes pending components that have no cloud state from the local plan.

```bash
lvx project delete --cascade
lvx plan
```

Check the project ID and every planned deletion. While project deletion is pending, you can plan
additional component deletions. To add, edit, rotate, or restore components,
[restore the project first](#restore-or-resume-a-deletion).

### Apply the deletion

Choose one command. **Successful project teardown removes the local plan and state by default.**

| Local files after teardown                                                                      | Command                         |
| ----------------------------------------------------------------------------------------------- | ------------------------------- |
| Remove `lvx-plan.yaml` and `lvx-state.yaml` after cleanup                                       | `lvx deploy`                    |
| Keep both files for a [post-teardown audit](11-audit-and-prune.md#audit-after-project-teardown) | `lvx deploy --keep-local-files` |

Both commands remove the project's AWS resources, including storage, workers, and bootstrap
infrastructure. See
[Deploy order](../05-references/plan-deploy-operation-order.md#project-shell-teardown) for the
sequence.

## Delete components individually

Plan deletion in dependency order, starting with the resources that use others.

**Key → endpoint → service → image**

Review the planned removal of the key, endpoint, and service before confirming.

```bash
lvx key delete key-name-or-id
lvx endpoint delete endpoint-name-or-id
lvx service delete my-api-name-or-id
lvx plan
lvx deploy
```

- **To include dependents automatically**, use `--cascade` with `lvx image delete`,
  `lvx service delete`, or `lvx endpoint delete`.
- **To keep the project**, stop here. Retained images, models, and network resources can still incur
  charges.

### Delete the remaining project

Without `--cascade`, `lvx project delete` blocks while deployed components remain. Deploy their
deletions first. Once they're gone, plan and review removal of the remaining project resources.

```bash
lvx project delete
lvx plan
```

[Apply the deletion](#apply-the-deletion) with the option that fits your audit requirements.

## Restore or resume a deletion

- **Before deployment**, run `lvx project restore` to cancel a pending project deletion. Restore
  each component separately, starting with the image, then the service, endpoint, and key. A
  component's `restore` command only cancels a pending deletion.
- **After AWS deletion starts**, rerun `lvx deploy` to finish or retry. Include `--keep-local-files`
  if you require a post-teardown audit.
- **If you detached during service deletion**,
  [finish the service deletions first](../03-guides/deploy-resume.md#finish-a-detached-project-teardown).
  Review and deploy the rest of the teardown afterward.
- **After a component is gone**, add it again if required. Restoring the plan cannot recreate a
  deleted AWS resource.

### If the project bucket isn't empty

Teardown removes current objects before deleting the S3 bucket. If versioning was enabled,
historical versions and delete markers can prevent bucket deletion.

1. Check for processes still writing to the bucket.
2. Inspect object versions and delete markers. Remove only data you no longer require.
3. Rerun the [deployment command](#apply-the-deletion) you chose for teardown.

## Verify cleanup

- In ECR, check that the project's cache repositories, pull-through rule, and repository creation
  template are gone. Use the
  [project prefix](../05-references/aws-resource-tagging.md#runtime-image-caches-in-ecr) to identify
  them.
- If you kept the local files,
  [audit for orphans](11-audit-and-prune.md#audit-after-project-teardown).
- Check your AWS account for remaining resources and charges.
