---
title: Aliases, hotkeys, views and jumps
description: Set up aliases, hotkeys, table views and jumps.
---

Each of these is a file in your [configuration directory](/labs/scry/config/). Aliases and hotkeys can
also be set for one context.

## Aliases

Short names for commands, in `aliases.yaml`:

```yaml
aliases:
  crb: rbac.authorization.k8s.io/v1/clusterrolebindings
  api: pod shop app=api        # any command, with its arguments
```

`:api` then shows the pods of `shop` labelled `app=api`.

## Hotkeys

A key for a command, in `hotkeys.yaml`:

```yaml
hotKeys:
  deployments:
    shortCut: Shift-1
    description: Deployments
    command: deploy
  siblings:
    shortCut: Shift-S
    description: This resource, in this row's namespace
    command: $RESOURCE_NAME $NAMESPACE
    keepHistory: true          # esc returns here
    override: true             # replace scry's own Shift-S
```

They can use the [variables that plugins have](/labs/scry/plugins/#variables), and `?` lists them
with scry's own [keys](/labs/scry/keys/).

## Views

The columns of a table, in `views.yaml`. Changes show as you save them.

```yaml
views:
  v1/pods:
    columns:
      - NAMESPACE
      - NAME
      - STATUS
      - TEAM:.metadata.labels.team       # from the object
      - MEM/RL|S                         # a wide column, always shown
      - NODE|WR                          # only when wide, aligned right
      - AGE
  v1/pods@shop:                          # in one namespace
    columns: [NAME, READY, AGE]
  v1/pods@kube-*:                        # in the namespaces that match
    columns: [NAME, AGE]
```

Name a resource as `version/resource`, or `group/version/resource` outside the core group. An alias
works too. Columns you leave out are still there with `ctrl-w`.

A column is `NAME`, then optionally `:` and a path, as in `kubectl -o custom-columns`, then `|` and
any of:

| Letter | Does |
| --- | --- |
| `W` | Show only when wide |
| `S` | Always show |
| `H` | Hide |
| `L`, `R` | Align left or right |
| `N` | Sort as a number |
| `T` | Treat as a time |

Mistakes are reported in the log.

## Jumps

What `enter` opens on a custom resource, in `jumps.yaml`:

```yaml
jumps:
  argoproj.io/v1alpha1/applications:
    targetGVR: apps/v1/deployments
    labelSelector: app.kubernetes.io/instance={{.metadata.name}}
```

| Key | Meaning |
| --- | --- |
| `targetGVR` | The resource to show |
| `labelSelector` | Keep those with the label |
| `fieldSelector` | Keep those with the field. scry does the matching, so any field works |
| `targetNamespace` | A namespace, or `all`. The row's own by default |

`{{ }}` takes any field of the row, as a Go template. Jumps for cert-manager, Karpenter and volume
claims are in [`jumps/`](https://github.com/Fraser-Isbester/scry/tree/master/jumps).
