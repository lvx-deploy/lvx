# 01. AWS setup

Choose the AWS account and region where you'll deploy, then verify access and GPU quota.
**Deployments create billable resources in that account.**

## 1. Choose an account and region

- Record the **account ID** so you can verify it after signing in.
- Use the same **region** for quota checks and project initialization.

## 2. Install the AWS CLI

Follow the
[AWS CLI installation instructions](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html).
Check that your terminal prints the installed version.

```bash
aws --version
```

## 3. Configure an AWS profile

For interactive use, set up an IAM Identity Center profile. If your organization manages access, ask
your administrator for the Identity Center details, account, and role.

```bash
aws configure sso
```

Follow the
[AWS configuration prompts](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sso.html)
and save the profile name. You'll use it for sign-in and project initialization.

For other AWS SDK credential sources, including role credentials for CI, see
[AWS access and team setup](../03-guides/aws-access-and-team-setup.md).

## 4. Sign in and verify your account

```bash
aws sso login --profile my-aws-profile
aws sts get-caller-identity --profile my-aws-profile
```

Check that `Account` in the output matches the account ID from step 1 before continuing.

## 5. Confirm permissions

The person running `lvx project bootstrap` requires permissions for three AWS services.

- **CloudFormation** to manage the bootstrap stack.
- **IAM** to create the project's roles.
- **ECR** to manage the repository creation template for the
  [runtime image cache](../03-guides/staging-and-image-build.md#runtime-image-caching).

The template includes a lifecycle policy, so AWS also checks `ecr:CreateRepository` and
`ecr:PutLifecyclePolicy`. On first use, ECR can create the shared `AWSServiceRoleForECRTemplate`
role.

If your organization restricts these actions, ask your AWS administrator to run bootstrap. See
[AWS template permissions](https://docs.aws.amazon.com/AmazonECR/latest/userguide/repository-creation-templates-create.html)
and [operator roles and permissions](../03-guides/aws-access-and-team-setup.md#team-setup).

## 6. Check your GPU quota

The quick start's default `g5.xlarge` requires **4 available vCPUs** beyond what the account already
uses in that region. The first image build and service use those vCPUs at different times.

1. Open [EC2 Service Quotas](https://console.aws.amazon.com/servicequotas/home/services/ec2/quotas)
   and select your project region.
2. Find **Running On-Demand G and VT instances** and check the **applied** quota.
3. Subtract current usage from the applied quota. If fewer than 4 vCPUs remain, request an increase.
   Enter the new **total** quota, including existing usage.
4. Wait for AWS to approve and apply any increase before deploying.

Quota doesn't reserve capacity. AWS must also offer the instance type in your region and have
capacity at launch.

For a different GPU, check
[tested model and GPU combinations](../05-references/tested-deployments.md). See
[AWS vCPU limits](../03-guides/aws-vcpu-limits.md) to account for larger instances, concurrent
workloads, or separate model staging.

## Ready for the next step

Continue to [Install the LVX Deploy CLI](02-install-lvx-deploy-cli.md). You can install it while a
quota increase is pending.
