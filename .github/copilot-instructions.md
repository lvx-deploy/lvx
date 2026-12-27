# LVX Deploy CLI

Read [AGENTS.md](../AGENTS.md) for shared development rules and
[CONTRIBUTING.md](../CONTRIBUTING.md) for contribution scope and local checks.

- Use **LVX Deploy** for the product and `lvx` for the command. AWS is the only implemented
  provider.
- Keep changes focused. Use the Go version listed in [`go.mod`](../go.mod) or newer. Include the
  Apache 2.0 header in new Go files.
- Keep Cobra handlers thin. Use `internal/clioutput/` for user-visible output.
- Add regression tests for fixes. Use fakes for AWS and leave live runs disabled unless explicitly
  authorized. Keep credentials, project files, and raw logs out of changes.
- Update the user guides in this repository when CLI behavior changes.

## Reviewing changes

Check that plan edits preserve explicit deletion intent and that retries can recover from partial
failures. For AWS changes, check project and region scope, secret handling, and the
[journal rules](../AGENTS.md#journal-steps). Verify step order against the Go descriptors. Use the
[supported inference guide](../docs/03-guides/supported-inference.md) to check public claims.
