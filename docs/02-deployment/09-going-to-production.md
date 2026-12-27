# 09. Going to production

Review the endpoint, client access, and logging settings before sending production traffic.

## Protect the endpoint

- [ ] **Use HTTPS.** The default load balancer URL uses HTTP and exposes API keys and requests in
      transit. If you already deployed an endpoint without a hostname, create a
      [new endpoint with a custom hostname](06-endpoints.md#https-with-a-custom-hostname).
- [ ] **Require authentication.** Keep the default API key requirement enabled. Give each client its
      own [key](07-keys.md) and store tokens securely.
- [ ] **Set a rate limit for each key.** `lvx-auth` enforces the limit per service instance. Scaling
      out can increase the total number of requests a client can make.
- [ ] **Plan key maintenance.** [Rotate](07-keys.md#key-rotation) exposed tokens and delete unused
      keys. Deploy each change and update affected clients.

## Decide whether to enable AWS WAF

AWS WAF filters traffic at the load balancer. The `lvx-auth` sidecar still handles authentication
and per-instance limits. Review [Abuse protection](../03-guides/abuse-protection.md) for how the two
work together.

Before enabling WAF, check these defaults against your traffic and budget.

- **Rate rule.** The default is 2,000 requests per IP over five minutes. Set `--rate-limit` on
  `lvx network edge waf enable` to change it.
- **Managed rules.** The AWS managed rule group can block large chat requests, including requests at
  8,192 bytes. Test representative payloads and check for false positives.
- **Cost.** AWS charges for the web ACL, rules, and requests.

With the network edge enabled, run the following to add WAF protection.

```bash
lvx network edge waf enable
lvx plan
lvx deploy
```

See [AWS WAF](../03-guides/aws-waf-edge.md) for request size policies and how to investigate blocked
requests.

## Choose usage logging and retention

- [ ] **Decide what to collect.** [Usage logging](../03-guides/inference-usage-logging.md) is
      enabled by default. `lvx-auth` records request metadata and includes token counts only when
      the runtime reports them. Set `--usage-logging=false` to turn it off.
- [ ] **Set retention.** For new services, CloudWatch Logs retains usage events for seven days by
      default. CloudWatch charges apply. Configure
      [`--usage-log-retention`](05-services.md#--usage-log-retention) on the service.
