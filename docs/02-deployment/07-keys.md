# 07. Keys

Each API key grants access to one authenticated [endpoint](06-endpoints.md). An endpoint can have
multiple keys, so you can give each client its own token and rate limit.

## Add a key

This example gives `dev-key1` a limit of 10 requests per minute **per service instance**. The total
across the fleet can increase as it scales out.

```bash
lvx key add endpoint-name-or-id --name dev-key1 --rate-limit 10
lvx plan
lvx deploy
```

**Save the token printed during deployment securely.** Keep it out of logs and source control.
Clients send it in the `Authorization: Bearer <token>` header.

LVX Deploy stores the token in AWS Secrets Manager. The plan and service authentication manifest
contain no plaintext tokens.

## Manage an existing key

| Task           | Command                                       | Effect                                                                  |
| -------------- | --------------------------------------------- | ----------------------------------------------------------------------- |
| Edit a key     | `lvx key edit key-name-or-id --rate-limit 20` | Change the rate limit, name, or description without rotating the token. |
| Plan removal   | `lvx key delete key-name-or-id`               | Remove access on deployment.                                            |
| Cancel removal | `lvx key restore key-name-or-id`              | Undo a pending deletion before deployment.                              |

Run `lvx plan` to review changes and `lvx deploy` to apply them.

A key's endpoint is fixed. Create a new key for a different endpoint. To keep the URL and keys while
replacing the service, [move the endpoint](../03-guides/endpoint-service-cutover.md).

## Key rotation

Rotate a token if it may have leaked or when your rotation schedule requires it. **Clients require
the new token after deployment.** The key ID and endpoint stay the same.

```bash
lvx key rotate key-name-or-id
lvx plan
lvx deploy
```

Save the new token securely and update the clients that use it.

See [API keys and endpoint auth](../03-guides/keys-and-auth.md) for rate limits and rotation.
Continue to [Plan and deploy](08-plan-and-deploy.md) to review the deployment workflow.
