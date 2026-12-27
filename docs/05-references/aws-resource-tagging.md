# AWS resource tagging

Use the project ID tag to find most resources that LVX Deploy manages. Preserve the tags when
working in the AWS console or with other tools. LVX Deploy uses them to discover resources, resume
work, and [identify orphans](../02-deployment/11-audit-and-prune.md).

## Standard tags

Tag names start with `lvx-deploy:`. The tags available depend on the resource and the information
LVX Deploy has when it creates it.

| Tag                         | Meaning                                          | Example                                       |
| --------------------------- | ------------------------------------------------ | --------------------------------------------- |
| `lvx-deploy:managed`        | Marks a resource managed by LVX Deploy.          | `true`                                        |
| `lvx-deploy:project_id`     | Identifies the owning LVX Deploy project.        | `prj-1234`                                    |
| `lvx-deploy:component`      | Identifies the component kind.                   | `service`                                     |
| `lvx-deploy:<component>_id` | Identifies the component when an ID is supplied. | `lvx-deploy:service_id=srv-1234`              |
| `lvx-deploy:resource`       | Describes the resource's role.                   | `security_group`, `listener_rule`, `snapshot` |

For example, a service security group carries the project ID, `component=service`, the service ID,
and `resource=security_group`. Some resources also have an AWS `Name` tag for display.

### Tags by resource

The table omits the `lvx-deploy:` prefix. Tags contain metadata only. Credentials and API tokens
live in Secrets Manager.

| Resource                  | Additional tags or behavior                                                                                                                        |
| ------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| Network                   | `network_id` usually matches the project ID. `scope` and `index` can distinguish resources.                                                        |
| Project bucket            | `project_id` identifies the owning project.                                                                                                        |
| Auto Scaling group        | Service tags propagate to instances at launch.                                                                                                     |
| Endpoint                  | May include `service_id`. ACM certificates can include `hostname`.                                                                                 |
| AMI or snapshot           | `image_id` identifies the build. A `fingerprint` may help check build readiness.                                                                   |
| Staging and build workers | Workers and related resources use `lifecycle=ephemeral`. Image workers also carry `image_id`.                                                      |
| Secrets                   | `secret_type` is `api_key`, `docker_hub`, or `hugging_face`. API keys may include `endpoint_id`. Docker Hub secrets include `docker_hub_username`. |

## Coverage and exceptions

Check the actual resource before using tags for inventory or cost allocation.

- **Bootstrap CloudFormation stack.** Includes project and component tags but no component ID.
- **Staging log groups created by LVX Deploy.** Currently carry only `lvx-deploy:managed=true`.
- **Resources created by AWS services.** Tag support and coverage vary by resource type.

## Runtime image caches in ECR

**Reserve `lvx-deploy/<project-id>/rt/` for LVX Deploy.** Project teardown deletes every repository
under that prefix.

ECR's repository creation template leaves AWS resource tags unset. LVX Deploy identifies cache
repositories by prefix. For example, `docker.io/vllm/vllm-openai` becomes
`lvx-deploy/prj-1234/rt/vllm/vllm-openai`.

Use the ECR console or [purge preview](../03-guides/aws-purge.md#preview-the-resources) to inspect
repositories. See
[Runtime image caching](../03-guides/staging-and-image-build.md#runtime-image-caching) for
expiration and reuse.

## Search manually with AWS Resource Explorer

1. Choose a view that includes tags and covers the account and regions you want to inspect. For
   cross-region searches, choose a view in the aggregator index region.
2. Search for the project tag using the project ID from `lvx-plan.yaml`.

```text
tag:lvx\-deploy\:project_id=my\-project\-id
```

For a single service, use `tag:lvx\-deploy\:service_id=my\-service\-id`. Keep the backslashes to
match literal hyphens and colons. See the
[AWS query syntax reference](https://docs.aws.amazon.com/resource-explorer/latest/userguide/using-search-query-syntax.html).

### If a resource is missing

- Check the view, indexed regions, supported resource types, permissions, and indexing status. See
  [AWS search troubleshooting](https://docs.aws.amazon.com/resource-explorer/latest/userguide/troubleshooting_search.html).
- Resource Explorer doesn't index IAM resource tags.
- A project tag query misses resources without that tag, including ECR runtime caches.

## Audit and existing resources

**Search results include resources still in use.** Review state before deleting anything.

- Run `lvx project audit` to find supported resources in this project that no longer match state.
  Check the results before [pruning](../02-deployment/11-audit-and-prune.md).
- Preserve the managed and project ID tags. Missing or changed tags can prevent discovery or
  ownership checks. Copying them onto unrelated resources can make those resources appear to belong
  to the project.
- To retire the whole deployment when local files are unreliable, use
  [AWS project purge](../03-guides/aws-purge.md) with the account, region, and project ID. Resources
  without recognizable ownership evidence can escape discovery.
