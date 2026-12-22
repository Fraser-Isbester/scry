---
title: RBAC & Security
description: Minimum Kubernetes RBAC requirements and scry's non-negotiable security guarantees.
---

## Non-negotiable security guarantees

- **No cluster credentials read or logged** — Credentials inside cluster objects (including Istio remote secrets) are never used, stored, logged, or displayed. Only API server URLs are read to match against contexts in your local kubeconfig.
- **Fail visibly, never cross-route** — A cluster that cannot be resolved or is unhealthy is named and refused. `scry` never falls back to another cluster, never displays one cluster's data as another's, and never reports a still-syncing cache as empty.
- **Per-context write gating** — A read-only context writes nothing, and a grouped multi-cluster row never triggers a mutation.
- **No `pods/proxy` or `services/proxy`** — No feature requires them.
- **Agent credential isolation** — Model API keys come only from environment variables (`apiKeyEnv`) or `apiKeyCommand`. They are never logged, audited, displayed, or passed to child MCP servers. Cloud tokens (ADC) never reach logs or error messages, and tool results never approve actions.

## Minimum RBAC

For read-only browsing of a namespace, `scry` requires `get`, `list`, and `watch` on the resources you inspect (plus `pods/log` for logs and `pods/exec` or `pods/portforward` if you use shell or port-forwarding).

Complete copy-paste cluster-scoped and namespace-scoped RBAC manifests are maintained in [`docs/rbac.md`](https://github.com/Fraser-Isbester/scry/blob/master/docs/rbac.md), and vulnerability reporting details are in [`SECURITY.md`](https://github.com/Fraser-Isbester/scry/blob/master/SECURITY.md).
