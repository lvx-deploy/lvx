# 06. Endpoints

When you deploy an endpoint, LVX Deploy configures the project's internet-facing Application Load
Balancer (ALB) to route requests to a [service](05-services.md). You can route multiple endpoints to
the same service.

## Prepare the network and access

Project initialization sets defaults for the network foundation, including the VPC, subnets, and
security groups. Endpoints also require the
[network edge](../03-guides/network-foundation-and-edge.md), which provides the load balancer and
supports optional AWS WAF protection.

If the edge isn't in your plan yet, add it before the endpoint.

```bash
lvx network edge add
```

Choose either HTTP or HTTPS below.

- **Authentication is on by default.** Add a [key](07-keys.md) before deploying or include
  `--with-key` in the endpoint command to create one alongside it.
- **Anonymous access.** Use `--require-auth=false` only if you intend to let anyone call the
  endpoint.
- **Routing.** Set `--path-prefix` if you require a custom path. After deployment, changing the path
  or hostname requires a new endpoint.

## HTTP without a custom hostname

**HTTP exposes API keys and requests in transit.** Use this option only for non-sensitive tests. The
default ALB hostname supports HTTP only and requires no DNS setup.

```bash
lvx endpoint add my-api-name-or-id --name public-api
```

For sensitive or production traffic, use a custom HTTPS hostname instead.

## HTTPS with a custom hostname

Use a hostname whose public DNS records you control.

```bash
lvx endpoint add my-api-name-or-id --name public-api --hostname your-api-hostname.example.com
```

## Deploy the endpoint

Both examples update the local plan. Add a [key](07-keys.md) if required, then review and deploy the
changes together.

```bash
lvx plan
lvx deploy
```

For HTTPS, LVX Deploy requests an AWS Certificate Manager (ACM) certificate and configures the load
balancer. **You create the DNS records** at your DNS provider.

### Resolve a `WAITING` status

Follow the prompt for the current step. An existing certificate or correct DNS records can let
deployment skip a wait.

1. **Validate the certificate (`DNS_VALIDATION`).** Add the validation CNAME printed by the CLI to
   prove domain ownership. If ACM hasn't supplied it yet, wait about 30 seconds and run `lvx deploy`
   again.
2. **Wait for issuance.** Run `lvx deploy` after adding the record. If validation is still pending,
   check the record, allow time for propagation, and rerun the command. Keep this CNAME for renewal.
3. **Route API traffic (`ENDPOINT_DNS`).** Add a second CNAME from your endpoint hostname to the ALB
   DNS name printed by the CLI. Check for conflicting records and whether your provider expects the
   full hostname or a name relative to the DNS zone.
4. **Verify routing.** Run `lvx deploy` again. If the hostname doesn't resolve to the load balancer
   yet, allow time for propagation and retry. Once the endpoint is `ACTIVE`, use its `https://` URL
   with a deployed key.

To change the backend while keeping the URL and keys, see
[Endpoint service cutover](../03-guides/endpoint-service-cutover.md). Before serving production
traffic, review [Abuse protection](../03-guides/abuse-protection.md).
