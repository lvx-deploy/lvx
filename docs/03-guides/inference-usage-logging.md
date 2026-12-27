# Inference usage logging

Use CloudWatch Logs Insights to see which API keys send requests, how long responses take, and how
many tokens the runtime reports. Usage logging is **on by default with seven days of retention**.

The [`lvx-auth` sidecar](../04-advanced/lvx-auth-sidecar.md) writes one structured event per
completed inference request. The CloudWatch agent ships events to a dedicated log group in your AWS
account. No events go to LVX Deploy infrastructure.

## Quick start

Choose a setting on `lvx service add` or `lvx service edit`. CloudWatch ingestion and storage
charges apply.

| Goal                   | Example                                                     |
| ---------------------- | ----------------------------------------------------------- |
| Use the defaults       | `lvx service add image-name-or-id`                          |
| Keep logs for 30 days  | `lvx service add image-name-or-id --usage-log-retention 30` |
| Start with logging off | `lvx service add image-name-or-id --usage-logging=false`    |

This example changes retention to 90 days for an existing service. To disable logging, use
`--usage-logging=false` instead of the retention flag.

```bash
lvx service edit my-api-name-or-id --usage-log-retention 90
lvx plan
lvx deploy
```

### Settings in the plan

The two service flags control `logging.usage` in `lvx-plan.yaml`. The default configuration looks
like this.

```yaml
services:
  - id: srv-xxxxxxxx
    logging:
      usage:
        enabled: true
        retention_days: 7
```

LVX Deploy accepts the following CloudWatch retention periods in days.

- **Up to a year** — 1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365
- **Longer periods** — 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653

## What is logged

`lvx-auth` writes one JSON line for each completed request to a model API route. It excludes health
checks and requests to the temporary load balancer route used during service startup.

Events include the request ID, route, status, timing, and API key ID when available. See the
[inference usage log reference](../05-references/inference-usage-log-reference.md) for an example
event and field definitions.

### What is never logged

Usage events exclude all of the following.

- Prompts, responses, and request or response bodies
- Credentials, `Authorization` headers, token values, and Secrets Manager contents
- Client IP addresses, `Host` headers, query strings, and arbitrary URL paths

Unknown paths appear only as `other`.

Using latency and token counts to investigate performance broadly aligns with
[OpenTelemetry's approach to generative AI observability](https://opentelemetry.io/blog/2026/genai-observability/).
OpenTelemetry leaves content capture off by default. `lvx-auth` always excludes prompts and
responses from usage events.

### Failure categories

For a failed request, check the `error` field alongside the HTTP status. For example, `rate_limited`
means the key reached its limit, while `overloaded` means the instance reached its concurrency
limit. See
[all failure categories](../05-references/inference-usage-log-reference.md#failure-categories).

### Token counts

Only the runtime can supply token counts. A missing count is unknown, so a sum can understate usage.
If streaming requests lack counts, check
[when `lvx-auth` requests usage from the runtime](../05-references/inference-usage-log-reference.md#token-counts).

## Where the logs live

| CloudWatch log group                              | Contents                                                     | Retention                      |
| ------------------------------------------------- | ------------------------------------------------------------ | ------------------------------ |
| `/lvx-deploy/<project-id>/service/<srv-id>`       | Operational logs from cloud-init and the `lvx-srv` container | Fixed at 7 days                |
| `/lvx-deploy/<project-id>/service/<srv-id>/usage` | Usage events                                                 | `logging.usage.retention_days` |

Each instance writes to its own `<instance-id>-usage` stream. Disabling usage logging leaves
operational logging unchanged.

## Querying with Logs Insights

Select the service's `/usage` log group and a time range. Logs Insights discovers JSON fields
automatically.

### Find a request

Filter by the `X-Request-ID` from the response.

```text
filter request_id = "my-request-id"
| fields @timestamp, request_id, status, error, duration_ms
```

### First visible content

```text
filter ispresent(ttft_ms)
| stats count() as requests, pct(ttft_ms, 95) as p95_first_content_ms
```

### Requests and tokens per key per day

```text
filter event = "inference_request"
| stats count() as requests,
        sum(input_tokens) as input_tokens,
        sum(output_tokens) as output_tokens
  by bin(1d) as day, key_id
| sort day desc
```

Token sums cover only reported counts. Use `filter ispresent(input_tokens)` to select known values
or `filter not ispresent(input_tokens)` to find missing ones.

### Latency by route for successful requests

```text
filter event = "inference_request" and status = 200
| stats count() as requests, avg(duration_ms) as avg_ms, pct(duration_ms, 95) as p95_ms, pct(ttfb_ms, 95) as p95_ttfb_ms
  by route
```

### Failures by type

```text
filter ispresent(error)
| stats count() as failures by error, status
| sort failures desc
```

### Recent requests from one key

```text
filter key_id = "my-key-id"
| fields @timestamp, route, status, duration_ms, input_tokens, output_tokens
| sort @timestamp desc
| limit 50
```

### CloudWatch metric filters for abuse signals

To monitor rate limits and overloads over time, use the
[metric filter patterns](../05-references/inference-usage-log-reference.md#cloudwatch-metric-filters-for-abuse-signals)
to create CloudWatch metrics and alarms for the service.

## Lifecycle

| Action                    | Result                                                                                                               |
| ------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| Review the plan           | A service diff shows logging changes. Enabling logging or changing retention adds **Reconcile usage log group**.     |
| Enable or disable         | Running sidecars reload the auth manifest by SSM signal or polling within about 30 seconds. Instances stay in place. |
| Disable                   | Existing events expire under the CloudWatch retention policy. LVX Deploy skips group creation for new services.      |
| Change retention          | LVX Deploy updates the retention policy on the existing CloudWatch log group.                                        |
| Deploy unchanged settings | Only the audit requires CloudWatch calls.                                                                            |
| Delete the service        | Deployment removes both log groups.                                                                                  |

## Reliability and cost

- **Queue full or write failure.** Inference continues. The sidecar writes events through a bounded
  in-memory queue. It drops excess events and counts drops and write failures. The operational log
  reports those counts at most once every 30 seconds.
- **CloudWatch outage.** The local file `/var/log/lvx/usage.jsonl` rotates at 50 MB with two copies
  retained to bound disk use.
- **Charges.** Expect a few hundred bytes per request. Shorter retention reduces storage costs. Use
  `--usage-logging=false` to stop collecting new events.

## Out of scope

Use CloudWatch or your own tools for queries, aggregation, analytics storage, and dashboards. Usage
logging doesn't provide billing, cost allocation, quotas, prompt logging, or integrations with
Prometheus, Grafana, or OpenTelemetry. The `lvx-auth` sidecar enforces
[per-instance rate limits](keys-and-auth.md#rate-limits-and-abuse) independently of usage logging.

## Related

- [Supported inference](supported-inference.md)
- [Sidecar behavior and limits](../04-advanced/lvx-auth-sidecar.md)
- [API keys and authentication manifests](keys-and-auth.md)
- [Abuse and overload protection](abuse-protection.md)
