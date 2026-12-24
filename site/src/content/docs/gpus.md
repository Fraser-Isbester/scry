---
title: GPUs
description: GPU use, health and allocation across clusters.
---

`:gpu` lists every GPU of the fleet, the busiest first.

![The GPU view of three clusters: twenty GPUs with their activity, memory, temperature, workloads and topology. One reports XID 79, one is throttling and one is held by an idle notebook.](../../assets/gpus.png)

These are simulated clusters: `go run ./hack/fleetlab -profile gpu`.

`enter` opens a GPU, with what limits it, its hardware health, the pods that share it and its
neighbours. From there `enter` goes to the pod, `l` to its logs and `n` to its node.

| Key | Does |
| --- | --- |
| `shift-g` | A row for each node, or each GPU |
| `shift-t` | Step through GPUs, nodes and topology domains |
| `i` | Only the ones that are held but idle |
| `shift-u` | Sort by activity |

## Columns

| Column | Is |
| --- | --- |
| `SM%` | How much of the GPU's compute is active. A better guide than plain utilisation |
| `TENSOR%` | How much of its tensor cores |
| `DRAM%` | How busy its memory bandwidth is |
| `HBM` | Memory used, out of what it has |
| `WORKLOADS` | The pod that holds it, or how many share it |
| `TOPOLOGY` | The group it is wired into, such as an NVL72 rack, a GKE block or an UltraServer |

`FAULTS` can say:

| Fault | Means |
| --- | --- |
| `XID:79` | The driver reported that error |
| `ECC:DBE` | Memory errors that could not be corrected |
| `NVLINK` | Errors on the link to other GPUs |
| `THROTTLE` | Slowed by heat or power |
| `STRAGGLER` | Well below the others in its topology group, which it may be holding back |
| `ZOMBIE` | Held by a running pod that does not use it |

Narrow terminals lose the least useful columns first.

Clusters with GPUs also get GPU columns in their pod and node tables, and a line in the full header.

## Data sources

Which GPUs are asked for comes from Kubernetes, with no setup. scry knows the `nvidia.com/gpu`,
`nvidia.com/gpu.shared`, `amd.com/gpu` and `gpu.intel.com/i915` resources.

How busy they are comes from [NVIDIA's DCGM exporter](https://github.com/NVIDIA/dcgm-exporter),
through the cluster's [Prometheus source](/labs/scry/metrics/). `SM%`, `TENSOR%` and `DRAM%` need its
profiling metrics (`DCGM_FI_PROF_*`). What is not measured is `n/a`.

## Other exporters

Give its series and labels. These are the defaults:

```yaml
scry:
  metrics:
    gpu:
      metrics:
        util: DCGM_FI_DEV_GPU_UTIL
        memUsed: DCGM_FI_DEV_FB_USED
        memFree: DCGM_FI_DEV_FB_FREE     # or memTotal
        temp: DCGM_FI_DEV_GPU_TEMP
        power: DCGM_FI_DEV_POWER_USAGE
        memUnit: MiB                     # or bytes
      labels:                            # the first one present is used
        gpu: [gpu]
        uuid: [UUID]
        model: [modelName]
        node: [node, kubernetes_node, Hostname]
        namespace: [exported_namespace, namespace]
        pod: [exported_pod, pod]
        container: [exported_container, container]
        instance: [GPU_I_ID]
      idle: {threshold: 5, window: 10m}  # idle: under 5% for 10 minutes
      temp: {warn: 80, critical: 90}
```
