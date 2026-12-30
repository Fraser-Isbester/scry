---
title: Fleets
description: Work with several clusters in one table.
---

A fleet is a set of contexts that scry connects to at once. Their rows share one table, and every
action goes to the cluster of the row it is run on.

## Start a fleet

```sh
scry --contexts prod-use1,prod-euw1
```

Give the ones you use often a name, in `config.yaml`:

```yaml
scry:
  fleets:
    prod:
      contexts: [prod-use1, prod-euw1, prod-apse2]
      aliases: {prod-use1: use1}      # optional short names
      colors: {prod-use1: orange}     # optional colours
```

```sh
scry --fleet prod
```

The first context listed is the current one. `--context` picks another member.

## Change the fleet

| Command | Does |
| --- | --- |
| `:ctx a,b` | Make `a` and `b` the fleet |
| `:ctx *` | Every context of your kubeconfig |
| `:ctx fleet:prod` | A fleet from the configuration |
| `:ctx +dev`, `:ctx -dev` | Add or remove one. The others stay connected |
| `:ctx istio` | The current cluster and [its mesh peers](/labs/scry/mesh/) |
| `:ctx a` | Back to one cluster |
| `:fleet save <name>` | Keep this fleet in the configuration |
| `:fleet` | List the saved ones. `enter` uses one, `ctrl-d` deletes it |
| `:fleet rm <name>` | Delete a saved fleet |
| `:fleet mode on`, `:fleet mode off` | Group rows across clusters by default, or not |

After any other command, `@` does the same: `:pods @a,b`, `:pods @+dev`, `:pods @fleet:prod`.

In `:ctx` you can also mark contexts with `space` and press `u`. `ctrl-v` opens that view from
anywhere with the unreachable clusters first.

## Grouped rows

A deployment that runs on four clusters is one row, and its numbers are the sum. `CLUSTERS` counts
where it is. A `?` after a number means that a cluster could not be read and may change it.

`ctrl-w` names the clusters and shows what each one says. `shift-g` switches to a row for each
cluster and back, and `:fleet mode off` makes that the default.

| On a shared row | You get |
| --- | --- |
| `enter` | The pods from every cluster |
| `l` | The [logs](/labs/scry/logs/) from every cluster |
| `d`, `y` | The first cluster's. `tab` steps through the others |
| Anything that writes | A refusal. `shift-g`, then pick the cluster |

Pods, nodes, events, replica sets, jobs, endpoints, endpoint slices, leases, persistent volumes,
certificate signing requests and custom resource definitions always have a row for each cluster. Add
to them with:

```yaml
scry:
  fleetView:
    ungrouped: [configmaps]
```

Name a resource as `deployments`, `apps/deployments` or `apps/v1/deployments`.

## Drift

`:drift`, or `shift-d` on a workload, compares the deployments, stateful sets and daemon sets of the
fleet.

![The drift view. Eleven of fifteen deployments differ: most in replicas, three are missing from a cluster, and one runs two images.](../../assets/drift.png)

These are simulated clusters: `go run ./hack/fleetlab -profile shop`.

`DRIFT` says what is different:

| Value | Means |
| --- | --- |
| `missing` | Not on every cluster |
| `image` | Different images |
| `replicas` | Different counts. Not reported when an autoscaler sets them, which `~` marks |
| `rev` | Different Istio revisions |
| `spec` | Anything else in the pod template |

`d` shows the diff, `t` hides what matches, and `enter` opens the workload on every cluster.

## Unreachable clusters

The rest carry on. The header counts it as offline, its rows are marked stale and then leave, and
they return when it does. An action on a cluster that cannot be reached is refused, never sent to
another.
