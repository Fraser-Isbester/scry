---
title: Metrics & GPUs
description: Pull CPU and memory metrics from Prometheus, Thanos, or VictoriaMetrics and monitor GPU utilization.
---

## Cluster & workload metrics

`scry` reads CPU and memory usage from `metrics-server` by default and can also query Prometheus, Thanos, VictoriaMetrics, or Google Cloud Managed Service for Prometheus (GMP) per context or fleet.

Configure metrics endpoints in `config.yaml` under `scry.metrics` so the header meters, pod/node CPU & memory columns, and `:flow` / `:gpu` views populate automatically.

## GPU visibility (`:gpu`)

Type `:gpu` to inspect GPUs and accelerators (NVIDIA, AMD, Habana Gaudi, Google TPU, Intel) across a single cluster or an entire fleet:

- **Per-device & per-node views** — See model, utilization, memory used/free, temperature, power draw, owning pod/namespace, and idle status.
- **Idle detection** — Spot allocated GPUs sitting at 0% utilization or unallocated capacity across clusters.
- **Topology grouping** — Group devices by node or topology domain.
- **Scale** — Queries the metrics source in a small fixed number of cluster-level calls rather than per-node or per-device.
