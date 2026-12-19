# Key Bindings, Logs, Node Shell & Port Forwarding

## Key bindings

scry uses aliases to navigate most Kubernetes resources. `?` shows the keys of the view you are on, and `ctrl-a` the resource aliases.

| Action                                                       | Command                  | Comment                                                                |
|--------------------------------------------------------------|--------------------------|------------------------------------------------------------------------|
| Show active keyboard mnemonics and help                      | `?`                      |                                                                        |
| Show all available resource aliases                          | `ctrl-a`                 |                                                                        |
| Quit                                                         | `:quit`, `:q`, `ctrl-c`  | `ctrl-c` does not quit when `noExitOnCtrlC` is set                     |
| Go up/back to the previous view                              | `esc`                    | With crumbs on, this goes to the previous one                          |
| View a resource by singular, plural, short-name or alias     | `:`pod⏎                  |                                                                        |
| View a resource in a given namespace                         | `:`pod ns-x⏎             |                                                                        |
| View filtered pods                                           | `:`pod /fred⏎            | All pods filtered by `fred`                                            |
| View fuzzy-filtered pods                                     | `:`pod ns-x -f fred⏎     | Use `-f` without `/` in command mode. Omit the namespace to use the current one |
| View labeled pods                                            | `:`pod app=fred,env=dev⏎ | All pods with labels matching `app=fred` and `env=dev`                 |
| View pods in a given context                                 | `:`pod @ctx1⏎            | Switches out your current context. See [Fleets](#fleets) for several   |
| Filter the resource view                                     | `/`filter⏎               | Regex supported, i.e. `fred\|blee` filters resources named fred or blee |
| Inverse regex filter                                         | `/`! filter⏎             | Keep everything that does not match                                    |
| Filter the resource view by labels                           | `/`-l label-selector⏎    |                                                                        |
| Fuzzy find a resource given a filter                         | `/`-f filter⏎            |                                                                        |
| Bail out of view/command/filter mode                         | `esc`                    |                                                                        |
| View and switch to another context                           | `:`ctx⏎                  |                                                                        |
| Switch directly to another context (last used view)          | `:`ctx context-name⏎     |                                                                        |
| View and switch to another namespace                         | `:`ns⏎                   |                                                                        |
| Switch back to the last active command (like `cd -`)         | `-`                      | Navigation that adds breadcrumbs to the bottom is not a command        |
| Go back and forward through the command history              | back: `[`, forward: `]`  | Same as above                                                          |
| Delete a resource (`tab` and `enter` to confirm)             | `ctrl-d`                 | Not available in read-only mode                                        |
| Kill a resource (no confirmation dialog, like `kubectl delete --now`) | `ctrl-k`        | Pods                                                                   |
| Mark a resource                                              | `space`                  |                                                                        |
| Mark a range of resources                                    | `ctrl-space`             |                                                                        |
| Clear all marks                                              | `ctrl-\`                 |                                                                        |
| Save the view to a file                                      | `ctrl-s`                 | In the screen dump directory (`scry info`)                              |
| Toggle faults/error display                                  | `ctrl-z`                 |                                                                        |
| Toggle wide columns                                          | `ctrl-w`                 |                                                                        |
| Toggle the full header (vs. the three lines, or the one-line bar with `ui.oneLine`) | `ctrl-e` | The three lines are on by default                                      |
| Contexts, unreachable clusters first                         | `ctrl-v`                 | From any view                                                          |
| Toggle breadcrumbs                                           | `ctrl-g`                 |                                                                        |
| Move the selected column left / right                        | `shift-left` / `shift-right` |                                                                    |
| Sort by the selected column                                  | `shift-o`                |                                                                        |
| Sort by Name / Age / Status                                  | `shift-n` / `shift-a` / `shift-s` |                                                               |
| Sort by Namespace                                            | `shift-p`                | Only when viewing all namespaces                                       |
| Copy the resource name                                       | `c`                      |                                                                        |
| Copy the namespace                                           | `n`                      |                                                                        |
| View YAML                                                    | `y`                      |                                                                        |
| Describe the resource                                        | `d`                      |                                                                        |
| Edit the resource                                            | `e`                      | Not available in read-only mode                                        |
| View logs / previous logs                                    | `l` / `p`                | Resource specific                                                      |
| Shell into a container                                       | `s`                      | Pods                                                                   |
| Attach to a container                                        | `a`                      | Pods                                                                   |
| Copy files to or from a container                            | `t`                      | Pods. Runs `kubectl cp`                                                |
| Delete the pods in completed or error state                 | `z`                      | Pods. Asks for a confirmation                                          |
| Show the node of a pod                                       | `o`                      | Pods                                                                   |
| Show port-forwards                                           | `f`                      | Pods, services, containers and workloads                               |
| Port forward                                                 | `shift-f`                | Pods, services, containers and workloads                               |
| Warp to a namespace                                          | `w`                      | When the namespace column is available                                 |
| Jump to the owner                                            | `shift-j`                | When the resource has an owner                                         |
| Use a namespace                                              | `u`                      | Namespace view                                                         |
| UsedBy (show the resources using this)                       | `u`                      | ServiceAccounts, PVCs, Secrets, ConfigMaps, PriorityClasses            |
| Decode a secret                                              | `x`                      | Secrets                                                                |
| Refresh/reload the view                                      | `ctrl-r`                 |                                                                        |
| Trigger / suspend or resume                                  | `t` / `s`                | CronJobs                                                               |
| Scale                                                        | `s`                      | Deployments, StatefulSets                                              |
| Set image                                                    | `i`                      | Pods, Deployments, DaemonSets, StatefulSets                            |
| Restart                                                      | `r`                      | Deployments, DaemonSets, StatefulSets                                  |
| View ReplicaSets                                             | `z`                      | Deployments                                                            |
| Rollback                                                     | `ctrl-l`                 | ReplicaSets                                                            |
| Cordon / uncordon / drain a node                             | `c` / `u` / `r`          | Nodes                                                                  |
| Shell into a node                                            | `s`                      | Nodes, with the [`nodeShell` feature gate](#node-shell)                |
| Show the releases of a chart                                 | `r`                      | Helm charts (`:helm`)                                                  |

In a log view:

| Action                                  | Command         |
|-----------------------------------------|-----------------|
| Tail, head, or the last 1m, 5m, 15m, 30m, 1h | `0` to `6` |
| Toggle autoscroll                       | `s`             |
| Toggle column lock                      | `shift-l`       |
| Toggle text wrap                        | `w`             |
| Toggle timestamps                       | `t`             |
| Toggle fullscreen                       | `f`             |
| Toggle all containers                   | `a`             |
| Mark a line / clear                     | `m` / `shift-c` |
| Save / copy                             | `ctrl-s` / `c`  |

The fleet keys are in [Fleets](#fleets), the GPU ones in [GPU](#gpu), the Flow ones in [Flow](#flow) and the agent panel ones in [Agent](#agent).


## Logs and debug logs

scry writes its own logs to a file. `scry info` prints where it is, along with the other locations in use:

```shell
scry info
```

```text
Version:           vX.Y.Z
Config:            /home/me/.config/scry/config.yaml
Custom Views:      /home/me/.config/scry/views.yaml
Custom Jumps:      /home/me/.config/scry/jumps.yaml
Plugins:           /home/me/.config/scry/plugins.yaml
Hotkeys:           /home/me/.config/scry/hotkeys.yaml
Aliases:           /home/me/.config/scry/aliases.yaml
Skins:             /home/me/.config/scry/skins
Context Configs:   /home/me/.local/share/scry/clusters
Logs:              /home/me/.local/state/scry/scry.log
ScreenDumps:       /home/me/.local/state/scry/screen-dumps
```

Follow the log, and start scry in debug mode:

```shell
tail -f ~/.local/state/scry/scry.log
scry -l debug
```

Override the log file with the `--logFile` argument:

```shell
scry --logFile /tmp/scry.log
less /tmp/scry.log
```

Or set the log directory with the `SCRY_LOGS_DIR` environment variable (the file is still named `scry.log`):

```shell
SCRY_LOGS_DIR=/var/log scry
less /var/log/scry.log
```


## Node shell

By enabling the `nodeShell` feature gate on a given cluster, scry allows you to shell into your cluster nodes. Once enabled, you will have a new `s` for `shell` menu option while in node view. scry launches a pod on the selected node, named `scry-shell-<pid>`, and removes it when the shell exits. You can refine the shell pod by using a custom image preloaded with the shell tools you love. By default scry uses a BusyBox image (`busybox:1.37.0`), and you can configure it as follows:

```yaml
# $XDG_CONFIG_HOME/scry/config.yaml
scry:
  # You can also further tune the shell pod specification
  shellPod:
    image: cool_kid_admin:42
    namespace: blee
    limits:
      cpu: 100m
      memory: 100Mi
    # Enable TTY
    tty: true
    # The image pull policy for the shell pod (Always, IfNotPresent or Never). Default is unset (cluster default).
    imagePullPolicy: IfNotPresent
    # Image pull secrets to use when the shell pod image lives in a private registry.
    imagePullSecrets:
    - name: my-registry-secret
```

Then enable the feature gate in your cluster configuration file:

```yaml
# $XDG_DATA_HOME/scry/clusters/cluster-1/context-1/config.yaml
scry:
  cluster: cluster-1
  readOnly: false
  namespace:
    active: default
    lockFavorites: false
    favorites:
    - kube-system
    - default
  view:
    active: po
  featureGates:
    nodeShell: true # => Enable this feature gate to make nodeShell available on this cluster
```

The environment variable `SCRY_FEATURE_GATE_NODE_SHELL=true|false` sets the default of the gate for every context.

### Customizing the shell pod

You can also add a `hostPathVolume` to your shell pod, to mount a directory or file of the node into it. For example, to mount the Docker socket:

```yaml
scry:
  shellPod:
    hostPathVolume:
    - name: docker-socket
      # Mount the Docker socket into the shell pod
      mountPath: /var/run/docker.sock
      # The path on the host to mount
      hostPath: /var/run/docker.sock
      readOnly: true
```

This mounts the Docker socket into the shell pod at `/var/run/docker.sock`, read-only. Any other directory or file can be mounted in a similar way.


## Port Forwarding over websockets

scry follows `kubectl` feature flag environment variables to enable/disable port-forwarding over websockets.
To disable Websocket support, set `KUBECTL_PORT_FORWARD_WEBSOCKETS=false`


## FastForwards

The `FastForwards` feature tells scry how to default port-forwards. In situations where you are dealing with multiple containers or containers exposing multiple ports, it can be cumbersome to specify the desired port-forward from the dialog as in most cases, you already know which container/port tuple you desire. For these use cases, you can now annotate your manifests with the following annotations:

@ `scry.io/auto-port-forwards`
  activates one or more port-forwards directly bypassing the port-forward dialog all together.
@ `scry.io/port-forwards`
  pre-selects one or more port-forwards when launching the port-forward dialog.

The annotation value takes on the shape `container-name::[local-port:]container-port`

> NOTE: for either cases above you can specify the container port by name or number in your annotation.

### Example

```yaml
# Pod fred
apiVersion: v1
kind: Pod
metadata:
  name: fred
  annotations:
    scry.io/auto-port-forwards: zorg::5556        # => will default to container zorg port 5556 and local port 5556. No port-forward dialog will be shown.
    # Or...
    scry.io/port-forwards: bozo::9090:p1          # => launches the port-forward dialog selecting default port-forward on container bozo port named p1(8081)
                                                    # mapping to local port 9090.
    ...
spec:
  containers:
  - name: zorg
    ports:
    - name: p1
      containerPort: 5556
    ...
  - name: bozo
    ports:
    - name: p1
      containerPort: 8081
    - name: p2
      containerPort: 5555
    ...
```

The annotation value must specify a container to forward to as well as a local port and container port. The container port may be specified as either a port number or port name. If the local port is omitted then the local port will default to the container port number. Here are a few examples:

1. bozo::http      - creates a pf on container `bozo` with port name http. If http specifies port number 8080 then the local port will be 8080 as well.
2. bozo::9090:http - creates a pf on container `bozo` mapping local port 9090->http(8080)
3. bozo::9090:8080 - creates a pf on container `bozo` mapping local port 9090->8080
