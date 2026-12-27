# Abuse, overload, and DDoS protection

Keep authentication enabled on internet-facing GPU endpoints. Use AWS edge controls to filter
traffic before it reaches the fleet and `lvx-auth` to limit work on each instance.

## Layers (mental model)

```mermaid
flowchart LR
    Client --> ALB[ALB]
    WAF[Optional WAF] -. protects .-> ALB
    ALB -->|Security groups allow port 8080| Auth[lvx-auth on service instance]
    Auth -->|localhost:8000| VLLM[vLLM]
    S3[Service auth manifest in S3] -. policy and secret ARNs .-> Auth
    Secrets[Secrets Manager] -. key tokens .-> Auth
```

- **At the AWS edge**, the Application Load Balancer (ALB) distributes requests. AWS Shield Standard
  protects eligible resources against large network floods. Optional [AWS WAF](aws-waf-edge.md)
  filters HTTP requests at the ALB.
- **On each instance**, [`lvx-auth`](../04-advanced/lvx-auth-sidecar.md) checks the route and
  credentials before forwarding work to vLLM. It reads endpoint policies and
  [key references](keys-and-auth.md) from the S3 manifest and fetches tokens from Secrets Manager.

## lvx-auth sidecar summary

| Check                        | Default behavior per instance                                     |
| ---------------------------- | ----------------------------------------------------------------- |
| Before authentication        | Limit each IP to 300 requests per minute on authenticated routes. |
| Failed Bearer authentication | Apply a separate limit of 30 failures per minute per IP.          |
| Valid API key                | Apply the key's configured rate limit.                            |
| Anonymous route              | Limit each IP to 60 requests per minute unless overridden.        |
| Inference workload           | Cap request size and concurrent work. Check local health.         |

See [Sidecar controls](../04-advanced/lvx-auth-sidecar.md) for defaults, `Retry-After` responses,
header timeouts, and environment variables.

## AWS and network (operator responsibility)

- **Security groups.** Keep inference ports reachable through the load balancer. Avoid direct public
  access to instances.
- **Edge filtering.** Enable WAF with `lvx network edge waf enable` and deploy, or associate your
  own web ACL. Review [WAF rules and costs](aws-waf-edge.md) first.
- **Private access.** If only your team requires access, evaluate network controls such as a VPN, an
  internal load balancer, or an IP allowlist separately.

LVX Deploy leaves ALB access logs and WAF off by default. It doesn't configure Shield Advanced.

## Limits and scaling

- **Multiple instances.** Each instance has its own rate limits. Scaling out can increase total
  throughput for a key. LVX Deploy has no fleet-wide per-key quota. A WAF rule based on IP addresses
  also can't enforce a per-key quota.
- **Shared IP addresses.** Clients behind the same NAT gateway or corporate proxy share
  pre-authentication and failed-authentication limits. Check how many clients share an IP before
  lowering either limit.
- **Streaming.** The sidecar uses `WriteTimeout = 0` to allow long streams. Configure client, load
  balancer, and runtime limits to handle stalled responses.

## Recommendations by exposure

### Authenticated production endpoint (default)

- [ ] Set `--rate-limit` for each key and
      [rotate keys that may have leaked](keys-and-auth.md#rotate-vs-edit-vs-new-key).
- [ ] Keep [usage logging](inference-usage-logging.md) enabled. Watch CloudWatch for spikes in
      `unauthorized` or `rate_limited` events. Use
      [metric filters](../05-references/inference-usage-log-reference.md#cloudwatch-metric-filters-for-abuse-signals)
      to set up alarms.
- [ ] Add WAF rate rules at the load balancer and test them against representative traffic.

### Public endpoint (`--require-auth`: `false`)

**Anonymous callers can consume GPU capacity.** Use `--require-auth=false` only when you intend to
allow that access. Public routes retain per-IP limits and skip key checks. Use `--public-rate-limit`
to adjust the default.

### Cost and idle capacity

[Scale to zero or remove the edge](../02-deployment/10-scaling-services.md) to reduce idle costs.
Review access controls again before restoring traffic.
