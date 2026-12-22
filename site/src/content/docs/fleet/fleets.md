---
title: Fleets
description: Connect to multiple Kubernetes clusters in one table, group identical objects, and compare divergence.
---

`scry` treats multi-cluster fleets as a first-class workflow without hiding which cluster owns each row.

## Connecting to a fleet

```shell
# Explicit comma-separated kubeconfig contexts
scry --contexts prod-use1,prod-euw1,prod-apse2

# Named fleet defined in config.yaml
scry --fleet prod

# Auto-discover Istio mesh peers from the current context
scry --contexts @istio
```

Named fleets are configured under `scry.fleets` in `config.yaml`:

```yaml
scry:
  fleets:
    prod:
      contexts:
        - prod-use1
        - prod-euw1
        - prod-apse2
```

## Grouped rows & divergence

- Press `Shift-G` to group identical resources (same namespace and name) across clusters into a single summary row.
- Press `Ctrl-W` on a grouped row to inspect cross-cluster divergence (image tags, replica counts, readiness, status).
- Press `Enter` on a grouped row to expand its per-cluster members.
- Press `l` on a grouped row to stream interleaved logs from every cluster owning that workload.

## Strict per-cluster routing & failure visibility

- Every read and mutation routes strictly to the cluster that owns the selected row.
- Grouped rows never trigger mutations.
- Read-only contexts (`--readonly` or per-context `readOnly: true`) reject all mutations; fleets containing both writable and read-only clusters show `[MIXED]` in the header.
- Unreachable or still-syncing clusters are named explicitly in the header and never silently skipped or substituted with another cluster's data.
