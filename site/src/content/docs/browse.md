---
title: Browse and edit resources
description: Move between resources, filter and sort them, and act on them.
---

## Navigation

Type `:` and a resource: its plural, singular, short name or alias. `ctrl-a` lists them all. Custom
resources work like any other.

| Command | Shows |
| --- | --- |
| `:pod` | Pods, in the namespace you are in |
| `:pod shop` | Pods in `shop` |
| `:pod /api` | Pods matching `api` |
| `:pod shop -f api` | Pods in `shop`, fuzzy-matched against `api` |
| `:pod app=api,env=prod` | Pods with those labels |
| `:pod @staging` | Pods of the `staging` context, and switches to it |
| `:ns` | Namespaces. `u` uses one, `enter` opens it |
| `:ctx` | Contexts. `:ctx staging` switches straight to one |
| `:workload` | Workloads, pods and services in one table |
| `:helm` | Helm releases. `r` shows the history of one, `v` its values |

`-` returns to the last command, like `cd -`. `[` and `]` walk back and forward through them. The
number keys jump to your recent namespaces, and `0` to all of them.

## Filtering

Type `/`, then:

| Filter | Keeps |
| --- | --- |
| `api\|web` | Rows matching the regular expression |
| `!api` | Rows that do not match |
| `-l app=api` or `app=api` | Rows with the label |
| `-f api` | Rows that fuzzy-match |

`esc` or `q` clears it. `ctrl-z` keeps only the rows with a problem. `ctrl-s` saves the table to a
file.

## Sorting

`shift-n`, `shift-a` and `shift-s` sort by name, age and status. For any other column, move to it
with `shift-left` and `shift-right`, then press `shift-o`. `ctrl-w` shows the wide columns.

To choose the columns yourself, see [custom views](/labs/scry/customize/#views).

## Inspecting

`d` describes a row, `y` shows its YAML, and `shift-j` jumps to its owner. Inside those, `/`
searches, `n` and `shift-n` step through the matches, `r` keeps the text up to date and `c` copies it.
On a secret, `x` decodes the values.

## Editing

| Key | Does | On |
| --- | --- | --- |
| `e` | Edit in your editor | Anything |
| `ctrl-d` | Delete, once confirmed | Anything |
| `ctrl-k` | Kill at once, without asking | Pods |
| `z` | Sanitize: delete all pods in a completed or error state in the namespace, once confirmed | Pods |
| `s` | Scale | Deployments, stateful sets |
| `r` | Restart, rolling | Deployments, stateful sets, daemon sets |
| `i` | Set an image | Pods and the workloads that own them |
| `ctrl-l` | Roll back | Replica sets |
| `t`, `s` | Run now, suspend or resume | Cron jobs |
| `c`, `u`, `r` | Cordon, uncordon, drain | Nodes |

`space` marks a row and `ctrl-space` a range, and delete, kill and the like then act on all of them.
`ctrl-\` clears the marks.

None of these exist in a read-only context. Set one with `--readonly`, or
[for a single cluster](/labs/scry/config/#per-context-settings). `--write` overrides a read-only
setting in the configuration.

See also [all keys](/labs/scry/keys/), [logs, shells and ports](/labs/scry/logs/),
[fleets](/labs/scry/fleets/) and [safety](/labs/scry/safety/).
