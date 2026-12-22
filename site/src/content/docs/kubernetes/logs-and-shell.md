---
title: Logs, Shell & Port-Forwarding
description: Stream container and workload logs, open pod or node shells, inspect manifests, and forward ports.
---

## Logs (`l` and `p`)

Press `l` on any pod, container, deployment, statefulset, daemonset, job, or service to stream live logs. Press `p` to view logs from the previous terminated container instance.

Inside the log viewer:

| Key | Action |
| --- | --- |
| `0` | Tail all lines |
| `1`–`5` | Tail last 1m / 5m / 15m / 30m / 1h |
| `s` | Toggle auto-scroll (follow) |
| `t` | Toggle timestamps |
| `w` | Toggle line wrapping |
| `f` | Toggle full-screen |
| `c` | Clear log buffer |
| `/` | Filter log lines |
| `Ctrl-S` | Save logs to disk |

On multi-cluster fleets, pressing `l` on a grouped row (`Shift-G`) streams interleaved logs from every cluster owning that workload, tagged with each cluster's label and color.

## Inspecting & editing resources

| Key | Action |
| --- | --- |
| `d` | `kubectl describe` output |
| `y` | Live YAML manifest (with managedFields stripped) |
| `e` | Edit resource in `$SCRY_EDITOR` / `$KUBE_EDITOR` / `$EDITOR` (disabled in `[RO]` contexts) |
| `Ctrl-D` | Delete selected resource (with confirmation; disabled in `[RO]` contexts) |
| `Ctrl-K` | Force-kill a pod (disabled in `[RO]` contexts) |

## Interactive shell (`s`) & node shell

- Press `s` on a pod or container to exec into an interactive shell.
- Press `a` to attach to a running container's stdin/stdout.
- On the `:nodes` view, press `s` to launch a privileged debug shell pod on the selected node (when `featureGates.nodeShell: true` is enabled in `config.yaml`).

## Port-forwarding (`Shift-F`)

Press `Shift-F` on a pod or container to forward a local port to a container port.

- Press `:pf` to view and manage all active port-forwards across clusters.
- Press `Ctrl-D` in `:pf` to stop a port-forward.
- `scry` supports WebSocket-based port-forwarding and FastForwards for low-overhead tunneling.
