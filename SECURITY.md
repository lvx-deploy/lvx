# Security policy

## Report a vulnerability privately

[Report a vulnerability privately](https://github.com/lvx-deploy/lvx/security/advisories/new) to the
LVX Deploy maintainers. Keep vulnerability details, credentials, and exploits out of public issues,
discussions, and pull requests.

If you can't access the form, [open an issue](https://github.com/lvx-deploy/lvx/issues/new) asking
only for a private security contact. Keep all vulnerability details out of that issue.

Include the LVX Deploy version or commit, affected component, impact, and a minimal reproduction
with dummy data. Redact tokens, account identifiers, private model references, request contents, and
raw cloud logs. Do not test against resources you do not own or create billable resources without
the owner's permission.

Maintainers will coordinate investigation, a fix, and disclosure with the reporter. There is no
guaranteed response or remediation SLA.

## Supported versions

LVX Deploy is pre-release and does not maintain older release branches. Report issues against the
current default branch. After public release, security fixes target the latest stable version; any
additional supported branches will be listed here.

## Security model and boundaries

LVX Deploy provisions resources in the operator's AWS account. Review
[AWS setup](docs/03-guides/aws-access-and-team-setup.md),
[API keys](docs/03-guides/keys-and-auth.md), and
[abuse protection](docs/03-guides/abuse-protection.md) before exposing an endpoint. The
[lvx-auth guide](docs/04-advanced/lvx-auth-sidecar.md) documents authentication, reload, and limits.
Sidecar rate limits apply per instance; AWS WAF is a separate edge layer. Neither is a guarantee
against unbounded cloud spending.

The [supported inference contract](docs/03-guides/supported-inference.md) and
[qualification records](test/qualification/README.md) describe the tested boundary. Keep
model/runtime inputs and operator credentials within your own trust policy.
