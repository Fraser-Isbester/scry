---
title: Istio meshes
description: See a multi-cluster mesh, where traffic can go and where it goes.
---

## Open the mesh

`:ctx istio` makes a fleet of the current cluster and the ones its Istio knows. scry finds them from
the remote secrets in Istio's root namespace, and keeps those that a context in your kubeconfig
reaches. It names the rest.

If the root namespace is not `istio-system`:

```yaml
scry:
  istio:
    rootNamespace: istio-control
```

`:mesh` then shows a row for each cluster: its health, network, Istio version and region, whether its
east-west gateway works (`EW`), and how many other clusters it knows (`PEERS`). A `!` marks one that
disagrees with the others.

## Where traffic can go

`:traffic [namespace]`, or `shift-t` on a service, shows the ready endpoints of each service on each
cluster, and what happens when they are gone. `FLAGS` is where to look first:

| Flag | Means |
| --- | --- |
| `no-endpoints` | Nothing is ready to answer |
| `single-cluster` | Only on one cluster |
| `no-outlier` | Fails over by locality, but without the outlier detection that would trigger it |
| `dr-drift`, `vs-drift` | Destination rules or virtual services differ between clusters |
| `global-off` | Exported to its own namespace only |
| `ew-down` | A cluster that has the service has no working east-west gateway |

`d` shows the diff of the rules, and `t` keeps only the flagged services.

## Where traffic goes

`:flow <namespace>/<service>`, or `shift-i` on a service, follows its requests. Each cluster has a
lane, with its share of requests, rate, errors, latency and a cell for every pod. Below it is which
cluster calls which.

| Key | Does |
| --- | --- |
| arrows | Move between clusters and pods |
| `enter` | Open the pods |
| `t` | Show the split of traffic |
| `s` | One scale for all lanes, or one each |
| `b` | Bars only |
| `r` | Read again now |
| `d`, `shift-d` | On to `:traffic`, or the workload's drift |

It needs a fleet, and Istio's standard metrics in the
[Prometheus of each cluster](/labs/scry/metrics/). On GKE, a context with its usual `gke_…` name is
read from Google Managed Prometheus with your application default credentials, without setup.

A cluster that cannot be read says why. One that stops answering keeps its last figures, marked
`stale`, and leaves the shares.

### What the numbers mean

- Requests are counted once, by the side that served them.
- Errors are HTTP 5xx. A gRPC error sent with HTTP 200 is not counted.
- Ambient mode is not supported: ztunnel does not report these metrics.
- Pods appear only if your scrape configuration labels them. The label names are configurable.

### Clusters that share a name

Istio calls every cluster `Kubernetes` unless you set `clusterName`. Two with the same name cannot be
told apart, so scry does not attribute traffic to either. Give each its own. If one Prometheus holds
several clusters, set [`matchers`](/labs/scry/metrics/#one-prometheus-for-several-clusters).

### Settings

These are the defaults:

```yaml
scry:
  metrics:
    traffic:
      interval: 5s      # between readings
      window: 1m        # the rate is over this long
      timeout: 4s
      lookback: 1h      # a service silent for longer is not in the mesh
      history: 120      # readings kept for the trend
      metrics:
        requests: istio_requests_total
        duration: istio_request_duration_milliseconds_bucket
      labels:
        pod: [pod, kubernetes_pod_name, pod_name]
```
