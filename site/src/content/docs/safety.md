---
title: Safety
description: Cluster routing, read-only contexts, credentials and agent approval.
---

## Routing

A cluster that cannot be found or reached is named and refused. scry does not fall back to another
one, or show one cluster's data as another's. A missing figure is shown as `n/a`, and a list that is
still loading says so.

A row that stands for several clusters cannot be changed. Pick a cluster first.

## Read-only contexts

Read-only is set for each context. It applies to keys, to plugins marked `dangerous` and to the agent
in every mode. A fleet with both kinds shows `[MIXED]`.

Three places set it. The first one that says something wins:

1. `scry --readonly` or `--write`, for every context in that session
2. `readOnly` in [one context's file](/labs/scry/config/#per-context-settings)
3. `readOnly: true` in `config.yaml`, the default for the other contexts

A configuration file that scry cannot read makes its contexts read-only, unless `--write` is given.

Your cluster's own [RBAC](/labs/scry/rbac/) still applies.

## Credentials

scry uses the credentials in your kubeconfig. When it looks for mesh peers, it reads only the API
server's address from Istio's remote secrets, to match it with one of your contexts.

Model keys come from an environment variable (`apiKeyEnv`) or a command you name (`apiKeyCommand`).
They are not saved, logged, shown or passed to other MCP servers. See
[model setup](/labs/scry/agent/#model-setup).

The [background process](/labs/scry/daemon/) listens on a Unix socket that only your user can open,
and never on the network.

## Agent approval

Approval comes from you, from the mode you chose or from a cluster you trusted. Text in a log or an
object does not count. See [approval modes](/labs/scry/agent/#approval-modes).

| Where | What may change |
| --- | --- |
| Agent panel | What the approval mode allows. scry starts in `safety`, which asks about every change |
| `scry mcp` | Nothing, unless [`--allow-writes`](/labs/scry/mcp/#write-tools) names the contexts. 25 changes a run by default |
| Read-only context | Nothing, in every mode and with every flag |

Every agent tool call is recorded in `agent-audit.log`, beside scry's own log.

## Report a vulnerability

See [SECURITY.md](https://github.com/Fraser-Isbester/scry/blob/master/SECURITY.md).
