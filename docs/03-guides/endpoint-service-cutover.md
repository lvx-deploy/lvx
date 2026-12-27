# Endpoint service cutover (blue/green URL)

Use `lvx endpoint edit` with `--service` to move an existing URL to a new service. Clients keep the
same hostname, path, and API keys.

**Plan for retries.** The authentication checks during cutover haven't been qualified under live
traffic. Keep the old service running until you've verified the new backend.

```mermaid
flowchart LR
    Client --> Endpoint[Existing endpoint and ALB listener rule]
    Key[Existing endpoint key] -. authorizes .-> Endpoint
    Endpoint -->|Before cutover| Old[Old service target group]
    Endpoint -->|After cutover| New[New service target group]
```

The arrows show the routes before and after the switch. The listener sends traffic to one target
group at a time.

## When to use it

- You've built a new image or want a different fleet instance type.
- You can run both services briefly and cover the [quota](aws-vcpu-limits.md) and cost of both
  fleets.
- You want to retire or [scale down](../02-deployment/10-scaling-services.md) the old service after
  the switch.

## What you can change on a deployed endpoint

Once the endpoint has a status in state, these rules apply to `lvx endpoint edit`.

| Flag                          | Effect                                                                                                              |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `--service`                   | Switch the load balancer to the new service's target group.                                                         |
| `--name`, `--desc`            | Update plan metadata.                                                                                               |
| `--require-auth`              | Change the authentication requirement on deployment.                                                                |
| `--hostname`, `--path-prefix` | Fixed after deployment. Create a [new endpoint](../02-deployment/06-endpoints.md) for a different hostname or path. |

### Before you switch

- **Old service.** It must have no other endpoints. While it retains the previous cutover policy,
  you can't route another endpoint to it.
- **Separate deployments.** Don't delete the old service or recreate the network edge in the same
  deployment as the cutover.
- **Systems Manager.** The new instances must be reachable through AWS Systems Manager. Bootstrap
  grants the automation role `ssm:SendCommand` and `ssm:GetCommandInvocation`. AWS doesn't support
  resource-level scoping for the latter, so that read permission can retrieve command results
  elsewhere in the account.

## Steps

This example creates `api-v2` and moves an existing endpoint to it. Use an image you've already
[added to the plan](../02-deployment/04-models-and-images.md).

1. **Deploy the replacement service.** Wait for `ACTIVE` and confirm that the new target group has
   healthy instances.

   ```bash
   lvx service add my-new-image-name-or-id --name api-v2
   lvx plan
   lvx deploy
   ```

2. **Change the existing endpoint.** Use a name, ID, or unique prefix. Avoid editing `service_id` by
   hand so the CLI can resolve references and record the planned change.

   ```bash
   lvx endpoint edit endpoint-name-or-id --service api-v2
   lvx plan
   ```

3. **Deploy the switch.** Check that the preview targets the intended service. Run `lvx deploy`. If
   authentication readiness fails, correct the error and retry before proceeding.
4. **Verify the public URL.** Use the existing key to send a request to your HTTPS hostname or test
   ALB URL. Confirm the new service handles it.
5. **Retire the old service.** When you're satisfied, scale it to zero in a separate deployment.

   ```bash
   lvx service edit my-old-service-name-or-id --min-instances 0 --max-instances 0
   lvx plan
   lvx deploy
   ```

   Once nothing references the old service, run `lvx service delete my-old-service-name-or-id` and
   deploy the deletion.

## Planner / deploy behavior

When state records the old target group, `lvx plan` shows `service: <old> -> <new>` on the endpoint
update.

1. LVX Deploy records the old service before synchronizing auth manifests. The new service requires
   a target group ARN in state for the endpoint update after the service phase.
2. Deploy publishes the endpoint policy to both services and verifies the new instances' loaded
   revision through Systems Manager.
3. **If verification fails, the listener stays unchanged.** After confirmation, deploy switches the
   listener and keeps the old policy on the old service until its removal.

[API keys](keys-and-auth.md) remain bound to the endpoint throughout the switch.

## Related

- [API keys and endpoint auth](keys-and-auth.md)
- [Reducing cost while keeping a project ready](../02-deployment/10-scaling-services.md)
- [Detach and resume deploy](deploy-resume.md)
