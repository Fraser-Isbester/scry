<p align="center">
  <img src="assets/bosun-emblem.png" alt="Bosun emblem" width="96" />
  <br />
  <img src="assets/bosun-wordmark.png" alt="BOSUN" width="360" />
</p>

<p align="center">
  <strong>The Operational Kubernetes Harness</strong>
</p>

Bosun is a terminal UI for operating Kubernetes clusters and fleets from a single keyboard-first deck. Connect to one cluster or merge an entire fleet into one table—every action routes strictly to the cluster of the selected row. Beside the table sits a built-in agent that reads what is on screen and modifies clusters only with your explicit approval.

By default, Bosun starts with a short splash, where a drop of water hits the logo and its ripple uncovers the app. Any key skips it, `--splashless` turns it off, and `ui.animations: false` makes it a still logo for one second. It then opens the resource table under a three-line header (`Ctrl-E` toggles the full header), in a restrained charcoal palette ([`skins/bosun.yaml`](skins/bosun.yaml)) where Golden Yellow and Burnt Orange appear only for active focus, warnings, and destructive actions.

## The header

Three lines, the same room for 1 cluster or 500:

```
 prod-east [RW] · ns default                             cpu   ━━━━────────  41%   mem ━━━━━━━─────  63%          BOSUN
 118/124 reachable · 4 syncing · 2 offline               nodes ━━━━━━━━━━━─ 2391/2410 ready                 ⇣ 42/s live
 <l> logs  <s> shell  <d> describe  <y> yaml  <e> edit  <ctrl-y> ask agent  <ctrl-e> more                   agent: idle
```

- **Line 1:** the context or fleet, `[RW]`, `[RO]` or `[MIXED]` (read-only is per context, so a fleet of both kinds is mixed), the namespace, CPU and memory in use, and the name at the right edge.
- **Line 2:** the clusters by state of connection (`reachable` is live ones only; stale ones are counted on their own and zeros are left out), the nodes that are ready, and the rate of changes coming in from the clusters Bosun already watches. A single cluster shows its state and Kubernetes version instead of counts. The feed reads `quiet` when nothing changes and every cluster is reachable, and `stale` when some are not: silence is never taken for calm. The feed opens no watches of its own. Counting the nodes takes the permission to list and watch them, and one watch of nodes per cluster, which a cluster with a source of usage has already; without the permission the count is left out.
- **Line 3:** about five keys of the view you are in (never a write key in a read-only context), then `ask agent` if there is an agent, and `<ctrl-e> more`; on the right, what the agent does: `idle`, `working` or `needs approval`. While the agent has the keyboard, the line shows its keys. A message such as a connection warning takes the place of the keys for a few seconds.
- A figure that leaves clusters out says so (`110/124 reporting`). A figure that is not known is not shown, never shown as 0. Unreachable clusters are not in the node count.
- When there is not enough width, meters become plain numbers first, then the name at the right edge goes, then keys go from the right. `more` stays. The version is only in the full header.
- `Ctrl-E` switches between these three lines and the full header. `Ctrl-V` opens the Contexts view with the clusters that can't be reached first.
- **The name flutters** for about 650 ms when something notable happens: a cluster that was up goes offline (orange) or comes back (green), the agent needs approval (yellow) or finishes (green), a change you made works (green) or fails (orange). Random characters run through `BOSUN` and settle back, letter by letter. A burst is one run, the worst event wins, and there is at least four seconds between runs. Nothing runs, and nothing is redrawn, when idle or when the name is not on screen. `ui.animations: false` turns it off.
- `ui.headless: true` starts with the three lines. `ui.oneLine: true` keeps the old one-line bar as the compact form instead.

## What it does

- [Classic terminal UI](#key-bindings): browse, filter, describe, edit, log, shell into and port-forward the resources of a cluster, with live updates, custom columns, plugins, hotkeys and skins.
- [Fleets of clusters](#multi-cluster): connect to many contexts at once, see their rows in one table, group the same object across clusters, and compare what differs.
- [Istio multi-cluster](#istio-multi-cluster): find the clusters of a mesh, list their east-west gateways and peers, and see traffic and configuration drift across them.
- [Flow](#flow): follow the requests a service serves, cluster by cluster, from the sidecars or from Prometheus.
- [Metrics sources](#metrics-sources): read CPU and memory from Prometheus, Thanos and the like, per context or per fleet, instead of metrics-server.
- [GPU](#gpu): see which GPUs pods ask for, how busy they are, and which ones idle.
- [Agent and MCP server](#agent): a chat panel that answers questions about the clusters on screen and can change them after asking, and [`bosun mcp`](#bosun-mcp-the-same-tools-for-another-client), which serves the same tools to any MCP client.

## Install

### Homebrew

```shell
brew install fraser-isbester/tap/bosun
```

This installs `bosun` along with a `bo` symlink alias.

### Release binaries

Binaries are published as releases of [Fraser-Isbester/homebrew-tap](https://github.com/Fraser-Isbester/homebrew-tap/releases). Releases are tagged `bosun-<version>` (for example `bosun-v1.2.3`). Each one holds one archive per platform, named `bosun_<Os>_<arch>`, with `<Os>` one of `Linux`, `Darwin` or `Windows` and `<arch>` one of `amd64` or `arm64`: `bosun_Linux_amd64.tar.gz`, `bosun_Darwin_arm64.tar.gz`, and so on. Windows archives are `.zip`. A `checksums.sha256` file lists the checksums.

### Container image

```shell
docker run --rm -it -v ~/.kube/config:/root/.kube/config ghcr.io/fraser-isbester/bosun
```

The image is `ghcr.io/fraser-isbester/bosun`, for `linux/amd64` and `linux/arm64`, with `kubectl` included. It is tagged with the release version (for example `v1.2.3`), with `latest` for stable releases, and with `edge` for the latest commit of the default branch.

To build your own, use the [Dockerfile](Dockerfile). The `KUBECTL_VERSION` build argument sets the `kubectl` it bundles:

```shell
docker build --build-arg KUBECTL_VERSION=$(make kubectl-stable-version 2>/dev/null) -t bosun .
```

`make imgx` builds the multi-platform image (`linux/amd64,linux/arm64`, through Docker buildx) and tags it with `latest` and the explicit `VERSION`; `make pushx` builds and pushes it. Override `BUILD_PLATFORMS`, `IMG_NAME` and `VERSION` as needed:

```shell
make imgx IMG_NAME=your-org/bosun VERSION=v0.0.1
```

Cross-architecture builds rely on QEMU emulation. Docker Desktop includes it; on a plain Docker Engine, see the [buildx multi-platform docs](https://docs.docker.com/build/building/multi-platform/).

### From source

bosun needs Go 1.26.10 or later (see `go.mod`).

```shell
git clone https://github.com/Fraser-Isbester/bosun.git
cd bosun
make build        # writes execs/bosun
./execs/bosun
```

## Prerequisites

- bosun uses a 256 colors terminal mode. On \*nix systems make sure `TERM` is set accordingly:

  ```shell
  export TERM=xterm-256color
  ```

- To edit resources, set an editor: bosun looks at `BOSUN_EDITOR`, `KUBE_EDITOR` and `EDITOR`, in that order, and the value may carry arguments (`code -w`).

  ```shell
  export KUBE_EDITOR=my_fav_editor
  ```

- A few actions run `kubectl`, for instance editing a resource or copying files to a container: keep it in your `PATH`.
- bosun is built with `k8s.io/client-go` v0.37 and reads your kubeconfig as `kubectl` does (`--kubeconfig`, `KUBECONFIG`, `--context`).

## Quick start

```shell
# Open the current context of your kubeconfig
bosun

# Print the version and build info
bosun version

# Print where bosun keeps its configuration, logs and other files
bosun info

# List all available CLI options
bosun help

# Run in a given namespace
bosun -n mycoolns

# Start in an existing kubeconfig context
bosun --context coolCtx

# Start in readonly mode, with all cluster modification commands disabled
bosun --readonly

# Start on a given resource, in all namespaces
bosun -c deployments -A

# Connect to several clusters at once (see Multi-cluster)
bosun --contexts prod-use1,prod-euw1
bosun --fleet prod

# Serve the clusters of a fleet as MCP tools over stdio (see the Agent section)
bosun mcp --fleet prod
```

Press `?` for the keys of the current view, and `:` to type a resource name, an alias or a command (`:pods`, `:dp`, `:ctx`, `:q`).

## Multi-cluster

bosun connects to several clusters in one session. Tables merge the rows of every cluster, and every action (describe, logs, edit, delete, scale, shell...) goes to the cluster of the row it is run on.

```shell
bosun --contexts prod-use1,prod-euw1,prod-apse2   # or --fleet <name>, or @a,b / @* / @istio from inside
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

## Logs and debug logs

bosun writes its own logs to a file. `bosun info` prints where it is, along with the other locations in use:

```shell
bosun info
```

```text
Version:           vX.Y.Z
Config:            /home/me/.config/bosun/config.yaml
Custom Views:      /home/me/.config/bosun/views.yaml
Custom Jumps:      /home/me/.config/bosun/jumps.yaml
Plugins:           /home/me/.config/bosun/plugins.yaml
Hotkeys:           /home/me/.config/bosun/hotkeys.yaml
Aliases:           /home/me/.config/bosun/aliases.yaml
Skins:             /home/me/.config/bosun/skins
Context Configs:   /home/me/.local/share/bosun/clusters
Logs:              /home/me/.local/state/bosun/bosun.log
ScreenDumps:       /home/me/.local/state/bosun/screen-dumps
```

Follow the log, and start bosun in debug mode:

```shell
tail -f ~/.local/state/bosun/bosun.log
bosun -l debug
```

Override the log file with the `--logFile` argument:

```shell
bosun --logFile /tmp/bosun.log
less /tmp/bosun.log
```

Or set the log directory with the `BOSUN_LOGS_DIR` environment variable (the file is still named `bosun.log`):

```shell
BOSUN_LOGS_DIR=/var/log bosun
less /var/log/bosun.log
```

## Key bindings

bosun uses aliases to navigate most Kubernetes resources. `?` shows the keys of the view you are on, and `ctrl-a` the resource aliases.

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
| Save the view to a file                                      | `ctrl-s`                 | In the screen dump directory (`bosun info`)                              |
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

## Configuration

bosun keeps its configuration as YAML files in a `bosun` directory. It uses [XDG](https://specifications.freedesktop.org/basedir-spec/basedir-spec-latest.html) to locate them, and `bosun info` prints where. On Linux, the defaults are:

| What                                                                               | Where                                                              |
|------------------------------------------------------------------------------------|--------------------------------------------------------------------|
| `config.yaml`, `views.yaml`, `jumps.yaml`, `aliases.yaml`, `hotkeys.yaml`, `plugins.yaml`, `skins/` | `$XDG_CONFIG_HOME/bosun` (`~/.config/bosun`)             |
| Per-context `config.yaml`, `aliases.yaml`, `hotkeys.yaml`, `plugins.yaml`           | `$XDG_DATA_HOME/bosun/clusters/<cluster>/<context>` (`~/.local/share/bosun/clusters/...`) |
| Logs (`bosun.log`), screen dumps (`screen-dumps/`)                                   | `$XDG_STATE_HOME/bosun` (`~/.local/state/bosun`)                       |

On other systems the locations are those of the XDG library: see `bosun info`.

Environment variables:

| Variable                          | Effect                                                                                           |
|-----------------------------------|--------------------------------------------------------------------------------------------------|
| `BOSUN_CONFIG_DIR`                  | Use this directory for everything that is configuration: `config.yaml`, the other files, `skins/`, `clusters/` and `screen-dumps/`. The logs then go to a temporary directory, unless `BOSUN_LOGS_DIR` is set. |
| `BOSUN_LOGS_DIR`                    | The directory of `bosun.log`.                                                                      |
| `BOSUN_SKIN`                        | The name of the skin to use, when its file exists in the skins directory.                        |
| `BOSUN_EDITOR`                      | The editor used to edit resources. Takes precedence over `KUBE_EDITOR` and `EDITOR`.             |
| `BOSUN_DEFAULT_PF_ADDRESS`          | The local address port-forwards bind to, for all clusters. Overrides `portForwardAddress`.       |
| `BOSUN_FEATURE_GATE_NODE_SHELL`     | `true` or `false`: the default of the `nodeShell` [feature gate](#node-shell) of every context.  |
| `BOSUN_CLIPBOARD`                   | `auto` (default), `native` or `osc52`. `auto` tries the native clipboard utilities first, then falls back to OSC52 when available. `native` only uses them (xclip, xsel, wl-clipboard...). `osc52` forces OSC52 writes. |
| `BOSUN_OSC52_MAX`                   | The maximum encoded size of an OSC52 payload in bytes, above which the copy is rejected. Default `74994`. |

Port-forwards over websockets follow the `kubectl` environment variable `KUBECTL_PORT_FORWARD_WEBSOCKETS`; see [Port forwarding over websockets](#port-forwarding-over-websockets).

The main configuration file, with its defaults. Every key is optional. The `fleets`, `istio`, `metrics` and `agent` keys have their own sections below.

```yaml
# $XDG_CONFIG_HOME/bosun/config.yaml
bosun:
  # Enable periodic refresh of resource browser windows. Default false
  liveViewAutoRefresh: false
  # Extends the list of supported GPU vendors. The key is the vendor name, the value must correspond to the k8s resource name.
  # Default known GPU vendors:
  #   nvidia: nvidia.com/gpu
  #   nvidia-shared: nvidia.com/gpu.shared
  #   amd: amd.com/gpu
  #   intel: gpu.intel.com/i915
  gpuVendors:
    bozo: bozo/gpu  # extends the gpu vendors and adds "bozo"
  # The path to screen dumps. Default: $XDG_STATE_HOME/bosun/screen-dumps (see `bosun info`)
  screenDumpDir: /tmp/dumps
  # Represents ui poll intervals in seconds. Default 2.0 secs. Minimum value is 2.0 - values below will be capped to the minimum.
  # Resources bosun watches (pods, nodes, deployments...) show changes within a fraction of a second, and are refreshed
  # at this rate only to move what depends on time (ages, highlights) and as a safety net. Resources bosun can't
  # watch (custom resources, some views) are polled at this rate.
  refreshRate: 2
  # Overrides the default k8s api server requests timeout. Default 120s
  apiServerTimeout: 15s
  # Number of retries once the connection to the api-server is lost. Default 5.
  maxConnRetry: 5
  # Indicates whether modification commands like delete/kill/edit are disabled. Default is false
  readOnly: false
  # The default view. Not set by default.
  defaultView: ""
  # Toggles whether bosun should exit when CTRL-C is pressed. When set to true, you will need to exit via the :quit command. Default is false.
  noExitOnCtrlC: false
  # The local address port-forwards bind to; localhost when unset. BOSUN_DEFAULT_PF_ADDRESS, when set, overrides this value.
  portForwardAddress: localhost
  # Toggles whether bosun should check for the latest revision from the GitHub repository releases. Default is false.
  skipLatestRevCheck: false
  # Do not count the pods of each node. Default false
  disablePodCounting: false
  # UI settings
  ui:
    # Enable mouse support. Default false
    enableMouse: false
    # Start with the compact header: three lines, or one with oneLine (Ctrl-E toggles the full header). Default true
    headless: true
    # Set to true to hide the logo in the expanded deck. Default false
    logoless: false
    # Set to true to hide the crumbs. Default false
    crumbsless: false
    # Skip the startup splash screen (under two seconds; any key skips it). Default false, so the splash shows. --splashless also turns it off.
    splashless: false
    # Keep the single-line header bar as the compact header instead of the three lines. Default false
    oneLine: false
    # Short UI animations. A config that omits this has them on. Default true
    animations: true
    # Toggles icons display as not all terminals support these chars. Default: true
    noIcons: false
    # Toggles reactive UI. This option provides for watching on disk artifacts changes and updating the UI live. Default false.
    reactive: false
    # Built-in default is the dark-navy Bosun palette (skins/bosun.yaml). Set a skin name from $XDG_CONFIG_HOME/bosun/skins/ to override, or use BOSUN_SKIN.
    skin: bosun
    # Replaces the header logo with custom ascii art. Can be overridden per context.
    logo: |
      MY
      BOSUN
    # Convert dark skins to light, or vice versa, preserving hue. Default: false
    invert: false
    # Sets the fullscreen mode by default on certain views (yaml, helm history, describe, value_extender, details, logs). Default false
    defaultsToFullScreen: false
    # Show the full resource GVR (Group/Version/Resource) in titles vs just R. Default: false.
    useFullGVRTitle: false
  # Logs configuration
  logger:
    # Defines the number of lines to return. Default 100, maximum 5000
    tail: 200
    # Defines the total number of log lines to allow in the view. Default and maximum 5000
    buffer: 500
    # Represents how far to go back in the log timeline in seconds. Setting to -1 will tail logs. Default is -1.
    sinceSeconds: 300 # => tail the last 5 mins.
    # Toggles log line wrap. Default false
    textWrap: false
    # Autoscroll in logs will be disabled. Default is false.
    disableAutoscroll: false
    # Enable column locking when autoscroll is enabled. Default is false.
    columnLock: false
    # Toggles log line timestamp info. Default false
    showTime: false
    # Sets the internal log channel buffer size. Increase when log lines are dropped under high throughput. Default 50
    logBufferSize: 100
  # Warning and critical levels, in percent, for CPU and memory
  thresholds:
    cpu:
      critical: 90
      warn: 70
    memory:
      critical: 90
      warn: 70
  # Shell pod customization, when the nodeShell feature gate is enabled. See Node shell.
  shellPod:
    image: busybox:1.37.0
    namespace: default
```

### Fleets

A fleet is a named set of kube contexts that bosun connects to in a single session. Define fleets in your bosun `config.yaml`:

```yaml
bosun:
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
bosun --fleet prod                     # a fleet from config
bosun --contexts prod-use1,prod-euw1   # ad-hoc fleet, comma separated and/or repeated
bosun --fleet prod --context prod-euw1 # --context selects the current context, which must be a member
```

Without `--context`, the current context is the first listed one; the kubeconfig current-context plays no part. Unknown contexts, aliases that collide, or keys not listed in `contexts` abort startup with an error.

The fleet can be changed from inside bosun. The `@` argument of a command, and the `:ctx` command, take:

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
| `@-dev` / `:ctx -dev`             | Remove a member. Down to one, bosun leaves fleet mode.                                         |
| `@+a,-b`                          | Add and remove in one go. Signed and plain names can't be mixed in one selector.             |

Names are contexts or the aliases of members. Adding a member, or removing a context that is not one, changes nothing and says so. Removing the current context moves it to the next member in the listed order, and the flash says which. Removing every member is refused, and so is an unknown context. Quote a context whose name starts with a sign, as in `@"+odd"`.

Save the fleet you built with `:fleet save <name>`: it is written to `bosun.fleets.<name>` in `config.yaml`, with the contexts in their current order and the aliases and colors they already had, and the header shows the name instead of `ad-hoc`. A name that is already used asks before it is replaced; names are letters, digits, `.`, `_` and `-`. `:fleet` lists the fleets of the config (the active one is marked, `enter` uses one, `ctrl-d` or `:fleet rm <name>` deletes it once confirmed).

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

The grouped view is on by default. `bosun.fleetView.grouped: false` turns it off, and `bosun.fleetView.ungrouped` lists more resources whose rows stay one per cluster:

```yaml
bosun:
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
- The Istio root namespace defaults to `istio-system`: `bosun.istio.rootNamespace` changes it.
- bosun never uses the credentials of a remote secret: they are istiod's. Only the API server URL is read from them, and a peer is only used if one of your own contexts reaches the same server.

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

`Shift-I` follows a service across clusters, so it is for a fleet only (bosun started with several contexts): it is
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

How the service is sampled is tuned under `bosun.metrics.traffic`, every key optional:

```yaml
bosun:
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

Reading the sidecars needs `get` on `pods/proxy` in the namespace of the service, on each cluster (bosun asks the API
server for `GET /api/v1/namespaces/<ns>/pods/<pod>:15090/proxy/stats/prometheus`, the Envoy stats in Prometheus text
format, of the ready pods of that service and of no other, and only through the connection of the cluster that has
them). For instance:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: bosun-flow-sidecars}
rules:
  - apiGroups: [""]
    resources: ["pods/proxy"]
    verbs: ["get"]
```

Bind it with a `RoleBinding` in the namespaces you want to follow, or with a `ClusterRoleBinding` for all. A cluster
where it is not allowed says `failed · sidecars: forbidden: needs get on pods/proxy`. It is a read, so a read-only
context allows it too. Its limits:

- Rates are made by bosun from reads of the counters over `window`, so the first sample of a service says `measuring`,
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

Define sources and bind them to contexts in `$XDG_CONFIG_HOME/bosun/config.yaml`:

```yaml
bosun:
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

A context can bind its own source in `$XDG_DATA_HOME/bosun/clusters/<cluster>/<context>/config.yaml`:

```yaml
bosun:
  metrics: {source: thanos, matchers: 'cluster="lab-1"'}
```

The first binding that applies wins: the context's own file, `metrics.contexts`, the fleet's `metrics` (while the fleet
is the named one it was started as: adding a member makes it ad-hoc), `metrics.default`, then `discover`.

Per source, the other settings and their defaults are: `profile` (`cadvisor`, or `resource` for the kubelet resource
endpoint), `timeout: 3s` (one query), `wait: 1s` (the longest a table refresh waits for Prometheus), `ttl: 15s` (answers
are cached and shared), `staleAfter: 2×ttl`, `rateWindow: 2m`, `fallback: metrics-server`, and `queries`/`labels` to
adapt the PromQL to your series (`${matchers}`, `${window}`, `${namespace}` and `${selector}` are expanded in the queries).
The `gpu` section of `bosun.metrics` (also per source) names the series of a GPU exporter, DCGM by default.

- **RBAC:** through a `service`, your user needs `get` on `services/proxy` in the Prometheus namespace, for example
  ```yaml
  rules:
  - apiGroups: [""]
    resources: ["services/proxy"]
    resourceNames: ["prometheus-operated:9090", "http:prometheus-operated:9090"]
    verbs: ["get"]
  ```
  Only `GET` is used, never `create`. A `url` source needs no kube permission. Discovery only reads Service objects.
- **Several clusters in one Prometheus:** without `matchers`, bosun checks the source for a `cluster` label with more than
  one value and then refuses to show anything (the metrics failed) rather than mix clusters.
- **Scrape interval:** `rateWindow` must cover at least two scrapes of the kubelet. With a 60s scrape (as on Google
  Managed Prometheus) use `4m`. A pod with no sample shows `n/a`, never `0`.
- **Discovery** (`discover: true`, or `source: discover` in a binding) looks for a Prometheus or Thanos Service by label
  and then in the usual places (`monitoring/prometheus-operated`, `monitoring/prometheus-k8s`, `gmp-public/frontend`...),
  and probes it. It is off by default; the result is remembered for 10 minutes.

When a source is not fine, bosun tells so instead of showing something wrong:

- Pod, node and container rows with no sample show `n/a` in place of `0`.
- The header marks the figures: `CPU: 12% ·prom`, `12% ·prom stale` (the last answer is served for up to `staleAfter`),
  `12% ·ms fallback` (Prometheus failed and metrics-server answers) and `n/a ·prom ✗` (nothing to show).
- In a fleet, CPU and MEM keep their `(n/m)` suffix, the number of members measured, and a `Metrics` row counts the
  sources: `prom 3 · ms 1 · failed 1 (prod-us)`. It only appears when a member does not use the default source.
- A change of state (failed, stale, fallback, back to normal) is flashed once, with the error and the context.

### GPU

bosun shows the GPUs the pods ask for with no setup: the nodes' `nvidia.com/gpu`, `nvidia.com/gpu.shared`, `amd.com/gpu`
and `gpu.intel.com/i915` resources. How busy they are comes from a GPU exporter scraped by a Prometheus source (see
[Metrics sources](#metrics-sources)). The [DCGM exporter](https://github.com/NVIDIA/dcgm-exporter) is what is expected
unless told otherwise. metrics-server knows nothing of GPUs, so a context bound to it shows allocation only.

```yaml
bosun:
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

## Node shell

By enabling the `nodeShell` feature gate on a given cluster, bosun allows you to shell into your cluster nodes. Once enabled, you will have a new `s` for `shell` menu option while in node view. bosun launches a pod on the selected node, named `bosun-shell-<pid>`, and removes it when the shell exits. You can refine the shell pod by using a custom image preloaded with the shell tools you love. By default bosun uses a BusyBox image (`busybox:1.37.0`), and you can configure it as follows:

```yaml
# $XDG_CONFIG_HOME/bosun/config.yaml
bosun:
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
# $XDG_DATA_HOME/bosun/clusters/cluster-1/context-1/config.yaml
bosun:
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

The environment variable `BOSUN_FEATURE_GATE_NODE_SHELL=true|false` sets the default of the gate for every context.

### Customizing the shell pod

You can also add a `hostPathVolume` to your shell pod, to mount a directory or file of the node into it. For example, to mount the Docker socket:

```yaml
bosun:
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

## Command aliases

You can define your own command aliases (shortnames) to access your resources, in a file named `aliases.yaml` in `$XDG_CONFIG_HOME/bosun` (or, for one context, in its directory under `$XDG_DATA_HOME/bosun/clusters`).
An alias defines a pair alias:gvr. A gvr (Group/Version/Resource) is a fully qualified Kubernetes resource identifier. Here is an example of an alias file:

```yaml
# $XDG_CONFIG_HOME/bosun/aliases.yaml
aliases:
  pp: v1/pods
  crb: rbac.authorization.k8s.io/v1/clusterrolebindings
  # You can also refer to another command alias...
  fred: pod fred app=blee # => view pods in namespace fred with labels matching app=blee
```

Using this aliases file, you can now type `:pp` or `:crb` or `:fred` to activate their respective commands.

## Hotkeys

Entering the command mode and typing a resource name or alias can be cumbersome for navigating through often used resources. Hotkeys let you define your own key combination to activate your favorite resource views.

You can also define context specific hotkeys, in `$XDG_DATA_HOME/bosun/clusters/clusterX/contextY/hotkeys.yaml`.

To define hotkeys globally:

1. Create a file named `$XDG_CONFIG_HOME/bosun/hotkeys.yaml`
2. Add the following to your `hotkeys.yaml`. You can use a resource name or short name to specify a command, i.e. the same as typing it while in command mode.

   ```yaml
   # $XDG_CONFIG_HOME/bosun/hotkeys.yaml
   hotKeys:
     # Hitting Shift-0 navigates to your pod view
     shift-0:
       shortCut:    Shift-0
       description: Viewing pods
       command:     pods
     # Hitting Shift-1 navigates to your deployments
     shift-1:
       shortCut:    Shift-1
       description: View deployments
       command:     dp
     # Hitting Shift-S views the resources in the namespace of your current selection
     shift-s:
       shortCut:    Shift-S
       override:    true # => will override the default shortcut related action if set to true (default to false)
       description: Namespaced resources
       command:     "$RESOURCE_NAME $NAMESPACE"
       keepHistory: true # whether you can return to the previous view
   ```

Your custom hotkeys are listed in the help view `?`. The hotkeys file is reloaded automatically, so you can use your hotkeys as you define them.

You can choose any keyboard shortcut that makes sense to you, provided it is not part of the standard shortcuts list.

Environment variables can be referenced in hotkeys too. The available ones are listed in the [Plugins](#plugins) section.

## Agent

bosun can open a chat panel beside your views, where a language model answers questions about the clusters you are looking at, and, when you allow it, changes them.
Press `ctrl-x`. No configuration is needed: the first time the panel opens, bosun looks for model credentials where you already keep them.

| Provider               | Found from                                                                                 | Model                      |
|------------------------|--------------------------------------------------------------------------------------------|----------------------------|
| Anthropic              | `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, or an `ant auth login` | the best available, or `ANTHROPIC_MODEL` |
| Claude on Vertex AI    | Google application default credentials (`gcloud auth application-default login`), with a project from `GOOGLE_CLOUD_PROJECT`, the credentials or the active gcloud configuration. `CLOUD_ML_REGION` sets the region (`global` by default). | as for Anthropic |
| Gemini on Vertex AI    | the same credentials                                                                       | the best available, or `GEMINI_MODEL` |
| OpenAI                 | `OPENAI_API_KEY` (and `OPENAI_BASE_URL`)                                                   | the best available, or `OPENAI_MODEL` |
| Gemini                 | `GEMINI_API_KEY` or `GOOGLE_API_KEY`                                                        | the best available, or `GEMINI_MODEL` |

With one set of credentials the panel starts at once; with several, it asks which to use; with none, it says how to set one up. The choice holds until bosun exits; `:agent use` picks again. Keys are read where they are, never copied.

#### Which model is used

A model you set, with `/model <id>`, in `config.yaml` or in the variables above, is used as it is. If it fails, the panel says so: it is never replaced by another.

Otherwise bosun asks the provider which models it has, and takes the first one that answers:

1. Everyday models first: Claude Opus, then Sonnet; Gemini Neon, then Pro; GPT Sol. The newest generation wins, and a kind of model bosun does not know yet counts as an everyday one.
2. Then the light ones (Haiku, Hydrogen, Flash, Terra, Luna, mini).
3. The dearest ones (Fable, Mythos, Carbon, Argon, Astra) only when there is nothing else. Choose them with `/model`.

Being listed does not mean you have access, so bosun sends the model a request of a few tokens before it settles on it, and tries at most three. A problem with the account, such as a bad key or no credits left, is shown instead of trying others. The result is kept until bosun exits.

To fix the choice, or to use another endpoint, add `bosun.agent` to your `config.yaml`:

```yaml
# $XDG_CONFIG_HOME/bosun/config.yaml
bosun:
  agent:
    provider: anthropic          # anthropic (Messages API) or openai (Chat Completions API)
    model: claude-opus-5-5
    apiKeyEnv: ANTHROPIC_API_KEY # the name of the variable holding the key, never the key
    # apiKeyCommand: pass show anthropic   # or a command that prints it, run without a shell, again every 5 minutes
    # authScheme: Bearer         # prefix of the key in the auth header
    # baseURL: https://llm.internal.example.com/v1   # any compatible endpoint
    # vertex:                    # Vertex AI, signed with the application default credentials: no key
    #   project: my-project
    #   region: global
    # writes: false              # true by default; false makes the agent read-only
```

With `vertex`, `provider: anthropic` runs Claude and `provider: openai` runs Gemini (give a Gemini model id). The key is never stored in the file. A bad `agent` section does not stop bosun: the panel opens and says what is wrong.

### Using the panel

| Key        | Action                                                                              |
|------------|-------------------------------------------------------------------------------------|
| `ctrl-x`   | Show the panel and focus it. Pressed again: focus it if it is shown, hide it if it has the focus. The conversation is kept. |
| `esc`      | Give the keyboard back to the views. A running turn goes on, and the panel stays in sight. |
| `ctrl-n`   | Stop the turn that is running. Shown in the hints and the status line only while one runs. |
| `enter`    | Send. `ctrl-j`, `alt-enter` or `shift-enter` add a new line; a pasted text keeps its lines. |
| `up`/`down`| Move in the text, then browse what you sent before.                                  |
| `tab`      | Take what is shown dimmed after the cursor: the rest of a `/command`, or of a cluster, alias, fleet, namespace or resource name. `right` at the end does the same. |
| `pgup`/`pgdn` | Scroll. `ctrl-e` jumps to the end and follows the answer again.                   |
| `ctrl-t`   | Expand or collapse the details of the tool calls.                                    |
| `ctrl-o`   | Change the width of the panel: narrow, wide, full.                                   |
| `ctrl-l`   | Start a new conversation.                                                            |
| `shift-tab`| Go to the next [approval mode](#approval-modes): safety, auto, danger.                 |
| `ctrl-c`   | Quits bosun, as everywhere.                                                            |

While the panel has the keyboard, everything you type is text for the agent, `?`, `:`, `/`, `-` and `[` included. Press `esc` to go back to the views while the agent keeps working; a change that needs your approval takes the keyboard in a dialog wherever it is.
The panel takes 35% of the screen (at least 44 columns), 50% when wide. On a small terminal, where the views would be left with fewer than 60 columns, it covers them instead.

The agent sees the view you are on, and the row under the cursor, so "why is this one crashing?" works. Every cluster of a [fleet](#multi-cluster) is shown with the alias and color you gave it.

The agent thinks in fleets, not clusters. An object is its kind, namespace and name, so `api` in `prod` on five clusters is one deployment in five places: "scale api to 4" scales it wherever it is, in one approval, and "why is api slow?" reads all five. It asks only when the name is ambiguous, such as `api` in two namespaces, or when you narrow it yourself ("on prod-use1", "this one"). A cluster it cannot reach is named in the answer and left out of a change, never taken for one without the object.

### Commands

| Command                   | Action                                                                  |
|---------------------------|-------------------------------------------------------------------------|
| `:agent`                  | Show the panel and focus it.                                            |
| `:agent new`              | Drop the conversation and start another.                                |
| `:agent use [provider]`   | Switch credentials for the active conversation (`anthropic`, `vertex-claude`, `vertex-gemini`, `openai` or `gemini`; without one, a list of those found), keeping its history, transcript, trusted clusters, budget and approval mode. Other sessions and watches carry on untouched, and the choice becomes the default for new sessions. `/use` in the panel does the same. |
| `:agent model [id]`       | Switch the model of the active conversation without losing its history, transcript, trusted clusters, budget or approval mode (during a reply, the switch applies from the next message). Without an id, a list of the models of every provider found. Other sessions and watches carry on untouched, and the chosen model becomes the default for new sessions. `/model` in the panel does the same. |
| `:agent mode [name]`      | Set the [approval mode](#approval-modes): `safety`, `auto` or `danger` (`skip` still works). Without a name, say which is on. `/mode` in the panel does the same. |
| `:agent auto [on\|off]`   | Shorthand for the modes `auto` and `safety`.                            |
| `:agent trust <cluster>`  | Stop asking before writes to one cluster, until the conversation ends. It does not cover deletes, exec, or changes to RBAC, Secrets, ServiceAccounts or objects outside a namespace. It is your standing approval, whoever asks: it also covers the turns that a watch starts. |
| `:agent untrust <cluster>`| Ask again. `untrust all` does it for every cluster.                     |

`<cluster>` is a context name or the alias you gave it in the fleet. An alias named `agent` is shadowed by the command; `agents` still works.

To put the panel on a key of your own, for instance if `ctrl-x` is already one of your hotkeys, add one to `hotkeys.yaml`:

```yaml
hotKeys:
  shift-a:
    shortCut: Shift-A
    description: Agent
    command: agent
```

### Approval modes

`shift-tab` goes from one to the next, and the panel names the one that is on, on the line above the input. Auto and danger are also named in the header, next to the agent's state, so they stay in sight with the panel hidden. bosun always starts in safety mode; a change of mode holds for every conversation until it exits.

| Mode               | What asks                                                                                     |
|--------------------|-----------------------------------------------------------------------------------------------|
| `safety`           | Every change.                                                                                 |
| `auto`             | What you did not clearly ask for. A small model, the gatekeeper, compares the changes with your messages: what you asked for runs, whatever its size and deletes included; if the changes go further, or the request was ambiguous, you are asked, with the reason. If it fails or does not answer in 20 seconds, you are asked too. |
| `danger`           | Nothing, deletes, exec, RBAC and the tools of other MCP servers included. It was called `skip`. |

A job is asked about once, however many changes and clusters it takes: the agent finds everything first, every change is checked with a dry run, and one dialog lists them all by cluster. Your answer covers exactly that list. If a change fails, or a command exits with an error, the later ones on the same cluster are not made; other clusters go on.

No mode lifts the limits: read-only clusters, `writes: false`, clusters that are not healthy and the budget of changes still refuse. A turn that a watch started never counts as your request, so in auto mode its changes ask, except on a cluster you [trust](#commands).

### What is sent, and what asks first

* What the agent reads, from your clusters or your questions, is sent to the endpoint of your configuration. The panel says which one the first time you open it. Secret values are masked before they leave your machine unless you set `revealSecrets: true`.
* In auto mode, the gatekeeper is sent the messages you typed in the conversation and the changes about to run, Secret values masked, and nothing else. Of a new value that is masked it is told only whether you typed it. It is at the same endpoint, with the same credentials: the cheapest light model they can call (Haiku, Flash, Luna...), or the model of the conversation if there is none.
* The dialog shows what will change, on which cluster, and defaults to Deny. `Esc` denies.
* Every tool call, allowed or refused, is written to an audit log, with the mode, who decided (you, your trust in the cluster, the gatekeeper or danger mode) and why (by default `agent-audit.log` next to the bosun log, `auditLog` changes it). Neither results nor the arguments of a command are stored in it.
* In a read-only cluster, or with `writes: false`, the agent cannot write at all.

### `bosun mcp`: the same tools for another client

`bosun mcp` serves the clusters of a [fleet](#multi-cluster) as [MCP](https://modelcontextprotocol.io) tools over standard input and output, for any MCP client to start and use. It takes the cluster flags of bosun (`--kubeconfig`, `--context`, `--contexts`, `--fleet`, ...). A read that names no cluster reads every cluster of the fleet and says what each answered; a change names the cluster it is made to. Results are capped and secrets are masked.

It only reads, unless you say which clusters it may change:

| Flag                          | Effect                                                                                                      |
|-------------------------------|-------------------------------------------------------------------------------------------------------------|
| `--allow-writes ctx1,ctx2`    | List the tools that change a cluster, for these contexts alone. Names only, no patterns, and each must be one of the clusters served. A read-only context stays read-only. |
| `--allow-exec`                | Also list `exec`, for the same contexts. Needs `--allow-writes`.                                             |
| `--max-writes N`              | The most changes one run may make (default 25, `0` for no limit).                                            |
| `--audit-log FILE`            | Where every call is recorded (default `agent-audit.log` next to the bosun log).                                |

No dialog asks you there: the contexts of `--allow-writes` are your approval, so name only the ones you mean, and let the client confirm the calls it makes. A client's configuration looks like this, whatever its exact file is called:

```json
{
  "mcpServers": {
    "bosun": {
      "command": "bosun",
      "args": ["mcp", "--fleet", "prod", "--allow-writes", "prod-staging"]
    }
  }
}
```

## Port Forwarding over websockets

bosun follows `kubectl` feature flag environment variables to enable/disable port-forwarding over websockets.
To disable Websocket support, set `KUBECTL_PORT_FORWARD_WEBSOCKETS=false`


## FastForwards

The `FastForwards` feature tells bosun how to default port-forwards. In situations where you are dealing with multiple containers or containers exposing multiple ports, it can be cumbersome to specify the desired port-forward from the dialog as in most cases, you already know which container/port tuple you desire. For these use cases, you can now annotate your manifests with the following annotations:

@ `bosun.io/auto-port-forwards`
  activates one or more port-forwards directly bypassing the port-forward dialog all together.
@ `bosun.io/port-forwards`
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
    bosun.io/auto-port-forwards: zorg::5556        # => will default to container zorg port 5556 and local port 5556. No port-forward dialog will be shown.
    # Or...
    bosun.io/port-forwards: bozo::9090:p1          # => launches the port-forward dialog selecting default port-forward on container bozo port named p1(8081)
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

## Custom Views

You can change which columns shows up for a given resource via custom views. To surface this feature, you will need to create a new configuration file, namely `$XDG_CONFIG_HOME/bosun/views.yaml`. This file leverages GVR (Group/Version/Resource) to configure the associated table view columns. If no GVR is found for a view the default rendering will take over (ie what we have now). Going wide will add all the remaining columns that are available on the given resource after your custom columns. To boot, you can edit your views config file and tune your resources views live!

Use `version/resource` for resources in the core API group and
`group/version/resource` for resources in a named API group. For example,
pods use `v1/pods`, while mutating webhook configurations use
`admissionregistration.k8s.io/v1/mutatingwebhookconfigurations`.

You can specify json parse expressions to further customize your resources rendering.

The new column syntax is as follows:

> COLUMN_NAME<:json_parse_expression><|column_attributes>

Where `:json_parse_expression` represents an expression to pull a specific snippet out of the resource manifest.
Similar to `kubectl -o custom-columns` command. This expression is optional.

> Important: Columns must be valid YAML strings. Thus if your column definition contains non-alpha chars
> they must figure with either single/double quotes or escaped via `\`

> Note: Be sure to watch bosun logs as any issues with the custom views specification are only surfaced in the logs.

Additionally, you can specify column attributes to further tailor the column rendering.
To use this you will need to add a `|` indicator followed by your rendering bits.
You can have one or more of the following attributes:

* `T` -> time column indicator
* `N` -> number column indicator
* `W` -> turns on wide column aka only shows while in wide mode. Defaults to the standard resource definition when present.
* `S` -> Ensures a column is visible and not wide. Overrides `wide` std resource definition if present.
* `H` -> Hides the column
* `L` -> Left align (default)
* `R` -> Right align

Here is a sample views configuration that customize a pods and services views.

```yaml
# $XDG_CONFIG_HOME/bosun/views.yaml
views:
  v1/pods:
    columns:
      - AGE
      - NAMESPACE|WR                                     # => Specifies the NAMESPACE column to be right aligned and only visible while in wide mode
      - ZORG:.metadata.labels.fred\.io\.kubernetes\.blee # => extract fred.io.kubernetes.blee label into it's own column
      - BLEE:.metadata.annotations.blee|R                # => extract annotation blee into it's own column and right align it
      - NAME
      - IP
      - NODE
      - STATUS
      - READY
      - MEM/RL|S                                         # => Overrides std resource default wide attribute via `S` for `Show`
      - '%MEM/R|'                                        # => Note: column names with non alpha names need to be quoted as columns must be strings!

  v1/pods@fred:                                          # => Customize columns for a given resource and namespace
    columns:
      - AGE
      - NAME|WR

  v1/pods@kube*:                                         # => You can also specify a namespace using a regular expression
    columns:
      - NAME
      - AGE
      - LABELS

  cool-kid:                                              # => You can also reference a specific alias and display a custom view for it
    columns:
      - AGE
      - NAMESPACE|WR

  v1/services:
    columns:
      - AGE
      - NAMESPACE
      - NAME
      - TYPE
      - CLUSTER-IP

  admissionregistration.k8s.io/v1/mutatingwebhookconfigurations:
    columns:
      - NAME
      - WEBHOOKS|N
      - AGE
      - POLICY:.webhooks[*].failurePolicy
      - TIMEOUT:.webhooks[*].timeoutSeconds|N
```


---

## Resource Jumps

bosun allows you to define custom jump shortcuts between Custom Resource Definitions (CRDs) and their related resources. This feature enables you to quickly jump from one CRD to its dependent or associated resources, similar to the built-in "jump to owner" behavior.

By default, bosun provides built-in jumps for standard Kubernetes resources (e.g., Deployment → Pods, Node → Pods). With custom jumps, you can extend this behavior to your own CRDs.

To use this feature, create a configuration file at `$XDG_CONFIG_HOME/bosun/jumps.yaml`. Ready-made rules are in [`jumps/`](jumps).

### Configuration Format

```yaml
# $XDG_CONFIG_HOME/bosun/jumps.yaml
jumps:
  # Define jump from source GVR to target GVR
  "myoperator.io/v1/patchplans":
    targetGVR: "myoperator.io/v1/patchjobs"
    fieldSelector: "spec.patchPlanRef={{.metadata.name}}"
```

### Configuration Fields

* **Source GVR** (map key): The Group/Version/Resource of the source CRD in format `group/version/resource` or `version/resource` for core resources
* **targetGVR**: The target resource to jump to
* **labelSelector** (optional): Kubernetes label selector to filter target resources. Supports Go template syntax
* **fieldSelector** (optional): Kubernetes field selector to filter target resources. Supports Go template syntax
* **targetNamespace** (optional): Controls namespace behavior:
  * Empty (default): Use the source resource's namespace (or cluster-scoped if source is cluster-scoped)
  * `all`: View resources across all namespaces
  * `<namespace-name>`: Jump to a specific namespace
  * `{{.spec.field}}`: Use template expression to extract namespace from source resource

### Template Syntax

Both `labelSelector` and `fieldSelector` support Go template syntax to dynamically reference fields from the selected (source) resource. Any field of the source object can be used on the **value** side of a selector:

* `{{.metadata.name}}` - The resource name
* `{{.metadata.namespace}}` - The resource namespace
* `{{.metadata.labels.key}}` - A specific label value
* `{{.spec.fieldName}}` - Any field from the source resource spec
* `{{.status.field}}` - Any field from the source resource status

> **Note:** The template above only controls the selector *value* (the right-hand side, computed from the source resource). For label selectors, the *key* can be any label and is matched server side. For **field selectors**, bosun applies the selector as a **local (client-side) filter** on the target resources, so the key may be any field path present in the target object (e.g. `metadata.name`, `spec.volumeName`), not just the API-selectable fields. This means field-selector jumps work even for resources whose fields are not server-side selectable. Field values are compared as strings, and the path is matched against the target object's manifest. For background on which fields the API server itself treats as selectable, see the Kubernetes docs on [CRD selectable fields](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#crd-selectable-fields).

### Examples

#### Jump from ArgoCD Application to Deployments

```yaml
jumps:
  "argoproj.io/v1alpha1/applications":
    targetGVR: "apps/v1/deployments"
    labelSelector: "app.kubernetes.io/instance={{.metadata.name}}"
```

#### Jump from Karpenter NodePool to Nodes

```yaml
jumps:
  "karpenter.sh/v1/nodepools":
    targetGVR: "v1/nodes"
    labelSelector: "karpenter.sh/nodepool={{.metadata.name}}"
    targetNamespace: "all"  # Nodes are cluster-scoped
```

### How It Works

1. When viewing a resource that has a custom jump rule defined
2. Pressing `Enter` on a selected item will:
   - Apply the template expressions using the selected resource's data
   - Jump to the target resource view with filters applied
   - Automatically apply the label/field selectors to show only related resources
   - Adjust the namespace context as configured

3. If no custom jump is defined, the default behavior applies (describe view or built-in jump)

## Plugins

bosun allows you to extend your command line and tooling by defining your very own cluster commands via plugins.
bosun looks at `$XDG_CONFIG_HOME/bosun/plugins.yaml` and, for the active context, at `$XDG_DATA_HOME/bosun/clusters/<cluster>/<context>/plugins.yaml`. It also scans the following directories for additional plugins:

* `$XDG_CONFIG_HOME/bosun/plugins`
* `$XDG_DATA_HOME/bosun/plugins`
* `$XDG_DATA_DIRS/bosun/plugins`

The plugin file content can be either a single plugin snippet, a collections of snippets or a complete plugins definition (see examples below...).

A plugin is defined as follows:

* Shortcut option represents the key combination a user would type to activate the plugin. Valid values are [a-z], Shift-[A-Z], Ctrl-[A-Z].
* Override option make that the default action related to the shortcut will be overridden by the plugin
* Confirm option (when enabled) lets you see the command that is going to be executed and gives you an option to confirm or prevent execution. It defaults to on for a plugin that defines inputs, off otherwise
* Description will be printed next to the shortcut in the bosun menu
* Scopes defines a collection of resources names/short-names for the views associated with the plugin. You can specify `all` to provide this shortcut for all views.
* Command represents ad-hoc commands the plugin runs upon activation
* Background specifies whether or not the command runs in the background
* Args specifies the various arguments that should apply to the command above
* OverwriteOutput boolean option allows plugin developers to provide custom messages on plugin stdout execution.
* Dangerous boolean option enables disabling the plugin when read-only mode is set.
* Inputs defines a list of input fields to prompt the user for before executing the plugin (see below)

#### Plugin Inputs

Plugins can define input fields that prompt users for values before execution. This is useful when you need dynamic values like replica counts, environment variables, or profile selections. A maximum of 5 inputs per plugin is allowed.

Each input has the following properties:

* `name` (required) -- the input identifier used to reference the value in args as `$INPUT_<NAME>` (uppercase)
* `label` -- the label shown to the user in the input dialog
* `type` (required) -- the input type: `string`, `number`, `bool`, or `dropdown`
* `required` -- when true, the user must provide a value before the plugin can execute
* `default` -- a default value pre-filled in the input field (must be a valid option for `dropdown`, `"true"`/`"false"` for `bool`, or a valid number for `number`)
* `options` -- for `dropdown` type only, defines the list of available choices

Input values are available in plugin args using the format `$INPUT_<NAME>` where `<NAME>` is the uppercase version of the input name.

**Input Types:**

| Type | Description | UI Element |
|------|-------------|------------|
| `string` | Free-form text input | Text field |
| `number` | Numeric input (integers and floats) | Text field with numeric validation |
| `bool` | Boolean toggle | Checkbox |
| `dropdown` | Selection from predefined options | Dropdown menu |

**Example:**

```yaml
plugins:
  demo-inputs:
    shortCut: Ctrl-Y
    description: Demo all input types
    scopes:
      - po
    command: bash
    args:
      - -c
      - >-
        echo "Pod: $NAME in $NAMESPACE ($CONTEXT)" &&
        echo "message=$INPUT_MESSAGE count=$INPUT_COUNT enabled=$INPUT_ENABLED env=$INPUT_ENVIRONMENT" &&
        read -p "Press Enter to return to bosun..."
    inputs:
      - name: message
        label: Enter a message
        type: string
        required: true
        default: hello world
      - name: count
        label: Enter a number
        type: number
        default: 3
      - name: enabled
        label: Enable feature
        type: bool
        default: true
      - name: environment
        label: Select environment
        type: dropdown
        default: staging
        options: [development, staging, production]
```

For a real-world example of plugin inputs, see [pvc-resize.yaml](plugins/pvc-resize.yaml) which prompts the user for a new PVC size before resizing. More plugins are in [`plugins/`](plugins).

bosun does provide additional environment variables for you to customize your plugins arguments. Currently, the available environment variables are as follows:

* `$RESOURCE_GROUP` -- the selected resource group
* `$RESOURCE_VERSION` -- the selected resource api version
* `$RESOURCE_NAME` -- the selected resource name
* `$NAMESPACE` -- the selected resource namespace
* `$NAME` -- the selected resource name
* `$CONTAINER` -- the current container if applicable
* `$FILTER` -- the current filter if any
* `$KUBECONFIG` -- the KubeConfig location.
* `$CLUSTER` the active cluster name
* `$CONTEXT` the active context name
* `$USER` the active user
* `$GROUPS` the active groups
* `$POD` while in a container view
* `$COL-<RESOURCE_COLUMN_NAME>` use a given column name for a viewed resource. Must be prefixed by `COL-`!

Curly braces can be used to embed an environment variable inside another string, or if the column name contains special characters. (e.g. `${NAME}-example` or `${COL-%CPU/L}`)

### Plugin Examples

Define several plugins and host them in a single file. These can live in the bosun root config so that they are available on any cluster. Additionally, you can define cluster/context specific plugins for your clusters of choice by adding a `clusters/clusterA/contextB/plugins.yaml` file under `$XDG_DATA_HOME/bosun`.

The following defines a plugin for viewing logs on a selected pod using `ctrl-l` as shortcut.

```yaml
# Define several plugins in a single file in the bosun root configuration
# $XDG_CONFIG_HOME/bosun/plugins.yaml
plugins:
  # Defines a plugin to provide a `ctrl-l` shortcut to tail the logs while in pod view.
  fred:
    shortCut: Ctrl-L
    override: false
    overwriteOutput: false
    confirm: false
    dangerous: false
    description: Pod logs
    scopes:
    - pods
    command: kubectl
    background: false
    args:
    - logs
    - -f
    - $NAME
    - -n
    - $NAMESPACE
    - --context
    - $CONTEXT
```

Similarly you can define the plugin above in a directory using either a file per plugin or several plugins per files as follow...

The following defines two plugins namely fred and zorg.

```yaml
# Multiple plugins in a single file...
# Loads plugins fred and zorg
# $XDG_DATA_HOME/bosun/plugins/misc-plugins/blee.yaml
fred:
  shortCut: Shift-B
  description: Bozo
  scopes:
  - deploy
  command: bozo

zorg:
  shortCut: Shift-Z
  description: Pod logs
  scopes:
  - svc
  command: zorg
```

Lastly you can define plugin snippets in their own file. The snippet will be named from the file name. In this case, we define a `bozo` plugin using a plugin snippet.

```yaml
# $XDG_DATA_HOME/bosun/plugins/schtuff/bozo.yaml
shortCut: Shift-B
description: Bozo
scopes:
- deploy
command: bozo
```

## RBAC

On RBAC enabled clusters, your users and groups need capabilities to use bosun to explore their Kubernetes cluster. bosun needs minimally read privileges at both the cluster and namespace level to display resources and metrics.

These rules below are just suggestions. You will need to customize them based on your environment policies. Editing or deleting resources needs more permissions. The permissions the metrics sources, [Flow](#flow) and the agent need are listed in their own sections.

### Cluster RBAC scope

```yaml
# bosun Reader ClusterRole
kind: ClusterRole
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: bosun
rules:
  # Grants RO access to cluster resources node and namespace
  - apiGroups: [""]
    resources: ["nodes", "namespaces"]
    verbs: ["get", "list", "watch"]
  # Grants RO access to RBAC resources
  - apiGroups: ["rbac.authorization.k8s.io"]
    resources: ["clusterroles", "roles", "clusterrolebindings", "rolebindings"]
    verbs: ["get", "list", "watch"]
  # Grants RO access to CRD resources
  - apiGroups: ["apiextensions.k8s.io"]
    resources: ["customresourcedefinitions"]
    verbs: ["get", "list", "watch"]
  # Grants RO access to metric server (if present)
  - apiGroups: ["metrics.k8s.io"]
    resources: ["nodes", "pods"]
    verbs: ["get", "list", "watch"]

# Sample bosun user ClusterRoleBinding
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: bosun
subjects:
  - kind: User
    name: alice
    apiGroup: rbac.authorization.k8s.io
roleRef:
  kind: ClusterRole
  name: bosun
  apiGroup: rbac.authorization.k8s.io
```

### Namespace RBAC scope

If your users are constrained to certain namespaces, bosun will need to following role to enable read access to namespaced resources.

```yaml
# bosun Reader Role (default namespace)
kind: Role
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: bosun
  namespace: default
rules:
  # Grants RO access to most namespaced resources
  - apiGroups: ["", "apps", "autoscaling", "batch", "extensions"]
    resources: ["*"]
    verbs: ["get", "list", "watch"]
  # Grants RO access to metric server
  - apiGroups: ["metrics.k8s.io"]
    resources: ["pods", "nodes"]
    verbs:
      - get
      - list
      - watch

# Sample bosun user RoleBinding
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: bosun
  namespace: default
subjects:
  - kind: User
    name: alice
    apiGroup: rbac.authorization.k8s.io
roleRef:
  kind: Role
  name: bosun
  apiGroup: rbac.authorization.k8s.io
```

## Skins

Skins are YAML files that change the bosun presentation layer. By default, bosun uses its built-in dark-navy palette ([`skins/bosun.yaml`](skins/bosun.yaml)), defined in [`assets/design/DESIGN.md`](assets/design/DESIGN.md). See the [`skins`](skins) directory for more examples, or browse the [skin gallery](SKINS.md).

You can set a default skin with the `bosun.ui.skin` attribute. You can also change the skin per context: set a `skin` field in the context config, e.g. `skin: dracula` (just the name of the skin file without the extension), and copy `skins/dracula.yaml` to the `$XDG_CONFIG_HOME/bosun/skins/` directory. You can also pick the skin by setting `BOSUN_SKIN` in the environment, e.g. `export BOSUN_SKIN="dracula"`.

In the case where your cluster spans several contexts, you can add a skin context configuration to your context configuration.
This is a collection of {context_name, skin} tuples (see the example below)

Colors can be defined by name or using a hex representation. A color named `default` indicates a transparent background, which preserves your terminal background color.

Custom header logos use a fixed area of 26 terminal columns and six art rows, with a
status row underneath. Extra columns and lines are clipped from the right and
bottom; tabs expand to four spaces and bracketed text is displayed literally.
Context logos override `bosun.ui.logo`; an empty or whitespace-only context logo
falls back to the global logo, and an empty global logo uses the stock art.
Stock and custom logos use the same layout; logo configuration does not resize
the resource view, prompt, or footer.

To skin a specific context, give its configuration file a `skin` (the name of a file in your skins directory) and, if you want, a `logo`:

```yaml
# $XDG_DATA_HOME/bosun/clusters/clusterX/contextY/config.yaml
bosun:
  cluster: clusterX
  skin: bosun
  logo: |
    PROD
    CLUSTER
```

The default skin for all contexts is `bosun.ui.skin` in the root configuration (see [Configuration](#configuration)).

A skin file has `bosun:` as its root key, with sections such as `body`, `prompt`, `info`, `dialog`, `frame` (`border`, `menu`, `crumbs`, `status`, `title`) and `views` (`table`, `yaml`, `logs`...). [`skins/bosun.yaml`](skins/bosun.yaml) is the complete reference; copy a skin and edit it.

## Development

```shell
make test        # unit tests
make lint        # golangci-lint
make build       # execs/bosun
```

`internal/e2e` runs the real bosun binary in a terminal (a private `tmux`) against in-process fake clusters, and asserts on the screen and on what the clusters received. They are behind the `e2e` build tag, so `go test ./...` stays fast:

```shell
go test -tags e2e ./internal/e2e/... -timeout 15m   # needs tmux; -update rewrites the golden screens
```

A test is a few lines: `h := e2e.Start(t, e2e.Options{Clusters: 3, Args: []string{"--contexts", e2e.ContextList(3)}})`, then `h.Type(":pods\n")`, `h.Press("Ctrl-D")`, `h.WaitFor("web-bravo-1")`, `h.Golden("name")`, `h.Cluster("bravo").Requests()`. To look at a feature by hand, `go run ./hack/fleetlab -clusters 3 -pods 200` starts seeded fake clusters (or `-profile gpu` for a 3-cluster GPU + vLLM simulator with DCGM telemetry) and prints the kubeconfig and `bosun` command to run against them, with an isolated configuration. Set `E2E_SCREENS_DIR` to keep the last screen of a failed test as plain text and ANSI.

## License

bosun is licensed under the [Apache License 2.0](LICENSE). It is a modified work derived from another project: see [NOTICE](NOTICE) for the attribution, and [LICENSE](LICENSE) for the terms.
