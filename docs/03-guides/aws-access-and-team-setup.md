# AWS access and team setup

For a [solo deployment](../01-getting-started/03-quick-start.md), bootstrap detects your current IAM
or IAM Identity Center role. For a shared project, specify which operators can assume the automation
role.

## Concepts (quick)

| Setting or role                     | Purpose                                                                            |
| ----------------------------------- | ---------------------------------------------------------------------------------- |
| `profile`                           | Selects a local AWS login, such as `lvx-dev`.                                      |
| `account_id`                        | Records the project's AWS account in `lvx-state.yaml`.                             |
| `operator_roles`                    | Lists the IAM role or user ARNs trusted by the project automation role.            |
| `LvxDeployAutomationRole`           | Lets `lvx preflight` and `lvx deploy` check and manage project resources.          |
| `LvxDeploySessionRole`              | Provides SSM shell access through `LvxDeploySessionProfile` and denies IAM access. |
| `lvx-{project-id}-srv-{service-id}` | Grants a service's EC2 instances their workload permissions.                       |

See the [shared plan](../examples/plan-team.yaml) and [local profile](../examples/local.yaml)
examples.

## Team setup

**Experimental.** The team workflow hasn't been validated end to end with multiple AWS identities.
Verify access in your account before relying on it.

One person with [bootstrap permissions](../01-getting-started/01-aws-setup.md#5-confirm-permissions)
sets up the project. Other operators require both the automation role's trust and the relevant AWS
permissions.

| Task                                            | Permissions on the operator identity                                |
| ----------------------------------------------- | ------------------------------------------------------------------- |
| Assume the project automation role              | `sts:AssumeRole` on that role                                       |
| Identify an assumed IAM or Identity Center role | `iam:GetRole`                                                       |
| Resolve instance options during `lvx image add` | `ec2:DescribeInstanceTypes` and `ec2:DescribeInstanceTypeOfferings` |

### Coordinate plan and state

**Only one operator should manage a project at a time**, including while detached work runs in AWS.
The mutation lock covers a single project directory. It can't coordinate machines or detect stale
copies.

1. Agree who owns the next operation. Get the latest `lvx-plan.yaml` and `lvx-state.yaml` from your
   shared source.
2. [Resume any unfinished work](deploy-resume.md) before making unrelated changes. Stop if copies of
   state conflict. Never guess which state to use.
3. Share both updated files before handing off the project, even after a failure or detach. Commit
   both if you use version control. Keep `.lvx-deploy/local.yaml` private and uncommitted.

### 1. AWS admin (Identity Center)

1. Create or choose a permission set such as `LvxDeployProjectEditors`.
2. Assign team members to that permission set in the target account.
3. Give the project lead the **IAM role ARN** associated with each permission set.

### 2. Project lead

Repeat `--operator-role` for each authorized role. The plan stores the list in
`provider.aws.operator_roles`.

1. For a new project, initialize the plan with the shared roles.

   ```bash
   lvx project init --name team-project --region my-aws-region \
     --operator-role 'my-editor-role-arn' \
     --operator-role 'my-admin-role-arn'
   ```

   For an existing project, edit the role list instead.

   ```bash
   lvx project edit \
     --operator-role 'my-editor-role-arn' \
     --operator-role 'my-admin-role-arn'
   ```

2. Review and share `lvx-plan.yaml`. Set `AWS_PROFILE` for bootstrap if the project has no
   [profile override](#profile-resolution).

   ```bash
   aws sso login --profile my-aws-profile
   export AWS_PROFILE=my-aws-profile
   lvx project bootstrap
   ```

3. Share the resulting `lvx-state.yaml` with the plan.

### 3. Team members (day to day)

1. Get the latest project files and confirm you have exclusive access for this operation.
2. Sign in with a local profile that uses an authorized permission set and
   [configure it for the project](#profile-resolution).

   ```bash
   aws sso login --profile my-aws-profile
   ```

3. Run preflight. Check **Operator Access** for your login and **Operator Role Config** for
   differences between plan and state. Review the plan before confirming deployment.

   ```bash
   lvx preflight
   lvx plan
   lvx deploy
   ```

4. Share the updated plan and state before handing off. Rerun bootstrap only when operator roles or
   the IAM template require an update.

### If preflight fails Operator Access

- Run `aws sts get-caller-identity --profile my-aws-profile` to verify the account and role.
- Compare the role with `operator_role_arns` in state. Ask the AWS administrator for the matching
  permission set.
- If the team changed the role list in the plan, have the project lead rerun bootstrap.

## Profile resolution

LVX Deploy uses the first configured profile in this order.

1. `profile` in `.lvx-deploy/local.yaml` (private, ignored by Git)
2. `provider.aws.profile` in `lvx-plan.yaml`
3. The `AWS_PROFILE` environment variable

Selecting a profile chooses your login. AWS evaluates the role's trust policy and your permissions
separately.

## Troubleshooting

| Symptom                       | What to check                                                                                                         |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| Deploy role assumption failed | Verify the [operator identity](#if-preflight-fails-operator-access) and its permission to assume the automation role. |
| Operator Role Config `WARN`   | Compare planned `operator_roles` with state. Rerun bootstrap after correcting the plan.                               |
| Operator Access `SKIP`        | State lacks `operator_role_arns`. Rerun bootstrap.                                                                    |
| Wrong AWS account             | Use a profile matching `account_id` in state. Initialize a separate project for another account.                      |
