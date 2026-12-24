---
title: Keys
description: Every key, by view.
---

`?` shows the keys of the view you are on, with your own [hotkeys](/labs/scry/customize/#hotkeys) and
[plugins](/labs/scry/plugins/). Keys that change something are missing in a read-only context.

## Everywhere

| Key | Does |
| --- | --- |
| `:` | Type a command |
| `/` | Filter |
| `?` | Help |
| `esc`, `q` | Back |
| `:q`, `ctrl-c` | Quit |
| `-` | The last command |
| `[`, `]` | Back and forward through the commands |
| `ctrl-a` | Resource names and aliases |
| `ctrl-v` | Contexts, unreachable first |
| `ctrl-e` | The full header |
| `ctrl-g` | The breadcrumbs |
| `ctrl-r` | Reload |
| `ctrl-x`, `ctrl-y` | [The agent](/labs/scry/agent/) |

## In a table

| Key | Does |
| --- | --- |
| `j`, `k`, arrows | Down and up |
| `g`, `shift-g` | Top, bottom. In a fleet, `shift-g` [groups clusters](/labs/scry/fleets/#one-row-for-a-workload) |
| `ctrl-f`, `ctrl-b` | Page down, page up |
| `enter` | Go into the row |
| `d`, `y` | Describe, YAML |
| `e` | Edit |
| `ctrl-d` | Delete, once confirmed |
| `c`, `n` | Copy the name, the namespace |
| `w` | Go to the row's namespace |
| `0` to `9` | All namespaces, or a recent one |
| `shift-j` | Go to the owner |
| `space`, `ctrl-space`, `ctrl-\` | Mark, mark a range, clear |
| `ctrl-w` | Wide columns |
| `ctrl-z` | Only what has a problem |
| `ctrl-s` | Save the table to a file |
| `shift-n`, `shift-a`, `shift-s`, `shift-p` | Sort by name, age, status, namespace |
| `shift-left`, `shift-right`, `shift-o` | Pick a column, sort by it |

## Pods and containers

| Key | Does |
| --- | --- |
| `l`, `p` | Logs, logs before the last restart |
| `s`, `a` | Shell, attach |
| `shift-f`, `f` | Forward a port, show the forwards |
| `t` | Copy files |
| `i` | Set the image |
| `o` | Show the node |
| `ctrl-k` | Kill without asking |
| `z` | Delete the pods that completed or failed, once confirmed |

## Workloads

| Key | Does | On |
| --- | --- | --- |
| `l`, `p` | Logs of every pod | All |
| `s` | Scale | Deployments, stateful sets |
| `r` | Restart | Deployments, stateful sets, daemon sets |
| `i` | Set the image | Deployments, stateful sets, daemon sets |
| `z` | Replica sets | Deployments |
| `ctrl-l` | Roll back to it | Replica sets |
| `t`, `s` | Run now, suspend or resume | Cron jobs |

## Other resources

| Key | Does | On |
| --- | --- | --- |
| `c`, `u`, `r` | Cordon, uncordon, drain | Nodes |
| `s` | [Shell](/labs/scry/logs/#a-shell-on-a-node), if allowed | Nodes |
| `u` | Use it | Namespaces |
| `x` | Decode | Secrets |
| `enter` | The rules it grants | Service accounts, users, groups |
| `r`, `v` | History, values | Helm releases |
| `r` | Roll back to it | Helm history |
| `ctrl-d` | Stop it | Port-forwards |

## In a fleet

| Key | Does | On |
| --- | --- | --- |
| `shift-g` | One row for all clusters, or one each | Tables that can be grouped |
| `shift-m` | Logs from every cluster | Pods, workloads |
| `shift-d` | [Drift](/labs/scry/fleets/#what-differs) | Workloads |
| `shift-t`, `shift-i` | [Traffic, flow](/labs/scry/mesh/) | Services |
| `space`, `u` | Mark contexts, make them the fleet | Contexts |

## In text

| Key | Does |
| --- | --- |
| `/`, `n`, `shift-n` | Search, next, previous |
| `r` | Keep it up to date |
| `m` | Show managed fields |
| `f` | Full screen |
| `c`, `ctrl-s` | Copy, save |

The keys of [logs](/labs/scry/logs/#logs), [GPUs](/labs/scry/gpus/),
[flow](/labs/scry/mesh/#where-traffic-goes) and the
[agent panel](/labs/scry/agent/#keys-in-the-panel) are on their own pages.
