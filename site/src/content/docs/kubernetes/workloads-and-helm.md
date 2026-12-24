---
title: Workloads & Helm
description: Drill into deployments, statefulsets, jobs, and Helm releases.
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
| `s` | Deployments, StatefulSets | Scale replica count |
| `r` | Deployments, StatefulSets, DaemonSets | Trigger rolling restart |
| `t` | CronJobs | Trigger an immediate Job run |
| `s` | CronJobs | Suspend or resume the schedule |

## Helm releases (`:helm`)

Type `:helm` to list Helm v3 releases across namespaces. Press `Enter` to inspect release history, `v` to view values, and `y` to inspect rendered manifests.
