---
title: Customization
description: Define command aliases, hotkeys, custom views, resource jumps, and plugins.
---

`scry` supports user-defined configuration files under `$XDG_CONFIG_HOME/scry/` (and per-context overrides):

- **`aliases.yaml`** — Map short commands to any Kubernetes GVR (e.g. `dp: apps/v1/deployments`).
- **`hotkeys.yaml`** — Bind `Shift-*` keys to jump straight to any command or namespace.
- **`views.yaml`** — Customize visible columns, column ordering, and sorting per resource type.
- **`jumps.yaml`** — Define custom cross-resource navigation jumps (for example jumping from a CRD to its owned resources).
- **`plugins.yaml`** — Extend `scry` with custom external CLI commands bound to keys, scoped to specific resource views, with optional confirmation dialogs and background execution.

See the full schema and examples in [`docs/customization.md`](https://github.com/Fraser-Isbester/scry/blob/master/docs/customization.md).
