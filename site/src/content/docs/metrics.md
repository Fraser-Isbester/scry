---
title: Metrics
description: Where CPU and memory figures come from, and how to use Prometheus.
---

CPU and memory come from each cluster's `metrics-server`, with nothing to set up. A context can read
them from Prometheus instead, or anything that speaks its API: Thanos, Mimir, VictoriaMetrics, Google
Managed Prometheus.

## Use Prometheus

Name a source, then say which contexts use it:

```yaml
scry:
  metrics:
    sources:
      prom:                      # through the API server, with your own access
        service: {namespace: monitoring, name: prometheus-operated, port: 9090}
      central:                   # straight to a URL. No cluster credentials are sent
        url: https://prometheus.example.com
        caFile: /etc/ssl/prometheus-ca.pem
    contexts:
      prod-euw1: {source: prom}
      prod-use1: {source: central, matchers: 'cluster="use1"'}
```

A `service` source needs `get` on [`services/proxy`](/labs/scry/rbac/#prometheus). A `url` source
needs no access to the cluster.

The first of these that names a source is used:

1. the context's own file
2. `metrics.contexts`
3. the named fleet's `metrics`
4. `metrics.default`
5. `metrics.discover: true`, which looks for a Prometheus or Thanos service in the usual places

## One Prometheus for several clusters

Say which series belong to the context with `matchers`. `${context}` and `${cluster}` are filled in:

```yaml
scry:
  metrics:
    sources:
      thanos:
        service: {namespace: monitoring, name: thanos-query, port: 9090}
        matchers: 'cluster="${context}"'
```

Without it, scry refuses a source that holds more than one cluster, instead of mixing them.

## When a source fails

The header says so beside the figure:

| Shown | Means |
| --- | --- |
| `·prom` | From Prometheus |
| `·prom stale` | The last answer, because there is no new one |
| `·ms fallback` | Prometheus failed and `metrics-server` answered |
| `n/a ·prom ✗` | Nothing to show |

A pod without a reading is `n/a`, never `0`.

## Source settings

| Key | Default | Meaning |
| --- | --- | --- |
| `service` or `url` | | Where it is. One of the two |
| `pathPrefix` | | Added before the API path |
| `matchers` | | Labels that pick this context's series |
| `rateWindow` | `2m` | At least twice the scrape interval. With a 60s scrape, use `4m` |
| `fallback` | `metrics-server` | Or `none` |
| `profile` | `cadvisor` | Or `resource`, for the kubelet's resource endpoint |
| `timeout` | `3s` | For one query |
| `wait` | `1s` | The longest a table waits for figures |
| `ttl` | `15s` | How long an answer is reused |
| `staleAfter` | twice `ttl` | How long an old answer is still shown |
| `caFile`, `insecureSkipVerify` | | TLS, for a `url` |
| `queries` | | Your own PromQL for `podCPU`, `podMEM`, `nodeCPU`, `nodeMEM`. `${matchers}`, `${window}`, `${namespace}` and `${selector}` are filled in |
| `labels` | | What your series call `namespace`, `pod`, `container` and `node` |
| `gpu` | | [GPU series](/labs/scry/gpus/#another-exporter) of this source |
