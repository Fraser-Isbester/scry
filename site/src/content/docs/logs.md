---
title: Logs, shells and ports
description: Follow logs, open a shell in a pod or a node, and forward ports.
---

## Logs

`l` follows the logs of a pod, a container or everything a workload runs. `p` shows the container
that ran before the last restart. In a [fleet](/labs/scry/fleets/), `shift-m` follows a workload on
every cluster at once.

| Key | Does |
| --- | --- |
| `0` | Follow the end |
| `1` | Start from the beginning |
| `2` to `6` | The last 1, 5, 15, 30 or 60 minutes |
| `/` | Filter |
| `s` | Stop or resume scrolling |
| `w` | Wrap long lines |
| `t` | Timestamps |
| `a` | All containers, or one |
| `shift-l` | Lock the columns |
| `f` | Full screen |
| `m`, `shift-c` | Mark this point, clear the screen |
| `c`, `ctrl-s` | Copy, save to a file |
| `esc`, `q` | Go back |

How many lines are fetched and kept is set under [`logger`](/labs/scry/config/#general-settings). By
default scry fetches the last 100 lines (`tail`) and keeps 5000 (`buffer`).

## Shell, attach and copy

On a pod or container, `s` opens a shell and `a` attaches. On a pod, `t` copies files in or out with
`kubectl cp`.

## Port forwarding

`shift-f` forwards a port from a pod, container, service or workload. `f` shows the forwards of the
row, and `:pf` all of them, where `ctrl-d` stops one.

Forwards bind to `localhost`. Change that with `portForwardAddress` or `SCRY_DEFAULT_PF_ADDRESS`. A
local port belongs to the whole machine, so two clusters cannot both have it, and scry names the one
that does.

Forwards use websockets, as `kubectl` does. `KUBECTL_PORT_FORWARD_WEBSOCKETS=false` turns that off.

## Node shell

This is off until you allow it, for each context, in its
[own configuration](/labs/scry/config/#per-context-settings):

```yaml
scry:
  featureGates:
    nodeShell: true
```

`SCRY_FEATURE_GATE_NODE_SHELL=true` sets the default for all of them.

Then `s` on a node starts a pod there, opens a shell in it, and removes it when you leave. The pod is
yours to shape in `config.yaml`:

```yaml
scry:
  shellPod:
    image: busybox:1.37.0
    namespace: default
    limits: {cpu: 100m, memory: 100Mi}
    tty: true
    imagePullPolicy: IfNotPresent
    imagePullSecrets:
      - name: my-registry
    hostPathVolume:            # mount something of the node
      - name: docker-socket
        mountPath: /var/run/docker.sock
        hostPath: /var/run/docker.sock
        readOnly: true
```
