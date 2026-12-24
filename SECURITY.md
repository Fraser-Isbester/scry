# Security Policy

## Supported Versions

Security fixes are applied to the latest release on `master`.

| Version | Supported |
| --- | --- |
| Latest release (`v0.x`) | Yes |
| Older releases | No |

## Security Model

`scry` operates with your local kubeconfig and local credentials and enforces the following boundaries:

- **Cluster credentials are never read, stored, logged, or displayed.** Istio remote secrets are only inspected for API server endpoints to match against local kubeconfig contexts.
- **No `pods/proxy` usage, and `services/proxy` only for metrics you configure.** A Prometheus source given as a `service`, or found with `metrics.discover: true`, is read through the API server with `get` requests. A source given as a `url` does not use it.
- **Per-context write gating.** Read-only contexts reject all mutation operations; grouped multi-cluster rows cannot trigger mutations.
- **Agent credential isolation.** Model API keys are sourced only from environment variables (`apiKeyEnv`) or `apiKeyCommand`, are never written to session logs or error messages, and are stripped from child MCP server environments.
- **Explicit mutation approval.** The built-in agent cannot approve its own writes; tool outputs never grant approval.
- **Local daemon isolation.** `scry serve` binds a Unix domain socket (`scry.sock`) with peer-credential verification and owner-only permissions.

## Reporting a Vulnerability

Please do **not** open a public GitHub issue for security vulnerabilities.

Report vulnerabilities privately via GitHub Security Advisories on `Fraser-Isbester/scry`, or email **fraserisbester@gmail.com** with:

- A description of the vulnerability and affected component.
- Steps to reproduce or a minimal proof of concept.
- Potential impact and any suggested remediation.

You can expect an acknowledgment within 72 hours and coordinated disclosure once a fix is verified.
