---
title: Istio meshes
description: Inspect a multi-cluster mesh, its endpoints and its traffic.
---

## Mesh status

`:ctx istio` makes a fleet of the current cluster and the ones its Istio knows. scry finds them from
the remote secrets in Istio's root namespace, and keeps those that a context in your kubeconfig
reaches. It names the rest.

If the root namespace is not `istio-system`:

```yaml
scry:
  istio:
    rootNamespace: istio-control
```

The remote secrets are the ones labelled `istio/multiCluster=true`. scry reads only the API server URL
from each, to match it to a context. It never uses the credentials in them. Listing them needs
[its own permission](/labs/scry/rbac/#istio-meshes).

`:mesh` then shows a row for each cluster. A `!` marks one that disagrees with the others.

| Column | Is |
| --- | --- |
| `HEALTH` | The health of the cluster |
| `EW` | Whether its east-west gateway works |
| `PEERS` | How many other clusters it knows |
| `NETWORK` | Its mesh network |
| `ISTIO` | Its Istio version |
| `REGION` | Its region |
| `CONTEXT`, `MESH-ID` | Shown in the wide view only |

## Endpoints and failover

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

`d` shows the diff of the rules, `t` keeps only the flagged services, and `shift-i` follows the
service's [live traffic](#live-traffic).

It reads services, endpoint slices, destination rules and virtual services on each cluster. See the
[permissions](/labs/scry/rbac/#istio-meshes) this needs.

## Live traffic

`:flow <namespace>/<service>`, or `shift-i` on a service, follows its requests. Each cluster has a
lane, with its share of requests, rate, errors, latency and a cell for every pod. Below it is which
cluster calls which.

| Key | Does |
| --- | --- |
| up, down, `k`, `j` | Move between clusters |
| left, right, `h`, `l` | Move between pods |
| `enter` | Open the pods |
| `esc` | Back |
| `t` | Show the split of traffic |
| `s` | One scale for all lanes, or one each |
| `b` | Bars only |
| `r` | Read again now |
| `d`, `shift-d` | On to `:traffic`, or the workload's drift |

It needs a fleet, and Istio's standard metrics in the
[Prometheus of each cluster](/labs/scry/metrics/). On GKE, a context with its usual `gke_…` name and
no Prometheus source of its own is read from Google Managed Prometheus with your application default
credentials, without setup.

A cluster that cannot be read says why. One that stops answering keeps its last figures, marked
`stale`, and leaves the shares.

### How requests are counted

- Requests are counted once, by the side that served them.
- Errors are responses with a 5xx code. No other status is read, so a gRPC error sent with HTTP 200
  is not counted.
- Pods appear only if your scrape configuration labels them. The label names are configurable.

### Duplicate cluster names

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
