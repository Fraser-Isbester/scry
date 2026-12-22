---
title: Configuration
description: Configure scry via config.yaml, XDG paths, SCRY_* environment variables, and CLI flags.
---

`scry` follows XDG Base Directory conventions. Run `scry info` to print the exact config, state, cache, log, and socket paths on your machine.

## Main configuration (`config.yaml`)

All settings live under the `scry:` root key in `$XDG_CONFIG_HOME/scry/config.yaml`:

```yaml
scry:
  liveViewAutoRefresh: false
  refreshRate: 2
  readOnly: false
  ui:
    skin: scry
    splashless: false
    animations: true
  logger:
    tail: 100
    buffer: 5000
    showTime: false
```

## Key environment variables

| Variable | Purpose |
| --- | --- |
| `SCRY_CONFIG_DIR` | Override configuration directory |
| `SCRY_SKIN` | Override active skin name |
| `SCRY_EDITOR` | Preferred editor for resource edits (falls back to `KUBE_EDITOR`, `EDITOR`) |
| `SCRY_DEFAULT_VIEW` | Initial view on startup (default: `pods`) |
| `KUBECONFIG` | Kubeconfig path(s) |

## Common CLI flags

- `--context <name>` / `--contexts <a,b>` / `--fleet <name>` — Select cluster(s)
- `-n <namespace>` / `-A` (`--all-namespaces`) — Initial namespace scope
- `-c <command>` — Initial resource view (e.g. `-c deployments`)
- `--readonly` — Disable all write and delete actions
- `--splashless` — Disable the startup animation
- `--logLevel <debug|info|warn|error>` — Set log verbosity (`scry.log`)
