# lvx-auth sidecar

`lvx-auth` runs on each service instance between the Application Load Balancer (ALB) and the
inference runtime. It checks routes and API keys, limits requests, and caps concurrent work before
it reaches the GPU.

- To diagnose a rejected request, check [HTTP responses and limits](#limits-enforced).
- To test a policy without AWS, use [local file mode](#local-development).
- To manage keys in a project, see [API keys and endpoint auth](../03-guides/keys-and-auth.md).

## Request path (deployed)

```text
Client → ALB → security group → lvx-auth :8080 → inference :8000
```

For each inference request, `lvx-auth` runs these checks in order.

When usage logging is enabled, eligible requests receive a generated `X-Request-ID` response header.
The same identifier appears in the usage event. Health and bootstrap requests are excluded.

1. **Limit the body.** Reject a declared size over 32 MiB and cap reads for other requests.
2. **Match the route.** Check the hostname and path against the endpoint rules. An unknown route
   returns `401` without calling the runtime.
3. **Check the client IP.** Apply the per-IP rate limit before checking credentials.
4. **Authenticate the key.** On protected routes, compare `Authorization: Bearer <token>` with the
   endpoint's keys in constant time. Apply the per-key rate limit to the matching key ID.
5. **Forward the request.** Acquire an upstream slot and proxy the request. With
   [usage logging](../03-guides/inference-usage-logging.md) enabled, the sidecar can modify
   streaming requests to
   [ask the runtime for token counts](../05-references/inference-usage-log-reference.md#token-counts).

**Anonymous endpoints** (`--require-auth=false`) skip step 4. IP, body, and concurrency limits still
apply.

### Health and in-flight requests

- **`GET /health`** bypasses authentication. The sidecar checks upstream health, briefly caches the
  result, and returns `200` when healthy or `503` when unavailable. Change the path with
  `--health-path`.
- **`GET http://127.0.0.1:9199/metrics`** is an experimental, instance-local diagnostic in cloud
  mode. Read `chat_requests_in_flight` for the number of admitted `POST /v1/chat/completions`
  requests still being proxied, including streams. It excludes other routes and requests rejected
  before proxying.

If the loopback listener fails to start, inference continues. Treat the measurement as missing, not
zero. The telemetry worker publishes the [fleet metric](../03-guides/service-autoscaling.md)
separately.

## Configuration sources

The AWS launch image includes the binary and systemd unit. At boot, the instance writes
`/etc/lvx/auth.env` and starts `lvx-auth`.

| Mode       | Policy source                                                 | Where tokens come from   |
| ---------- | ------------------------------------------------------------- | ------------------------ |
| Cloud      | `.lvx-deploy/auth/<service-id>.json` in the project S3 bucket | AWS Secrets Manager      |
| Local file | JSON file selected by `--config` or `LVX_AUTH_CONFIG`         | Test-only `token` fields |

During **Sync service auth manifests**, deploy writes endpoint policies (`require_auth`), key IDs,
secret ARNs, rate limits, and usage logging settings. **Never put plaintext tokens in cloud
manifests.** The sidecar uses the AWS credential chain and instance role to read S3 and Secrets
Manager.

### Hot reload

`lvx-auth` loads the policy at startup. Running instances pick up changes in three ways.

- **Polling.** The default interval is `30s`. Set `LVX_AUTH_POLL_INTERVAL=0` to disable polling.
- **Deploy signal.** Deploy tries to signal instances through AWS Systems Manager when
  `ssm:SendCommand` is available. Instances that miss the signal rely on polling.
- **Manual reload.** Send `SIGHUP` or run `systemctl reload lvx-auth` if the unit supports it.

[Endpoint cutover](../03-guides/endpoint-service-cutover.md) checks the loaded revision at
`GET http://127.0.0.1:9199/auth-revision` on each cloud instance. If a key can't be resolved, the
sidecar drops that key, reports the revision as unavailable, and retries on the next poll.

After you deploy a [key rotation](../03-guides/keys-and-auth.md), switch clients to the new Bearer
token. Deployment updates Secrets Manager and rewrites the manifests.

## Limits enforced

**Limits apply per sidecar process.** With `N` instances, one key can reach roughly
`N × rate_limit_per_min` requests per minute if traffic spreads across the fleet.

| Response                    | What to check                | Default per instance                 |
| --------------------------- | ---------------------------- | ------------------------------------ |
| `401`                       | Host, path, and Bearer token | Protected routes require a valid key |
| `413`                       | Request body size            | 32 MiB on non-health paths           |
| `429`                       | IP or key rate limit         | See `error.type` below               |
| `503` with `Retry-After: 5` | All upstream slots are busy  | 32 concurrent requests               |

For a `429` response, use the JSON `error.type` to identify the exhausted token bucket.
`Retry-After` gives the estimated wait in seconds, up to 60.

| `error.type`                   | Limit                                  | Default per minute                              |
| ------------------------------ | -------------------------------------- | ----------------------------------------------- |
| `pre_auth_rate_limit_error`    | Per IP before authentication           | 300 on protected routes, 60 on anonymous routes |
| `failed_auth_rate_limit_error` | Missing or invalid Bearer token per IP | 30 failures, then `429` replaces `401`          |
| `rate_limit_error`             | Per authenticated key ID               | 60 for a new project key                        |

Set `public_rate_limit_per_min` on an anonymous endpoint or `rate_limit_per_min` on a key to
override the corresponding default.

The HTTP server allows 10 seconds to read headers, up to 1 MiB of headers, and 120 seconds of idle
time. The write timeout is `0` to allow long streams.

### Client IP behind the ALB

**Keep port 8080 behind a trusted reverse proxy.** A client that can supply its own forwarded
address can affect IP-based limits.

- **Cloud.** `LVX_TRUST_PROXY=1` in `/etc/lvx/auth.env` uses the first address in `X-Forwarded-For`.
  A missing or invalid first address falls back to `RemoteAddr`.
- **Local file.** The sidecar uses `RemoteAddr` unless you enable `LVX_TRUST_PROXY`.

### Environment variables (tuning)

Explicit flags override their corresponding environment variables.

| Variable                             | Default                    | Purpose                             |
| ------------------------------------ | -------------------------- | ----------------------------------- |
| `LVX_LISTEN`                         | `:8080`                    | Listen address (`--listen`)         |
| `LVX_UPSTREAM`                       | `http://127.0.0.1:8000`    | Inference URL (`--upstream`)        |
| `LVX_HEALTH_PATH`                    | `/health`                  | Health check (`--health-path`)      |
| `LVX_TRUST_PROXY`                    | Cloud on, file off         | Trust forwarded client IPs          |
| `LVX_PRE_AUTH_RATE_LIMIT_PER_MIN`    | `300`                      | Requests per IP on protected routes |
| `LVX_PUBLIC_IP_RATE_LIMIT_PER_MIN`   | `60`                       | Requests per IP on anonymous routes |
| `LVX_FAILED_AUTH_RATE_LIMIT_PER_MIN` | `30`                       | Failed Bearer checks per IP         |
| `LVX_AUTH_POLL_INTERVAL`             | `30s`                      | Reload interval (`--poll-interval`) |
| `LVX_AUTH_CONFIG`                    | Unset                      | File mode policy (`--config`)       |
| `LVX_BUCKET`, `LVX_SERVICE_ID`       | Set on the instance        | Locate the cloud manifest           |
| `LVX_REGION`                         | Falls back to `AWS_REGION` | Cloud region (`--region`)           |

## Local development

Save this test policy as `auth.json` in the checkout root. Use dummy tokens only. File mode ignores
keys without a nonempty `token`.

```json
{
  "endpoints": [
    {
      "endpoint_id": "local",
      "path_prefix": "/",
      "require_auth": true,
      "keys": [
        { "key_id": "demo", "token": "local-test-only", "rate_limit_per_min": 60 }
      ]
    }
  ]
}
```

Build the sidecar and bind it to loopback. The default upstream is `http://127.0.0.1:8000`.

```bash
go build -o lvx-auth ./cmd/lvx-auth
./lvx-auth --listen 127.0.0.1:8080 --config ./auth.json
```

In another terminal, send a request without a key. Expect `401` even if the runtime isn't running.

```bash
curl -i http://127.0.0.1:8080/v1/models
```

With a compatible runtime running on port 8000, supply the test token to forward the request.

```bash
curl -i -H 'Authorization: Bearer local-test-only' http://127.0.0.1:8080/v1/models
```

## What lvx-auth does not do

- **Edge protection.** Use network controls for large traffic floods and
  [AWS WAF](../03-guides/aws-waf-edge.md) for HTTP filtering at the ALB.
- **Fleet-wide quotas.** Each instance tracks its own IP and key limits.
- **Analytics or billing.** Optional usage logs send request metadata to your CloudWatch account.
  The sidecar doesn't send usage data to LVX Deploy.

## Related

- [API keys and endpoint auth](../03-guides/keys-and-auth.md) covers creation, rotation, and rate
  limits.
- [Abuse, overload, and DDoS protection](../03-guides/abuse-protection.md) includes an operator
  checklist.
- [AWS WAF on the load balancer](../03-guides/aws-waf-edge.md) explains edge rate limits.
- [Inference usage logging](../03-guides/inference-usage-logging.md) covers retention and CloudWatch
  queries.
- [Inference usage log reference](../05-references/inference-usage-log-reference.md) lists event
  fields and failure categories.
- [AWS access and team setup](../03-guides/aws-access-and-team-setup.md) covers profiles and
  bootstrap access.
