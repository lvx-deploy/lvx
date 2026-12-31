# Inference usage log reference

Each completed request to a model API route produces one `inference_request` JSON event when
[usage logging](../03-guides/inference-usage-logging.md) is enabled. Health checks and requests to
the temporary load balancer route during startup are excluded.

To find an event in CloudWatch, select the service's
[`/usage` log group](../03-guides/inference-usage-logging.md#where-the-logs-live) and
[look up the request ID](../03-guides/inference-usage-logging.md#find-a-request).

## Example event

This example shows a successful streaming chat completion. Each event occupies one line in the log.

```json
{
  "event": "inference_request",
  "request_id": "req-0123456789abcdef0123456789abcdef",
  "timestamp": "2026-10-19T21:04:11.482Z",
  "service_id": "srv-3kq9x2ab",
  "endpoint_id": "ept-7hd1m0zc",
  "key_id": "key-p4n8w5te",
  "method": "POST",
  "route": "/v1/chat/completions",
  "status": 200,
  "duration_ms": 1840,
  "ttfb_ms": 212,
  "ttft_ms": 340,
  "request_bytes": 1234,
  "response_bytes": 4567,
  "finish_reason": "stop",
  "stream": true,
  "input_tokens": 412,
  "output_tokens": 187,
  "total_tokens": 599
}
```

## Event fields

| Field                                           | Meaning                                                                      |
| ----------------------------------------------- | ---------------------------------------------------------------------------- |
| `event`                                         | Always `inference_request`                                                   |
| `timestamp`                                     | Request start in UTC, to the millisecond                                     |
| `service_id`                                    | Service that handled the request                                             |
| `endpoint_id`                                   | Matched endpoint, omitted if none matched                                    |
| `key_id`                                        | Authenticated key ID, omitted for anonymous routes and failed authentication |
| `method`                                        | HTTP method, or `OTHER` for a nonstandard method                             |
| `route`                                         | Recognized route category, or `other` for an unknown path                    |
| `status`                                        | HTTP response status, or `499` if the client left before a response          |
| `duration_ms`                                   | Elapsed time through response completion                                     |
| `ttfb_ms`                                       | Time to first response byte, omitted if none was sent                        |
| `stream`                                        | `true` for a server-sent event stream                                        |
| `input_tokens`, `output_tokens`, `total_tokens` | Runtime-provided counts, omitted when unknown                                |
| `error`                                         | Failure category, omitted on success                                         |
| `request_id`                                    | Generated identifier also returned in `X-Request-ID`                         |
| `request_bytes`, `response_bytes`               | Original request bytes read and response bytes written by the sidecar        |
| `ttft_ms`                                       | Time to the first complete streaming event with visible answer text          |
| `finish_reason`                                 | Allowlisted reason for the first chat choice ending, when observed           |
| `cached_input_tokens`, `reasoning_tokens`       | Runtime-reported token breakdowns, when available                            |

The log group identifies the project and service. Each service runs one model, so events omit
`project_id` and `model_id`.

The sidecar categorizes several upstream routes. Only `GET /v1/models` and
`POST /v1/chat/completions` fall within [supported inference](../03-guides/supported-inference.md).

### Missing and partial values

Byte counts can be partial when a request fails or a client disconnects. A zero is a measured value.
Missing optional values are unknown. The first-content time is measured at the sidecar and does not
measure when the client displays the text. Non-streaming finish reasons are available only when the
complete response fits in the bounded inspection window. Older service images can emit events
without the newer fields. Rebuild the image and roll out a service to update `lvx-auth`.

See [what is never logged](../03-guides/inference-usage-logging.md#what-is-never-logged) for the
privacy guarantees that apply to every event.

## Failure categories

| Cause                         | Values of `error`                                                                   |
| ----------------------------- | ----------------------------------------------------------------------------------- |
| Authentication or rate limits | `unauthorized`, `rate_limited`, `pre_auth_rate_limited`, `failed_auth_rate_limited` |
| Routing or request size       | `no_route`, `request_too_large`                                                     |
| Capacity or runtime           | `overloaded`, `upstream_error`, `upstream_timeout`                                  |
| Client disconnect             | `client_disconnected`                                                               |

See [Abuse protection](../03-guides/abuse-protection.md) to interpret rate and overload events.

## Token counts

`lvx-auth` records counts from the runtime's `usage` object. **Missing counts are unknown.** The
sidecar never estimates them or fills them with zero. Errors, compressed responses, interrupted
streams, and runtimes without usage reporting can all leave counts missing.

For recognized streaming completion requests, `lvx-auth` asks the runtime to include usage only when
all of these conditions hold.

- The client sends a JSON `POST` with `"stream": true`.
- The uncompressed body has a known `Content-Length` of at most 2 MiB.
- The client didn't specify `stream_options`.

The supported streaming route is `POST /v1/chat/completions`. Larger requests and those without a
known length pass through unchanged, so automatic streaming counts are unavailable.

When the sidecar adds `stream_options.include_usage`, it hides the extra usage-only chunk from the
client. Two effects can still be visible.

- A runtime that honors the option can return `"usage": null` on each streamed content chunk.
- A runtime that rejects the option can fail the request. The default `vllm@v0.36.0` accepts it.

## CloudWatch metric filters for abuse signals

Create these filters in CloudWatch on the service's `/usage` group in the project region.

| Metric name (example)       | Filter pattern (log line must match)       | Meaning                           |
| --------------------------- | ------------------------------------------ | --------------------------------- |
| `LvxUsagePreAuthLimited`    | `{ $.error = "pre_auth_rate_limited" }`    | Per-IP limit before Bearer auth   |
| `LvxUsageFailedAuthLimited` | `{ $.error = "failed_auth_rate_limited" }` | Brute-force style auth attempts   |
| `LvxUsageKeyRateLimited`    | `{ $.error = "rate_limited" }`             | Per-key quota exhausted           |
| `LvxUsageOverloaded`        | `{ $.error = "overloaded" }`               | Instance upstream concurrency cap |

Set **Metric value** to `1` and **Default value** to `0`. Graph the metrics or create alarms in a
custom namespace such as `LvxDeploy/Usage`. Use the counts to spot trends. Events contain no client
IPs for blocking decisions.
