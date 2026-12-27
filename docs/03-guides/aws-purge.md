# AWS purge

Use `lvx aws purge` to retire an entire deployment when its local plan or state is lost or
unreliable. It identifies resources directly in AWS and doesn't reconstruct project files.

**Deletion is permanent.** Missing files alone don't establish that a deployment is abandoned.

- For a project with reliable local files, use
  [Project teardown](../02-deployment/12-project-teardown.md).
- To remove only orphaned resources, use [Audit and prune](../02-deployment/11-audit-and-prune.md).

## Identify the target and authenticate

Purge selects the target independently of your working directory.

| Flag            | Target                                                                                                                |
| --------------- | --------------------------------------------------------------------------------------------------------------------- |
| `--account-id`  | Expected 12-digit AWS account ID                                                                                      |
| `--region`      | Project region                                                                                                        |
| `--project-id`  | Project ID from [resource tags](../05-references/aws-resource-tagging.md), resource names, or the project bucket name |
| `--aws-profile` | Your operator's AWS profile                                                                                           |

Purge uses your operator credentials directly, even after the automation role is gone.

- **Preview.** Discovery requires read permissions.
- **Deletion.** Purge also requires delete permissions for the resources involved, including IAM and
  bootstrap resources. Destructive runs reject AWS root credentials.
- **Profile.** Pass `--aws-profile` explicitly or the standard AWS SDK credential chain applies.
  Purge ignores [local project profile settings](aws-access-and-team-setup.md#profile-resolution).

For AWS SSO, sign in and check the account before scanning.

```bash
aws sso login --profile my-aws-profile
aws sts get-caller-identity --profile my-aws-profile
```

Confirm the returned account matches your target. Pass the same profile to purge even after signing
in.

## Preview the resources

Start with a read-only inventory.

```bash
lvx aws purge \
  --account-id my-aws-account-id \
  --aws-profile my-aws-profile \
  --region my-aws-region \
  --project-id my-project-id \
  --dry-run
```

1. Verify the account, region, and project ID. Purge checks the resolved account before scanning.
2. Review candidates in dependency order. Discovery uses ownership evidence such as managed and
   project tags, recognized names, and ECR runtime cache prefixes.
3. Confirm that the deployment is no longer required. An empty inventory can miss resources without
   recognizable ownership evidence.

## Review and confirm deletion

**Review what you could lose before removing `--dry-run`.**

- **Compute and networking.** Purge terminates Auto Scaling groups and instances. It can revoke
  security group references and remove load balancers with their default listeners.
- **Data and storage.** Purge can permanently delete model data, the project bucket, object
  versions, delete markers, secrets, logs, AMIs, snapshots, and volumes.
- **ECR.** Purge can remove cache repositories, pull-through rules, and project-owned repository
  creation templates.
- **IAM and bootstrap.** Role cleanup detaches managed policies and removes inline policies and
  project-owned instance profiles. Deleting the bootstrap stack removes its verified IAM resources.

Run the command again without `--dry-run` to review a fresh inventory.

```bash
lvx aws purge \
  --account-id my-aws-account-id \
  --aws-profile my-aws-profile \
  --region my-aws-region \
  --project-id my-project-id
```

Type the **exact project ID** to confirm. In automation, `--yes` or `-y` skips the prompt. The
account, project ID, region, and ownership checks remain mandatory.

Failed discovery or unclassified resources block deletion. Purge checks the inventory again after
confirmation and before each deletion. Unexpected changes require a new review.

## Wait for completion or retry

- **Deletion pending.** Purge waits up to 30 minutes for each asynchronous deletion, rechecking
  inventory while it waits. It continues automatically on completion.
- **Error, timeout, interruption, or changed inventory.** Inspect the report if available, resolve
  the blocker, then rerun purge. Each run reviews the remaining resources from scratch. Completed
  deletions stay in effect.
- **Final scan complete.** Check AWS for remaining charges and
  [search manually](../05-references/aws-resource-tagging.md#search-manually-with-aws-resource-explorer)
  for resources outside the supported types, region, or ownership checks.

## Find or keep the report

Purge writes a unique JSONL report to `~/.lvx-deploy/purge/` after confirmation and before the first
deletion. This directory is separate from the project's local `.lvx-deploy/` directory.

- **Find it.** The CLI prints the absolute path and includes it in subsequent errors.
- **No report.** Dry runs, empty inventories, and declined confirmations create none.
- **Retention.** Reports persist after success or failure with no automatic expiry. Remove them when
  you no longer require the history. Retries work without previous reports.

## Flags

| Flag            | Purpose                                              |
| --------------- | ---------------------------------------------------- |
| `--account-id`  | Required expected 12-digit AWS account ID.           |
| `--aws-profile` | Optional operator profile.                           |
| `--region`      | Required AWS region to inspect or purge.             |
| `--project-id`  | Required project ID to inspect or purge.             |
| `--dry-run`     | Preview resources without confirmation or deletion.  |
| `--yes`, `-y`   | Skip the interactive project-ID confirmation prompt. |

`--dry-run` cannot be combined with `--yes`/`-y`. Use `lvx aws purge --help` for the flags in your
installed version.
