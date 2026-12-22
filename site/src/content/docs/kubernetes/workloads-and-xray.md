---
title: Workloads & XRay
description: Drill into deployments, statefulsets, jobs, Helm releases, and XRay dependency trees.
---

## Workload drill-downs

Press `Enter` on any workload to drill down into its owned resources:

- **Deployment / StatefulSet / DaemonSet / ReplicaSet** → owned Pods
- **Pod** → Containers (with per-container CPU, memory, restart counts, and probes)
- **CronJob** → Jobs → Pods
- **Service** → Endpoints / backing Pods
- **Node** → Pods scheduled on that node

Press `Esc` to step back up the view stack.

## Workload actions

In writable (`[RW]`) contexts:

| Key | View | Action |
| --- | --- | --- |
| `s` | Deployments, StatefulSets, ReplicaSets | Scale replica count |
| `r` | Deployments, StatefulSets, DaemonSets | Trigger rolling restart |
| `t` | CronJobs | Trigger an immediate Job run |
| `z` | Deployments, StatefulSets, DaemonSets, Pods | Open XRay tree for the selected resource |

## XRay (`:xray`)

`:xray` renders a live hierarchical dependency tree showing how workloads connect to their Pods, Containers, Services, ConfigMaps, Secrets, ServiceAccounts, and PersistentVolumeClaims:

```text
:xray deploy
:xray pod default
:xray svc
```

Unhealthy leaves bubble their status up the tree so you can immediately spot broken dependencies.

## Helm releases (`:helm`)

Type `:helm` to list Helm v3 releases across namespaces. Press `Enter` to inspect release history, `v` to view values, and `y` to inspect rendered manifests.
