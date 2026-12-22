---
title: Quickstart
description: Launch scry, read the header, navigate Kubernetes resources, and open the agent.
---

## Launch scry

```shell
# Open your current kubeconfig context
scry

# Jump straight to deployments across all namespaces
scry -c deployments -A

# Start in read-only mode (disables all write/delete actions)
scry --readonly

# Connect to multiple clusters at once
scry --contexts prod-use1,prod-euw1
```

## Reading the header

`scry` uses a compact three-line header that stays the same whether you are connected to 1 cluster or 500:

- **Line 1** — Active context or fleet name, write mode (`[RW]`, `[RO]`, or `[MIXED]`), active namespace, CPU/memory meters, and the `SCRY` wordmark.
- **Line 2** — Reachable/syncing/offline cluster counts, ready node count, and live informer event rate (`quiet` when idle, `stale` if any cluster is degraded).
- **Line 3** — Context-sensitive key bindings for the active view (write keys are omitted in `[RO]` contexts), `<ctrl-y> ask agent`, `<ctrl-e> more`, and live agent status.

Press `Ctrl-E` at any time to expand the full header.

## Essential keys

| Key | Action |
| --- | --- |
| `:` | Open command mode to switch resource views (e.g. `:pods`, `:dp`, `:nodes`, `:events`) |
| `/` | Filter the current table (fuzzy, regex, or `-l key=val` label selector) |
| `Enter` | Drill into the selected resource (e.g. deployment → pods, pod → containers) |
| `Esc` | Go back to the previous view |
| `d` | Describe the selected resource |
| `y` | View YAML manifest |
| `l` | Stream logs (`p` for previous container logs) |
| `s` | Open an interactive shell in a pod/container |
| `Ctrl-Y` | Toggle the built-in operator agent panel |
| `?` | Show all key bindings for the current view |
| `:q` / `Ctrl-C` | Quit |
