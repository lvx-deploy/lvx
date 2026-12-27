# AWS WAF on the project load balancer

Use AWS WAF to filter HTTP requests and limit traffic by client IP before it reaches your services.
The web access control list (ACL) attaches to the project's Application Load Balancer (ALB).

| Option                                                                         | When to use it                                                                     |
| ------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------- |
| [WAF managed by LVX Deploy](#option-a---waf-managed-by-lvx-deploy-recommended) | You want a project-specific ACL with a rate rule and AWS managed protections.      |
| [Manual WAF management](#option-b---manual-waf-management-console-or-iac)      | You require custom rules, a shared ACL, or control through infrastructure as code. |

**AWS charges for ACLs, rules, and requests.** Review the [costs](#cost-order-of-magnitude) and test
representative requests before enabling blocking rules.

## Option A - WAF managed by LVX Deploy (recommended)

Enable the [network edge](network-foundation-and-edge.md) first. For projects bootstrapped before
WAF support, rerun [`lvx project bootstrap`](aws-access-and-team-setup.md) or update IAM permissions
so the automation role can manage WAFv2.

```bash
lvx network edge waf enable
lvx plan
lvx deploy
```

Deployment creates a regional web ACL and associates it with the project ALB.

- **Rate rule.** The default is 2,000 requests per IP over five minutes. Set `--rate-limit` on
  `enable` to change it. The minimum is `100`.
- **Managed rules.** `AWSManagedRulesCommonRuleSet` filters common attacks and blocks large request
  bodies by default.
- **Ownership.** Resources carry `lvx-deploy:managed=true` and
  `lvx-deploy:project_id=<your project>`. Reconciliation can overwrite direct edits to the ACL.

The plan stores the rate limit from initialization, even when WAF is disabled. LVX Deploy rejects
`0` when reading or writing the plan. Here is the enabled configuration with the default rate.

```yaml
network:
  edge:
    enabled: true
    waf:
      enabled: true
      rate_limit_per_5_min: 2000 # change with --rate-limit on enable
```

### Diagnose a 403 on a chat request

The
[AWS managed rule](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-baseline.html)
`SizeRestrictions_BODY` can block a request before it reaches `lvx-auth`. A recorded test saw a
block at **exactly 8,192 bytes**.

- Measure the entire JSON body, including history, system instructions, and tool definitions.
- Check WAF rule metrics. A request can fit the model's context window and still exceed this rule's
  limit.
- Distinguish the size rule from the sidecar's 32 MiB request limit and the amount of the body WAF
  inspects. WAF inspects only the configured portion of oversized bodies.

### Allow larger requests on the root chat route

The `count` policy changes `SizeRestrictions_BODY` to Count and adds a rule that blocks matches
except on **exactly `POST /v1/chat/completions`**.

| Request                                                 | Effect of `count` on a size match                                                 |
| ------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `POST /v1/chat/completions`                             | Count the match. Rate limits and other managed rules can still block the request. |
| Custom prefix, trailing slash, different path or method | Keep blocking the match. Use a separate ACL for other exceptions.                 |

To enable the exception, run the following commands.

```bash
lvx network edge waf enable --chat-body-size-policy count
lvx deploy
```

To restore the default size block, use `strict`.

```bash
lvx network edge waf enable --chat-body-size-policy strict
lvx deploy
```

The plan stores this choice in `network.edge.waf.chat_body_size_policy`. Allow time for propagation,
then verify the active policy and check count metrics before relying on the change.

### Disable managed WAF

Deployment disassociates and deletes the ACL managed by LVX Deploy. It leaves independently created
ACLs in place.

```bash
lvx network edge waf disable
lvx deploy
```

## Option B - Manual WAF management (console or IaC)

### 1. Create a regional Web ACL

Choose **Regional** scope for the ALB and **Allow** as the default action. Configure individual
rules to count or block matches.

### 2. Add rules (typical starter set)

| Priority | Rule                                   | Purpose                                                                      |
| -------- | -------------------------------------- | ---------------------------------------------------------------------------- |
| 1        | Rate-based                             | Limit requests by IP over five minutes. Tune the threshold for your traffic. |
| 2        | `AWSManagedRulesCommonRuleSet`         | Filter common web exploits.                                                  |
| Optional | `AWSManagedRulesKnownBadInputsRuleSet` | Detect known malicious inputs such as Log4j probes.                          |

Start managed groups in Count mode to check for false positives before blocking.

### 3. Associate the Web ACL with your ALB

In **WAF & Shield**, open your web ACL and choose **Associated AWS resources**. Select the project
ALB, named like `lvx-<project>-…`.

To associate the web ACL using the AWS CLI, use its ARN and the load balancer ARN.

```bash
aws wafv2 associate-web-acl \
  --web-acl-arn 'my-web-acl-arn' \
  --resource-arn 'my-load-balancer-arn' \
  --region my-aws-region
```

### 4. Monitor and tune

- Review `BlockedRequests` and per-rule metrics in CloudWatch.
- Protect sensitive request data when viewing sampled requests.
- If legitimate requests are blocked, narrow the rule's scope or configure exclusions.

### Cost (order of magnitude)

Budget for monthly ACL and rule fees plus request inspection charges. Request volume can dominate at
high traffic levels. Check [AWS WAF pricing](https://aws.amazon.com/waf/pricing/) for your region.

## How WAF relates to lvx-auth

Use both layers for internet-facing GPU endpoints.

- **WAF** evaluates requests at the ALB using IP addresses and other rule conditions.
- **`lvx-auth`** enforces API keys, per-IP and per-key limits, request size, and concurrency on each
  service instance.

## Related

- [lvx-auth sidecar](../04-advanced/lvx-auth-sidecar.md)
- [Abuse and overload protection](abuse-protection.md)
- [Setup](aws-access-and-team-setup.md)
- [Documentation index](../index.md)
