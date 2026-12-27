# 01. Initialize a project

Each project targets one AWS account and region. Use a separate project to deploy to a different
account or region.

## Create the local plan

Start in a new project directory. A release build includes `lvx-auth`, so the directory can be
anywhere. For a [development build](../04-advanced/build-from-source.md#build-a-development-binary),
create it under `.lvx-deploy/` in the LVX Deploy checkout so the CLI can build `lvx-auth`.

The region determines where resources are deployed and which
[vCPU quotas](../03-guides/aws-vcpu-limits.md) apply. The profile selects your
[local AWS credentials](../01-getting-started/01-aws-setup.md#3-configure-an-aws-profile).

```bash
lvx project init --name my-project --region my-aws-region --aws-profile my-aws-profile
lvx plan
```

## Review the project files

Initialization writes the plan and network defaults locally. It creates no AWS resources.

- `lvx-plan.yaml` contains the desired configuration, including the profile name you supplied.
  Review it before committing it under your team's access policy.
- `.lvx-deploy/local.yaml` can
  [override the profile](../03-guides/aws-access-and-team-setup.md#profile-resolution) on your
  machine. Keep this optional file private and out of version control.

For a shared project,
[configure operator roles](../03-guides/aws-access-and-team-setup.md#team-setup) before continuing.

Next, [bootstrap the project](02-project-cloud-bootstrap.md) to connect it to AWS.
