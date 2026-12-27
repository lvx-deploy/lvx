# 11. Audit and prune

Run `lvx project audit` from the project directory to find orphaned AWS resources. An orphan is a
resource that belongs to this project but no longer matches `lvx-state.yaml`, for example after an
interrupted teardown.

| What you want to remove                                  | Where to start                                                |
| -------------------------------------------------------- | ------------------------------------------------------------- |
| Orphans from the current project                         | [Audit](#lvx-project-audit), then [prune](#lvx-project-prune) |
| Resources still tracked in state                         | [Delete components or the project](12-project-teardown.md)    |
| An entire deployment with lost or unreliable local files | [AWS project purge](../03-guides/aws-purge.md)                |

## `lvx project audit`

Scan for orphans before deleting anything.

```bash
lvx project audit
```

- **Scope.** The scan covers the current project only. It finds most resources by their
  [managed and project ID tags](../05-references/aws-resource-tagging.md).
- **Exclusions.** Audit and prune skip runtime caches. The
  [ECR lifecycle policy](../03-guides/staging-and-image-build.md#runtime-image-caching) expires
  cached images automatically.
- **Results.** If the report says `CLEAN`, there's nothing to prune. Otherwise, review each resource
  and note the component IDs you want to target.

## `lvx project prune`

**Prune deletes AWS resources after confirmation.** Check the preview and confirm only if every
listed resource can be removed.

Use the full component ID from the audit report to limit deletion to that component's orphans.

```bash
lvx project prune --component-id my-full-component-id
```

To review and remove all identified orphans for this project, omit the filter instead.

```bash
lvx project prune
```

After either command, run `lvx project audit` again to check for remaining orphans.

## Audit after project teardown

Successful project teardown removes the automation role and normally deletes the local plan and
state. **Use `--keep-local-files` on the deployment that completes teardown** to run an audit
afterward.

Only use this sequence if you intend to delete the whole project. Review the
[teardown plan](12-project-teardown.md#delete-the-whole-project) before confirming.

```bash
lvx project delete --cascade
lvx plan
lvx deploy --keep-local-files
```

Once teardown succeeds, run `lvx project audit` in the same directory. Keep the files until the
report says `CLEAN`.

### Which credentials does the scan use?

- **Teardown complete.** When retained state confirms cleanup, audit and prune use your configured
  operator credentials. Use a non-root identity in the AWS account recorded in state. Audit requires
  read permissions. Prune also requires permission to delete the identified resources.
- **Teardown incomplete.** The automation role is still required if any component, network, storage,
  credential, worker, or bootstrap state remains.
