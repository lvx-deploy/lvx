# 02. Bootstrap the project

Run `lvx project bootstrap` to bind your local project to an AWS account and set up the roles LVX
Deploy uses to manage resources.

## Sign in and bootstrap

Bootstrap requires
[CloudFormation, IAM, and ECR permissions](../01-getting-started/01-aws-setup.md#5-confirm-permissions).
If your organization restricts those permissions, ask an AWS administrator to run bootstrap.

For IAM Identity Center, sign in with the profile you chose during initialization. Check that the
returned `Account` matches the account you intend to use.

```bash
aws sso login --profile my-aws-profile
aws sts get-caller-identity --profile my-aws-profile
```

From the project directory, create the AWS resources and verify access.

```bash
lvx project bootstrap
lvx preflight
```

## What bootstrap sets up

1. **Automation role.** The role trusts the project's authorized operators. `lvx preflight` and
   `lvx deploy` assume it to check and manage project resources.
2. **ECR repository creation template.** ECR uses the template when creating repositories for the
   [runtime image cache](../03-guides/staging-and-image-build.md#runtime-image-caching).

Workers and services use separate roles. Review the generated permissions and trust policies against
your organization's requirements.

## When to run bootstrap again

Rerun `lvx project bootstrap` when you change operator roles or the CLI requires an updated IAM
template. See [AWS access and team setup](../03-guides/aws-access-and-team-setup.md) for profile and
role issues.

Next, [configure credentials](03-credentials.md) for the image build.
