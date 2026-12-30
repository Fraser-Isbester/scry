---
title: Configuration
description: Configuration files and settings.
---

Everything is optional. scry reads YAML files and `scry info` prints where they are. On Linux:

| What | Where |
| --- | --- |
| `config.yaml`, `views.yaml`, `jumps.yaml`, `aliases.yaml`, `hotkeys.yaml`, `plugins.yaml`, `skins/` | `~/.config/scry` |
| Settings of one context | `~/.local/share/scry/clusters/<cluster>/<context>` |
| Log and screen dumps | `~/.local/state/scry` |

These follow `XDG_CONFIG_HOME`, `XDG_DATA_HOME` and `XDG_STATE_HOME`. An unknown key or a wrong type is
reported in the log.

## General settings

With its default:

```yaml
scry:
  refreshRate: 2               # seconds, for what cannot be watched. At least 2
  apiServerTimeout: 2m0s
  maxConnRetry: 5
  readOnly: false
  defaultView: ""              # a command to start on, such as "deploy"
  noExitOnCtrlC: false         # true: only :q quits
  portForwardAddress: localhost
  screenDumpDir: ~/.local/state/scry/screen-dumps
  skipLatestRevCheck: false    # true: do not look for new versions
  disablePodCounting: false    # true: do not count the pods of each node
  liveViewAutoRefresh: false   # keep describe and YAML up to date

  ui:
    skin: scry
    headless: true             # the compact header. false: the full one
    oneLine: false             # one line instead of three
    logoless: false
    crumbsless: false
    splashless: false
    animations: true
    noIcons: false
    enableMouse: false
    reactive: false            # reload skins and views when their files change
    invert: false              # turn a dark skin light, or the reverse
    defaultsToFullScreen: false
    useFullGVRTitle: false     # apps/v1/deployments instead of deployments
    logo: ""                   # your own, up to 26 columns by 6 rows

  logger:
    tail: 100                  # lines to fetch, up to 5000
    buffer: 5000               # lines to keep, up to 5000
    sinceSeconds: -1           # how far back. -1: only follow
    textWrap: false
    showTime: false
    disableAutoscroll: false
    columnLock: false
    logBufferSize: 50          # raise it if lines are dropped

  thresholds:                  # percent
    cpu: {warn: 70, critical: 90}
    memory: {warn: 70, critical: 90}
```

These have their own pages: [`fleets` and `fleetView`](/labs/scry/fleets/),
[`istio`](/labs/scry/mesh/), [`metrics`](/labs/scry/metrics/) and
[`shellPod`](/labs/scry/logs/#node-shell).

`gpuVendors` maps a vendor's name to the resource name of its GPUs, for the [GPU view](/labs/scry/gpus/).
scry already knows `nvidia.com/gpu`, `nvidia.com/gpu.shared`, `amd.com/gpu` and `gpu.intel.com/i915`.

## Agent settings

`provider` and `model` are required once the section exists. Leave the section out to
[use what is in your environment](/labs/scry/agent/#model-setup).

| Key | Default | Meaning |
| --- | --- | --- |
| `provider` | | `anthropic` (Messages API) or `openai` (Chat Completions API) |
| `model` | | The model's id |
| `baseURL` | the provider's | Any compatible endpoint |
| `apiKeyEnv` | | Name of the variable that holds the key |
| `apiKeyCommand` | | A command that prints the key, run without a shell. Instead of `apiKeyEnv` |
| `authHeader`, `authScheme` | | Where the key goes, and what precedes it, such as `Bearer` |
| `vertex` | | `project` and `region` (`global`) on Vertex AI. Uses your Google login, not a key |
| `headers`, `queryParams` | | Added to each request. Not for credentials |
| `writes` | `true` | `false`: it can only read |
| `revealSecrets` | `false` | `true`: send secret values to the model |
| `maxSteps` | `16` | Rounds of tools in one reply, up to 64 |
| `maxTokens` | `32000` | Longest reply |
| `maxTokensParam` | | `max_tokens` or `max_completion_tokens`, for `openai` |
| `contextBudget` | `60000` | Tokens of conversation to keep, at least 4000 |
| `maxResultBytes` | `32768` | Longest result of one tool, from 4096 to 1048576 |
| `requestTimeout` | `2m0s` | |
| `systemPrompt` | | Your own instructions |
| `auditLog` | beside the log | Where every tool call is recorded |
| `mcpServers` | | [Other tools](/labs/scry/agent/#mcp-servers). Each has `name`, `command`, `args`, `env`, `passEnv`, `confirm` (`always` or `writes`), `timeout` (`30s`) and `disabled` |

## Per-context settings

`~/.local/share/scry/clusters/<cluster>/<context>/config.yaml` holds what is particular to one:

```yaml
scry:
  cluster: prod-use1
  readOnly: true
  skin: red
  logo: |
    PROD
  namespace:
    active: shop
    lockFavorites: false       # true: visiting a namespace does not change the list
    favorites: [shop, kube-system]
  view:
    active: deploy
  proxy:
    address: http://proxy.example.com:3128
  metrics: {source: thanos}
  featureGates:
    nodeShell: false
```

scry writes this file too, to remember your namespace and view. The same folder can hold
`aliases.yaml`, `hotkeys.yaml` and `plugins.yaml` for that context.

## Environment variables

| Variable | Does |
| --- | --- |
| `SCRY_CONFIG_DIR` | One directory for all configuration, with `skins/` and `screen-dumps/` inside it. The log then goes to a temporary directory |
| `SCRY_LOGS_DIR` | Where `scry.log` goes. Before `SCRY_CONFIG_DIR` |
| `SCRY_SKIN` | The [skin](/labs/scry/skins/) to use. Before any `skin` in a file |
| `SCRY_EDITOR` | The editor. Before `KUBE_EDITOR` and `EDITOR` |
| `SCRY_DEFAULT_PF_ADDRESS` | Replaces `portForwardAddress` |
| `SCRY_FEATURE_GATE_NODE_SHELL` | The default of `nodeShell` |
| `SCRY_EPHEMERAL` | `1` or `true`: the same as `--ephemeral`, no persistent [background process](/labs/scry/daemon/) |
| `SCRY_CLIPBOARD` | `native` uses the system's clipboard tools, `osc52` asks the terminal. `auto`, the default, tries the first and then the second |
| `SCRY_OSC52_MAX` | Longest text to copy through the terminal, in encoded bytes. `74994` by default |

## Troubleshooting

```sh
scry info           # where everything is
scry -l debug       # write more to the log
tail -f ~/.local/state/scry/scry.log
```
