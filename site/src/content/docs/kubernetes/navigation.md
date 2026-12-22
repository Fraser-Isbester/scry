---
title: Browsing & Navigation
description: Switch resource views with command mode, filter tables, switch namespaces, and sort columns.
---

`scry` is entirely keyboard-driven. Every Kubernetes resource — core objects, workloads, networking, storage, RBAC, and Custom Resource Definitions (CRDs) — is browsed in a live-updating table.

![scry nodes table view](/labs/scry/screenshots/nodes.svg)

## Command mode (`:`)

Press `:` to open the command prompt and type any resource name, short name, or GVR (`group/version/resource`):

| Command | Short aliases | View |
| --- | --- | --- |
| `:pods` | `:po`, `:pod` | Pods |
| `:deployments` | `:dp`, `:deploy` | Deployments |
| `:statefulsets` | `:sts` | StatefulSets |
| `:daemonsets` | `:ds` | DaemonSets |
| `:jobs` / `:cronjobs` | `:cj` | Jobs & CronJobs |
| `:services` | `:svc` | Services |
| `:ingresses` | `:ing` | Ingresses |
| `:configmaps` / `:secrets` | `:cm`, `:sec` | ConfigMaps & Secrets |
| `:nodes` | `:no` | Cluster nodes |
| `:namespaces` | `:ns` | Namespaces |
| `:events` | `:ev` | Cluster events |
| `:contexts` | `:ctx` | Kubeconfig contexts |
| `:crds` | `:crd` | Custom Resource Definitions |
| `:helm` | `:hm` | Helm releases |
| `:aliases` | `:a` | All available command aliases |

You can append a namespace or filter directly in command mode:

```text
:pods kube-system
:dp all
:po /nginx
```

## Filtering (`/`)

Press `/` to filter rows in the active table:

- **Regex filter** — `/api|worker` matches rows containing `api` or `worker`.
- **Inverse filter** — `/!Running` hides rows matching `Running`.
- **Fuzzy filter** — `/-f ldg` fuzzy-matches `ledger-api`.
- **Label selector** — `/-l app=web,env=prod` filters by Kubernetes labels.
- **Faults only** — Press `Ctrl-Z` to toggle showing only unhealthy/faulted resources.

Press `Esc` to clear the active filter.

## Namespaces & contexts

- Press `0` to show resources across **all namespaces**.
- Press `u` to jump to the active namespaces list (`:ns`), or press `1`–`9` for favorite namespaces.
- Press `:ctx` to switch kubeconfig contexts interactively.

## Table controls

| Key | Action |
| --- | --- |
| `j` / `k` or `↓` / `↑` | Move selection down / up |
| `g` / `G` | Jump to top / bottom of table |
| `Shift-N` / `Shift-A` / `Shift-S` | Sort by Name / Age / Status |
| `Shift-C` / `Shift-M` | Sort by CPU / Memory |
| `Ctrl-W` | Toggle wide columns (or compare divergence on grouped fleet rows) |
| `Space` | Mark/unmark rows for bulk actions (`Ctrl-Space` to mark range, `Ctrl-\` to clear) |
| `c` | Copy selected resource name to clipboard |
| `?` | Show all key bindings for the current view |
