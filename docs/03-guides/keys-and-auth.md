# API keys and endpoint auth

Endpoints require authentication by default. Give each client a separate key and send its token in
the `Authorization: Bearer <token>` header. Each key belongs to **one endpoint** for its lifetime.

- **AWS Secrets Manager** holds the token.
- **Project storage** holds a manifest for each service at `.lvx-deploy/auth/<service-id>.json`. It
  lists endpoint policies and references to active keys.
- **[`lvx-auth`](../04-advanced/lvx-auth-sidecar.md)** loads the manifest on each service instance,
  retrieves tokens from Secrets Manager, and checks requests before forwarding them to inference.

## Rate limits and abuse

| Request                  | Limits on each instance                                                                                            |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------ |
| Before Bearer validation | Per-IP pre-authentication limit                                                                                    |
| Invalid credentials      | Additional failed-authentication limit per IP                                                                      |
| Valid key                | Token bucket per key ID, configured with `--rate-limit` in requests per minute                                     |
| Anonymous endpoint       | Per-IP limit of 60 requests per minute by default. Set `--public-rate-limit` on endpoint add or edit to change it. |

**Scaling out can increase a key's total throughput.** Each instance enforces its own limits. See
[Abuse protection](abuse-protection.md) for shared IPs and [AWS WAF](aws-waf-edge.md) for filtering
at the load balancer.

With `--require-auth=false`, callers can use the endpoint without a token. Bearer checks and per-key
limits no longer apply.

## Commands

| Task                                 | Command                           |
| ------------------------------------ | --------------------------------- |
| Add a key to an endpoint in the plan | `lvx key add endpoint-name-or-id` |
| Change metadata or limits            | `lvx key edit key-name-or-id`     |
| Replace the token                    | `lvx key rotate key-name-or-id`   |
| Plan removal of the key and secret   | `lvx key delete key-name-or-id`   |
| Cancel a pending deletion            | `lvx key restore key-name-or-id`  |

You can identify an endpoint by ID, name, or unique prefix. To create a key along with an
authenticated endpoint, use `lvx endpoint add my-api-name-or-id --with-key`. Specify
`--with-key=team` to name it `team`.

Review with `lvx plan` and apply with `lvx deploy`. Deployment updates secrets and the relevant
service manifests. **Save newly issued tokens securely.** See [Keys](../02-deployment/07-keys.md)
for examples.

## What you can edit on a key

Before or after deployment, `lvx key edit` accepts three flags.

- `--name` changes the display name.
- `--desc` changes the description.
- `--rate-limit` updates the per-instance limit when you deploy.

None of these changes rotates the token.

## Why the endpoint is not reassignable

A key authorizes calls to one endpoint's hostname and path. Each service manifest combines the
endpoint's `require_auth` setting with its `ACTIVE` keys. Moving a key between endpoints would
change its authorization scope across those manifests.

There is no `--endpoint` flag on edit. Avoid changing `endpoint_id` in `lvx-plan.yaml` by hand. Use
explicit add and delete commands to keep access changes visible in the plan.

## Rotate vs edit vs new key

- **Suspected leak or scheduled rotation.** Run `lvx key rotate` with the key reference and deploy.
  The key ID and endpoint stay the same. Update clients with the new Bearer token.
- **New client limit or name.** Edit the existing key.
- **Different endpoint.** Create a separate key there. Delete the original key and deploy when the
  client no longer requires access to the old URL.

## Blue/green and keys

For a new service behind the same URL, keep the endpoint and keys. Use
`lvx endpoint edit <endpoint> --service <new-service>` and deploy. Follow
[Endpoint service cutover](endpoint-service-cutover.md) to verify the new service before retiring
the old one.

## Related

- [Usage logging by key ID](inference-usage-logging.md#querying-with-logs-insights)
- [Scaling to zero while retaining keys](../02-deployment/10-scaling-services.md#scaling-down)
- [When deployment updates authentication](../05-references/plan-deploy-operation-order.md#auth-and-routing-barriers)
