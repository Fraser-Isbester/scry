# Multi-Cluster Fleets, Istio, Flow, Metrics & GPU

## Multi-cluster

scry connects to several clusters in one session. Tables merge the rows of every cluster, and every action (describe, logs, edit, delete, scale, shell...) goes to the cluster of the row it is run on.

```shell
scry --contexts prod-use1,prod-euw1,prod-apse2   # or --fleet <name>, or @a,b / @* / @istio from inside
```

- The cluster is a detail of a row, not its first column. A `CLUSTER` column sits just before `AGE` (last if there is no `AGE`), so `NAME` starts the row; a custom `CLUSTER` column in `views.yaml` goes where you put it. Rows sort by name, then cluster.
- In the grouped view (`shift-g`), one row stands for an object on every cluster that has it. `CLUSTERS` is a narrow, right-aligned count of those clusters, just before `AGE`; it ends in `?` when a cluster could not be read and may have the object. `ctrl-w` adds `CLUSTER-NAMES` and `BY-CLUSTER` (what a column such as `READY` says on each cluster), each capped at 5 entries then `+N`, as in `alpha|bravo|charlie|delta|echo|+95`.
- A set of clusters is a [fleet](#fleets): named in the config, given on the command line, or picked from the Contexts view.
- The [header](#the-header) shows the fleet, how many of its clusters can be reached and in which state the others are, its CPU and MEM as total usage over total capacity, and how many nodes are ready.
- A cluster that is unreachable is reported, not fatal: its rows go stale, then away, and come back with it.
- A row whose cluster can't be resolved is never acted on through another cluster: the action is refused.
- Read-only is per context. Port-forwards, node shell, sanitize, ServiceAccount policies and Helm work on the cluster of the row they are run on. `:pf` and `:helm` list every cluster of the fleet; a forward holds its local port for the whole host, so the same port can't be forwarded from two clusters (the message names the holder). A node shell needs the `nodeShell` feature gate of the row's own context.
- With Istio, `@istio` finds the clusters of the mesh, `:mesh` shows what each is to it and `:drift` what differs between them: see [Istio multi-cluster](#istio-multi-cluster).

To try it on a laptop, `hack/fleet-kind.sh up 3` creates three [kind](https://kind.sigs.k8s.io) clusters with a workload that differs between them and prints the command to run.


### Fleets

A fleet is a named set of kube contexts that scry connects to in a single session. Define fleets in your scry `config.yaml`:

```yaml
scry:
  fleets:
    prod:
      contexts: [prod-use1, prod-euw1, prod-apse2]
      aliases:            # optional short display names
        prod-use1: use1
      colors:             # optional per-cluster colors
        prod-use1: orange
```

Then pick one at launch:

```shell
scry --fleet prod                     # a fleet from config
scry --contexts prod-use1,prod-euw1   # ad-hoc fleet, comma separated and/or repeated
scry --fleet prod --context prod-euw1 # --context selects the current context, which must be a member
```

Without `--context`, the current context is the first listed one; the kubeconfig current-context plays no part. Unknown contexts, aliases that collide, or keys not listed in `contexts` abort startup with an error.

The fleet can be changed from inside scry. The `@` argument of a command, and the `:ctx` command, take:

```text
:pods @prod-use1                  # one context: switch to it (leaves the fleet)
:pods @prod-use1,prod-euw1        # ad-hoc fleet; the current context stays current if it is a member, else the first one is
:ctx prod-use1,prod-euw1          # same, with the context command
:ctx *                            # every context of the kubeconfig, the current one stays current
:pods @fleet:prod  /  :ctx fleet:prod   # a fleet from config
```

Members can also be added and removed one at a time, without dialing again the clusters that stay. Only the contexts that join are connected, only the ones that leave are closed:

| Selector                          | Effect                                                                                       |
|-----------------------------------|----------------------------------------------------------------------------------------------|
| `@+dev` / `:ctx +dev`             | Add a member. On a single cluster, the fleet is the current context plus `dev`.              |
| `@-dev` / `:ctx -dev`             | Remove a member. Down to one, scry leaves fleet mode.                                         |
| `@+a,-b`                          | Add and remove in one go. Signed and plain names can't be mixed in one selector.             |

Names are contexts or the aliases of members. Adding a member, or removing a context that is not one, changes nothing and says so. Removing the current context moves it to the next member in the listed order, and the flash says which. Removing every member is refused, and so is an unknown context. Quote a context whose name starts with a sign, as in `@"+odd"`.

Save the fleet you built with `:fleet save <name>`: it is written to `scry.fleets.<name>` in `config.yaml`, with the contexts in their current order and the aliases and colors they already had, and the header shows the name instead of `ad-hoc`. A name that is already used asks before it is replaced; names are letters, digits, `.`, `_` and `-`. `:fleet` lists the fleets of the config (the active one is marked, `enter` uses one, `ctrl-d` or `:fleet rm <name>` deletes it once confirmed).

In the Contexts view (`:ctx`), mark contexts with `space` and press `u` ("Use as Fleet") to make them the fleet. The context under the cursor becomes the current context if marked, else the current one if marked, else the first marked. The `FLEET` and `HEALTH` columns show membership and session health. Members can't be deleted or renamed. An unknown context or fleet is reported and changes nothing.

In a fleet:

| Action                                   | Command         | Comment                                             |
|------------------------------------------|-----------------|-----------------------------------------------------|
| Use the marked contexts as the fleet     | `u`             | Contexts view                                       |
| Add / remove members                     | `:ctx +a` `-b`  | Also `@+a`, `@-b` after any command                 |
| Save the fleet / list / delete           | `:fleet save <name>` `:fleet` `:fleet rm <name>` |                                    |
| Logs of a workload from every cluster    | `Shift-M`       | Pods and workloads                                  |
| What differs between clusters            | `Shift-D`       | Deployments/StatefulSets/DaemonSets, or `:drift`    |
| Back to one cluster                      | `:ctx <name>`   |                                                     |

Table titles count the clusters that answered (`⎈2/3`). A fleet table is painted as soon as a cluster has answered, and clusters still to be listed are counted apart (`⎈2/2|+1…`): they are not failures. In the header, CPU and MEM are the fleet's total usage over its total capacity, over the clusters that report metrics (a `⎈2/3` after them says when some do not). A plugin or hotkey receives the context of the row it runs on in `$CONTEXT`.

A deployment, stateful set, daemon set, service or namespace that lives on several clusters is one row, with a `CLUSTERS` column that tells which and how each fares. `Shift-G` toggles it for the session, and `:fleet mode on|off` keeps the choice in the config. A row of several clusters reads across them as one big cluster:

| On a row of several clusters | Result                                                                                                  |
|------------------------------|---------------------------------------------------------------------------------------------------------|
| `enter`                      | The pods of every cluster that has it, each by what its own object selects. A cluster that can't be read is shown failing. On a namespace: uses it for the whole fleet |
| `z` (deployments)            | The replica sets of every cluster                                                                       |
| `l`, `p`, `Shift-M`          | Logs of the workload on every cluster (workloads, not services)                                         |
| `d`, `y`                     | The first cluster that has it, titled `Describe(shop/api @alpha · 1/3)`. `tab` and `shift-tab` step to the next and previous cluster |
| `f`, `Shift-J`               | The first cluster that has a port-forward, or an owner                                                  |

What changes a cluster (delete, edit, scale, restart, set image, port-forward, shell...) is refused on such a row with `<Action> acts on one cluster: Shift-G shows a row per cluster`, and nothing reaches any cluster. With a row per cluster, every action goes to the cluster of its row.

The grouped view is on by default. `scry.fleetView.grouped: false` turns it off, and `scry.fleetView.ungrouped` lists more resources whose rows stay one per cluster:

```yaml
scry:
  fleetView:
    grouped: true
    ungrouped: [events]
```

### Istio multi-cluster

- `:ctx istio` / `:pods @istio` make the fleet out of the current context plus every cluster its Istio holds a remote secret for (`istio/multiCluster=true` in the Istio root namespace) that has a context in your kubeconfig, matched by API server URL. The current context stays current. The summary names the peers without a context.
- `:mesh` (alias `:istio`) shows one row per cluster: health, east-west gateway (`EW`), how many remote clusters it holds secrets for (`PEERS`, with a `!` on a cluster that disagrees with the others on that number), network, version/revisions and region. The context and the Istio mesh ID are there with `ctrl-w`. `enter` shows the root namespace pods.
- `:drift [ns]`, or `Shift-D` on deployments, statefulsets and daemonsets of a fleet, lists the workloads present in several clusters and what differs: `missing`, `image`, `replicas` (not flagged when an HPA targets it, shown as `~3|3|5`), `rev` (Istio revision) and `spec` (the rest of the pod template, ignoring what legitimately differs per cluster). `enter` shows the workload of every cluster, `d` diffs the pod templates, `t` shows the drifted ones only. The title reads `drift(ns)[drifted/total]`.
- `:traffic [ns]` (alias `:tf`), or `Shift-T` on a service of a fleet, shows where traffic to a service can go across the clusters: `ENDPOINTS` ready/total, `LOCALITIES` of the ready endpoints, `FAILOVER` (`locality`, `outlier` or `none`, per cluster when they disagree) and the `VS` count, one `|`-separated slot per cluster in fleet order (summed up beyond four clusters). `FLAGS` come after where traffic can go, so that a narrow screen cuts them first. They list `no-endpoints`, `single-cluster`, `no-outlier` (locality failover without outlier detection), `dr-drift` / `vs-drift` (DestinationRules or VirtualServices that differ), `global-off` (exported to its own namespace only) and `ew-down` (a cluster holding the service has no working east-west gateway, and peers in another Istio network need one to reach it). `enter` shows the service of every cluster, `d` diffs the rules, `t` shows the flagged ones only. `:mesh` has an `EW` column for the east-west gateway of each cluster.
- `:flow <ns>/<svc>` (alias `:inbound`), or `Shift-I` on a service of a fleet, follows the requests a service serves, one lane per cluster: a share bar, requests per second, the share of 5xx, the median and 99th percentile latency, a trend, and a cell per pod coloured by the load it serves. A table below it says which cluster calls which. See [Flow](#flow).
- The Istio root namespace defaults to `istio-system`: `scry.istio.rootNamespace` changes it.
- scry never uses the credentials of a remote secret: they are istiod's. Only the API server URL is read from them, and a peer is only used if one of your own contexts reaches the same server.

### Flow

`:flow <ns>/<svc>` shows the traffic a service of an Istio mesh serves, cluster by cluster, side by side. It works with
no configuration at all on a mesh of sidecars: it reads the stats the sidecars of the service's pods serve themselves,
through the API server, with your own credentials. A Prometheus bound to a cluster (see
[Metrics sources](#metrics-sources)) is read instead whenever it has the service, as it is cheaper and survives the
churn of pods; a cluster whose Prometheus has no series for the service falls back to the sidecars. Which one a lane
read is in its `SRC` column and in the status corner (`▶ alpha · sidecars`, `▶ alpha · prom`).

- `up`/`down` or `j`/`k` move between clusters, `left`/`right` or `h`/`l` between pods.
- `enter` on a pod shows it in the pods view, on a cluster shows the pods of the service there.
- `d` goes on to `:traffic` for the service, `Shift-D` to the drift of the workload of the pod under the cursor.
- `b` shows the bars only, `t` switches to the traffic split, `s` switches the scale between shared and per lane, `r` samples now, `esc` goes back.

`Shift-I` follows a service across clusters, so it is for a fleet only (scry started with several contexts): it is
listed in the hints of the services of a fleet, and works, unlisted, in `:traffic`; with one context it says so.

A cluster that cannot be read says so by name and why, and is never shown as zero, nor as another cluster's figures:
`no data` (no sidecars and no Prometheus source, or the service is not there), `failed` (the query or the pods could not be read, with
the cause), `down`, `slow` or pending. A cluster whose source stops answering shows its last figures marked `stale` and
without a share, for as long as the source allows (`staleAfter`); after that it says why it has no data. Shares are of
the clusters that answered now, and the footer names the split: `share of 1/3 clusters · 1 stale · 1 no data`. A flow
into or out of a stale cluster is marked `~`. A source is only read by its own cluster.

The error rate counts HTTP 5xx only: gRPC errors answered with HTTP 200 are not counted.

Istio names a cluster in the mesh by its cluster ID (the `CLUSTER_ID` of istiod, which `clusterName` sets in the
installation; the view calls it the mesh ID), `Kubernetes` unless configured. When two clusters of the fleet have the
same one, the flows from it can't be told apart: they are not attributed to a cluster, and the view says which clusters
share the ID. Give each cluster its own unique `clusterName` to get them.

A Prometheus that holds the series of several clusters is read with the cluster ID in the selector only when no other
cluster of the fleet reports the same ID. Otherwise the clusters can't be told apart by it: set `matchers` on the
source of each cluster (such as `cluster="${context}"`), or the cluster says `matchers required` instead of showing
figures that may be another cluster's. Only the clusters of the fleet are checked: if the Prometheus also holds
a cluster outside the fleet that reports the same ID, nothing tells the two apart, and `matchers` are the only way to.

How the service is sampled is tuned under `scry.metrics.traffic`, every key optional:

```yaml
scry:
  metrics:
    traffic:
      interval: 5s     # time between two samples
      window: 1m       # the window of rate()
      timeout: 4s      # bounds a sample
      lookback: 1h     # how far back a service must have reported to count as meshed
      history: 120     # samples kept for the trend
      metrics:
        requests: istio_requests_total
        duration: istio_request_duration_milliseconds_bucket
      labels:
        pod: [pod, kubernetes_pod_name, pod_name]   # the first a series has wins
```

Reading the sidecars needs `get` on `pods/proxy` in the namespace of the service, on each cluster (scry asks the API
server for `GET /api/v1/namespaces/<ns>/pods/<pod>:15090/proxy/stats/prometheus`, the Envoy stats in Prometheus text
format, of the ready pods of that service and of no other, and only through the connection of the cluster that has
them). For instance:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: scry-flow-sidecars}
rules:
  - apiGroups: [""]
    resources: ["pods/proxy"]
    verbs: ["get"]
```

Bind it with a `RoleBinding` in the namespaces you want to follow, or with a `ClusterRoleBinding` for all. A cluster
where it is not allowed says `failed · sidecars: forbidden: needs get on pods/proxy`. It is a read, so a read-only
context allows it too. Its limits:

- Rates are made by scry from reads of the counters over `window`, so the first sample of a service says `measuring`,
  and the figure of the second is that of the one interval there is. A pod whose proxy restarted starts over from its
  restart. When every pod fails in a round, the last figures stay as `stale` for as long as Prometheus ones would, and
  then the lane `failed`s with the cause.
- Every sample reads every ready pod of the service (8 at a time, per cluster). Past 40 pods it reads the first 40 by name, scales
  the totals to all of them and says so in the source: `sidecars ~40/212` (`~40/1k` for a thousand pods). Pods that did not answer are scaled for
  the same way: `sidecars 37/40`. A pod's own figure is never scaled.
- Only sidecars: in ambient mode there is nothing to read (`no sidecars`), and a Prometheus is needed.
- Latency is the median and 99th percentile of the buckets of all the pods read, as Prometheus would interpolate them.

What it assumes of your Prometheus, when you bind one:

- The series are those of the Istio sidecars, read as `reporter="destination"`, so that a request is counted once.
- Istio does not label the pod that served a request: it comes from your scrape configuration, as one of the pod
  labels above. Without it the lanes are drawn and the pod cells say they are not measured.
- A Prometheus holding several clusters needs a `matchers` entry on the source (`cluster="${context}"`), unless
  every cluster of the fleet has its own cluster ID, which then tells the series apart as `destination_cluster`.
- Ambient mode is not supported: its ztunnel does not report these series.

### Metrics sources

By default the CPU and MEM columns and the header read the in cluster `metrics-server`. A context can read
them from Prometheus (or Thanos, Mimir, VictoriaMetrics, Google Managed Prometheus...) instead. With nothing
configured, metrics-server is used.

Define sources and bind them to contexts in `$XDG_CONFIG_HOME/scry/config.yaml`:

```yaml
scry:
  metrics:
    # Source of the contexts nothing else binds. Blank means metrics-server.
    default: ""
    # Look for a Prometheus Service on the contexts that are not bound (see below).
    discover: false
    sources:
      # Reached through the API server's service proxy, with your own kube credentials.
      prom:
        type: prometheus
        service: {namespace: monitoring, name: prometheus-operated, port: 9090, scheme: http}
      # One Prometheus holding several clusters: say which series are the context's.
      thanos:
        service: {namespace: monitoring, name: thanos-query, port: 9090}
        matchers: 'cluster="${context}"'    # ${context} and ${cluster} are expanded per context
        rateWindow: 4m                      # at least twice the scrape interval, see below
        fallback: none                      # metrics-server | none (the default is metrics-server)
      # A URL no credentials of the kubeconfig are ever sent to.
      direct:
        url: https://prometheus.example.com
        pathPrefix: /prometheus
        caFile: /etc/ssl/prometheus-ca.pem  # or insecureSkipVerify: true
    contexts:
      prod-eu: {source: prom}
      prod-us: {source: thanos, matchers: 'cluster="us-east-1"'}
      dev:     {source: metrics-server}     # explicitly the default
  fleets:
    prod:
      contexts: [prod-eu, prod-us]
      metrics: {source: thanos}             # members of this fleet that are not bound above
```

A context can bind its own source in `$XDG_DATA_HOME/scry/clusters/<cluster>/<context>/config.yaml`:

```yaml
scry:
  metrics: {source: thanos, matchers: 'cluster="lab-1"'}
```

The first binding that applies wins: the context's own file, `metrics.contexts`, the fleet's `metrics` (while the fleet
is the named one it was started as: adding a member makes it ad-hoc), `metrics.default`, then `discover`.

Per source, the other settings and their defaults are: `profile` (`cadvisor`, or `resource` for the kubelet resource
endpoint), `timeout: 3s` (one query), `wait: 1s` (the longest a table refresh waits for Prometheus), `ttl: 15s` (answers
are cached and shared), `staleAfter: 2×ttl`, `rateWindow: 2m`, `fallback: metrics-server`, and `queries`/`labels` to
adapt the PromQL to your series (`${matchers}`, `${window}`, `${namespace}` and `${selector}` are expanded in the queries).
The `gpu` section of `scry.metrics` (also per source) names the series of a GPU exporter, DCGM by default.

- **RBAC:** through a `service`, your user needs `get` on `services/proxy` in the Prometheus namespace, for example
  ```yaml
  rules:
  - apiGroups: [""]
    resources: ["services/proxy"]
    resourceNames: ["prometheus-operated:9090", "http:prometheus-operated:9090"]
    verbs: ["get"]
  ```
  Only `GET` is used, never `create`. A `url` source needs no kube permission. Discovery only reads Service objects.
- **Several clusters in one Prometheus:** without `matchers`, scry checks the source for a `cluster` label with more than
  one value and then refuses to show anything (the metrics failed) rather than mix clusters.
- **Scrape interval:** `rateWindow` must cover at least two scrapes of the kubelet. With a 60s scrape (as on Google
  Managed Prometheus) use `4m`. A pod with no sample shows `n/a`, never `0`.
- **Discovery** (`discover: true`, or `source: discover` in a binding) looks for a Prometheus or Thanos Service by label
  and then in the usual places (`monitoring/prometheus-operated`, `monitoring/prometheus-k8s`, `gmp-public/frontend`...),
  and probes it. It is off by default; the result is remembered for 10 minutes.

When a source is not fine, scry tells so instead of showing something wrong:

- Pod, node and container rows with no sample show `n/a` in place of `0`.
- The header marks the figures: `CPU: 12% ·prom`, `12% ·prom stale` (the last answer is served for up to `staleAfter`),
  `12% ·ms fallback` (Prometheus failed and metrics-server answers) and `n/a ·prom ✗` (nothing to show).
- In a fleet, CPU and MEM keep their `(n/m)` suffix, the number of members measured, and a `Metrics` row counts the
  sources: `prom 3 · ms 1 · failed 1 (prod-us)`. It only appears when a member does not use the default source.
- A change of state (failed, stale, fallback, back to normal) is flashed once, with the error and the context.

### GPU

scry shows the GPUs the pods ask for with no setup: the nodes' `nvidia.com/gpu`, `nvidia.com/gpu.shared`, `amd.com/gpu`
and `gpu.intel.com/i915` resources. How busy they are comes from a GPU exporter scraped by a Prometheus source (see
[Metrics sources](#metrics-sources)). The [DCGM exporter](https://github.com/NVIDIA/dcgm-exporter) is what is expected
unless told otherwise. metrics-server knows nothing of GPUs, so a context bound to it shows allocation only.

```yaml
scry:
  metrics:
    sources:
      prom:
        service: {namespace: monitoring, name: prometheus-operated, port: 9090}
    contexts:
      gpu-lab: {source: prom}
    # The defaults, which suit DCGM. Set for all sources here, or in a source as `gpu:`.
    gpu:
      metrics:
        util: DCGM_FI_DEV_GPU_UTIL
        memUsed: DCGM_FI_DEV_FB_USED
        memFree: DCGM_FI_DEV_FB_FREE
        # memTotal: ...                   # none by default: used + free
        temp: DCGM_FI_DEV_GPU_TEMP
        power: DCGM_FI_DEV_POWER_USAGE
        memUnit: MiB                      # MiB | bytes
      labels:                             # the first label of the list that is set wins
        gpu: [gpu]
        uuid: [UUID]
        model: [modelName]
        node: [node, kubernetes_node, Hostname]
        namespace: [exported_namespace, namespace]
        pod: [exported_pod, pod]
        container: [exported_container, container]
        instance: [GPU_I_ID]
      idle: {threshold: 5, window: 10m}   # idle: a pod that ran for 10m has not used its GPU above 5% in all that time
      temp: {warn: 80, critical: 90}
```

Other exporters are told the same way: name their series and labels. When one Prometheus holds several clusters, the
source's `matchers` apply to the GPU series too.

**`:gpu`** (alias `gpus`) lists the devices of every cluster of the fleet, or of the one cluster, busiest first:
`NODE`, `GPU`, `MODEL`, `UTIL`, `MEM`, `%MEM`, `TEMP`, `POWER`, `NAMESPACE`, `POD`, `IDLE`, `CLUSTER` (fleet only) and `AGE`.
A device turns orange from 90% utilization or at `temp.warn`, red at `temp.critical`, and a GPU that idles is highlighted;
a row not read for 2 minutes is dimmed. Idle is told only once the pod has run for the whole `idle.window`. The title counts what is shown and what it adds up to (`8 · alloc 6/8 · util 60% · idle 1`); it tells less as the
screen narrows. If the table is wider than the screen, `MODEL`, `%MEM`, `POWER`, `AGE` and then `NAMESPACE` leave first.

| Key       | Action                                              |
|-----------|-----------------------------------------------------|
| `Shift-G` | One row per node instead of one per GPU             |
| `i`       | Only the allocated GPUs that idle                   |
| `Shift-U` | Sort by utilization                                 |
| `Shift-T` | Sort by temperature                                 |
| `Enter`   | The pod that holds the GPU, or the pods of the node |

Rows with no figure sort last, whichever way the column is sorted.

**Pod and node tables.** A cluster whose nodes have GPUs gets more columns on its pods and nodes, and nothing else
changes: without GPUs a table has none, and the clusters of a fleet that have none leave them blank.

- Pods: `GPU` (the GPUs the pod asks for), `GPU%` (their average utilization) and `GMEM` (the memory they use).
  A pod that asks for no GPU has nothing there.
- Nodes: `GPU` (asked for out of the GPUs the node has, `2/4`), `GPU%` and `GMEM%` (the memory used out of the memory
  the node's GPUs have).

What is not known is `n/a`, never `0`: a cluster with no source, or an exporter that has not answered for the pod.

**Header.** A cluster with GPUs tells `GPU:  alloc 2/4 · util 41%` in the place of its `Cluster` row, which the header has
no height for. The fleet adds up its members: `GPU:  alloc 37/64 · util 41% · 3 idle`. `util` is left out while nothing
measures it, `idle` while no GPU idles, and `(2/3)` follows when only 2 of 3 members report the figures. The line is not
shown when no cluster has a GPU.

**Without a source** the allocation is all that is known: the columns, the header and `:gpu` tell what is asked for, the
figures are `n/a` and the title of `:gpu` says `no GPU metrics` (and for which clusters of a fleet). A source that fails is
named in the title, as `!name`.

- **Cost:** a cluster without GPU nodes is not asked for them. The nodes are listed once more to tell, and nothing else.
- **RBAC:** the nodes and pods are read as the tables do, and the exporter's series through the same `services/proxy`
  permission as the other metrics.
