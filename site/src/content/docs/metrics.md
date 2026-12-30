---
title: Metrics
description: Where CPU and memory figures come from, and how to use Prometheus.
---

CPU and memory come from each cluster's `metrics-server`, with nothing to set up. A context can read
them from Prometheus instead, or anything that speaks its API: Thanos, Mimir, VictoriaMetrics, Google
Managed Prometheus.

The same source feeds the [GPU view](/labs/scry/gpus/) and [live mesh traffic](/labs/scry/mesh/#live-traffic).
The settings go in the [configuration file](/labs/scry/config/).

## Use Prometheus

Name a source, then say which contexts use it:

```yaml
scry:
  metrics:
    sources:
      central:                   # straight to a URL. No cluster credentials are sent
        url: https://prometheus.example.com
        caFile: /etc/ssl/prometheus-ca.pem
      prom:                      # through the API server, with your own access
        service: {namespace: monitoring, name: prometheus-operated, port: 9090}
    contexts:
      prod-euw1: {source: prom}
      prod-use1: {source: central, matchers: 'cluster="use1"'}
```

Use a `url` where you can: it needs no access to the cluster. A `service` source needs `get` on
[`services/proxy`](/labs/scry/rbac/#prometheus).

The first of these that names a source is used:

1. the context's own file
2. `metrics.contexts`
3. the named fleet's `metrics`
4. `metrics.default`
5. `metrics.discover: true`, which looks for a Prometheus or Thanos service in the usual places

## Discovery

With `metrics.discover: true`, scry looks for a service that:

- has the label `app.kubernetes.io/name` set to `prometheus` or `thanos-query`,
  `operated-prometheus=true` or `app=kube-prometheus-stack-prometheus`, or
- is one of the usual names, such as `monitoring/prometheus-operated`, `monitoring/prometheus-k8s`,
  `monitoring/thanos-query` or `gmp-public/frontend`.

It uses the first that answers, and remembers the outcome for 10 minutes. It reads the service through
the API server, so it needs the same [`services/proxy`](/labs/scry/rbac/#prometheus) access as a
`service` source.

## One Prometheus for several clusters

Say which series belong to the context with `matchers`. `${context}` and `${cluster}` are filled in:

```yaml
scry:
  metrics:
    sources:
      thanos:
        url: https://thanos.example.com
        matchers: 'cluster="${context}"'
```

Without it, scry refuses a source that holds more than one cluster, instead of mixing them.

## Troubleshooting

The header shows the problem beside the figure:

| Shown | Means |
| --- | --- |
| `·prom` | From Prometheus |
| `·prom stale` | The last answer, because there is no new one |
| `·ms fallback` | Prometheus failed and `metrics-server` answered |
| `n/a ·prom ✗` | Nothing to show |

A pod without a reading shows `n/a`.

## Source settings

| Key | Default | Meaning |
| --- | --- | --- |
| `service` or `url` | | Where it is. One of the two. A `service` takes `namespace`, `name`, `port` and an optional `scheme` |
| `pathPrefix` | | Added before the API path |
| `matchers` | | Labels that pick this context's series |
| `rateWindow` | `2m` | At least twice the scrape interval. With a 60s scrape, use `4m` |
| `fallback` | `metrics-server` | Or `none` |
| `profile` | `cadvisor` | Or `resource`, for the kubelet's resource endpoint |
| `timeout` | `3s` | For one query |
| `wait` | `1s` | The longest a table waits for figures |
| `ttl` | `15s` | How long an answer is reused |
| `staleAfter` | twice `ttl` | How long an old answer is still shown |
| `caFile`, `insecureSkipVerify` | | TLS, for a `url`. Not allowed with a `service` |
| `queries` | | Your own PromQL for `podCPU`, `podMEM`, `nodeCPU`, `nodeMEM`. `${matchers}`, `${window}`, `${namespace}` and `${selector}` are filled in |
| `labels` | | What your series call `namespace`, `pod`, `container` and `node` |
| `gpu` | | [GPU series](/labs/scry/gpus/#other-exporters) of this source |
