# Configuration

## Configuration

scry keeps its configuration as YAML files in a `scry` directory. It uses [XDG](https://specifications.freedesktop.org/basedir-spec/basedir-spec-latest.html) to locate them, and `scry info` prints where. On Linux, the defaults are:

| What                                                                               | Where                                                              |
|------------------------------------------------------------------------------------|--------------------------------------------------------------------|
| `config.yaml`, `views.yaml`, `jumps.yaml`, `aliases.yaml`, `hotkeys.yaml`, `plugins.yaml`, `skins/` | `$XDG_CONFIG_HOME/scry` (`~/.config/scry`)             |
| Per-context `config.yaml`, `aliases.yaml`, `hotkeys.yaml`, `plugins.yaml`           | `$XDG_DATA_HOME/scry/clusters/<cluster>/<context>` (`~/.local/share/scry/clusters/...`) |
| Logs (`scry.log`), screen dumps (`screen-dumps/`)                                   | `$XDG_STATE_HOME/scry` (`~/.local/state/scry`)                       |

On other systems the locations are those of the XDG library: see `scry info`.

Environment variables:

| Variable                          | Effect                                                                                           |
|-----------------------------------|--------------------------------------------------------------------------------------------------|
| `SCRY_CONFIG_DIR`                  | Use this directory for everything that is configuration: `config.yaml`, the other files, `skins/`, `clusters/` and `screen-dumps/`. The logs then go to a temporary directory, unless `SCRY_LOGS_DIR` is set. |
| `SCRY_LOGS_DIR`                    | The directory of `scry.log`.                                                                      |
| `SCRY_SKIN`                        | The name of the skin to use, when its file exists in the skins directory.                        |
| `SCRY_EDITOR`                      | The editor used to edit resources. Takes precedence over `KUBE_EDITOR` and `EDITOR`.             |
| `SCRY_DEFAULT_PF_ADDRESS`          | The local address port-forwards bind to, for all clusters. Overrides `portForwardAddress`.       |
| `SCRY_FEATURE_GATE_NODE_SHELL`     | `true` or `false`: the default of the `nodeShell` [feature gate](#node-shell) of every context.  |
| `SCRY_CLIPBOARD`                   | `auto` (default), `native` or `osc52`. `auto` tries the native clipboard utilities first, then falls back to OSC52 when available. `native` only uses them (xclip, xsel, wl-clipboard...). `osc52` forces OSC52 writes. |
| `SCRY_OSC52_MAX`                   | The maximum encoded size of an OSC52 payload in bytes, above which the copy is rejected. Default `74994`. |

Port-forwards over websockets follow the `kubectl` environment variable `KUBECTL_PORT_FORWARD_WEBSOCKETS`; see [Port forwarding over websockets](#port-forwarding-over-websockets).

The main configuration file, with its defaults. Every key is optional. The `fleets`, `istio`, `metrics` and `agent` keys have their own sections below.

```yaml
# $XDG_CONFIG_HOME/scry/config.yaml
scry:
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
  # The path to screen dumps. Default: $XDG_STATE_HOME/scry/screen-dumps (see `scry info`)
  screenDumpDir: /tmp/dumps
  # Represents ui poll intervals in seconds. Default 2.0 secs. Minimum value is 2.0 - values below will be capped to the minimum.
  # Resources scry watches (pods, nodes, deployments...) show changes within a fraction of a second, and are refreshed
  # at this rate only to move what depends on time (ages, highlights) and as a safety net. Resources scry can't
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
  # Toggles whether scry should exit when CTRL-C is pressed. When set to true, you will need to exit via the :quit command. Default is false.
  noExitOnCtrlC: false
  # The local address port-forwards bind to; localhost when unset. SCRY_DEFAULT_PF_ADDRESS, when set, overrides this value.
  portForwardAddress: localhost
  # Toggles whether scry should check for the latest revision from the GitHub repository releases. Default is false.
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
    # Built-in default is the dark-navy Scry palette (skins/scry.yaml). Set a skin name from $XDG_CONFIG_HOME/scry/skins/ to override, or use SCRY_SKIN.
    skin: scry
    # Replaces the header logo with custom ascii art. Can be overridden per context.
    logo: |
      MY
      SCRY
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
