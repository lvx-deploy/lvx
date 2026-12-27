---
name: Bug report
about: Report unexpected CLI or deployment behavior
title: ""
---

## What happened?

Describe the expected and actual behavior.

## Reproduce

Include the smallest command sequence and sanitized configuration required to reproduce the issue.
Mention whether the issue involves a fresh deployment, update, resume, or teardown.

## Environment

- `lvx version` output or source commit:
- Local OS and architecture:
- AWS region and instance type, if relevant:
- Model revision and runtime version, if relevant:

## Evidence

Include sanitized error output and relevant journal step keys. Omit credentials, API keys, account
identifiers, private model details, request/response contents, and raw cloud logs. Do not upload
your complete state file.

For vulnerabilities, use the private process in SECURITY.md instead of a public issue. No additional
AWS deployment is required just to file a report.
