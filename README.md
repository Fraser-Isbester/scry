# scry

Forked, with love, from [derailed/k9s](https://github.com/derailed/k9s).

**Kubernetes fleet terminal UI with a built-in operator agent and persistent local daemon.**

`scry` connects to one Kubernetes cluster or merges an entire fleet into a single keyboard-driven table. Every read and mutation routes strictly to the cluster of the selected row. Beside the table sits a built-in agent that inspects live cluster state, runs over the same RBAC and read-only boundaries you already hold, and requires explicit approval before any mutation.

```text
 prod-east [RW] · ns default                             cpu   ━━━━────────  41%   mem ━━━━━━━─────  63%           SCRY
 118/124 reachable · 4 syncing · 2 offline               nodes ━━━━━━━━━━━─ 2391/2410 ready                 ⇣ 42/s live
 <l> logs  <s> shell  <d> describe  <y> yaml  <e> edit  <ctrl-y> ask agent  <ctrl-e> more                   agent: idle
```

## Capabilities

- **Fleet-native tables** — Connect to one context or hundreds (`--contexts`, `--fleet`, `@istio`). Group identical objects across clusters (`Shift-G`), compare divergence (`Ctrl-W`), and route every action strictly to the owning cluster. Unreachable clusters are surfaced, never hidden or substituted.
- **Persistent UDS daemon (`scry serve`)** — Separates the terminal UI from the cluster watch, workspace FSM, and agent session runtime over a local Unix domain socket (`scry.sock`). Agent sessions and watches survive TUI restarts.
- **Built-in agent & MCP server** — Context-aware operator agent with explicit approval modes (`safety`, `auto`, `danger`), session replay, and multi-tab background watches. Expose the same cluster tools to any external MCP client via `scry mcp`.
- **Istio multi-cluster & Flow** — Discover mesh peers (`@istio`), inspect east-west gateways (`:mesh`), detect configuration drift (`:drift`), and trace service-to-service traffic (`:flow`).
- **Metrics & GPU visibility** — Pull CPU/memory from Prometheus, Thanos, or VictoriaMetrics per context or fleet; inspect GPU requests, utilization, and idle accelerators (`:gpu`).
- **Keyboard-first workflow** — Full resource browsing, filtering, describe, YAML, edit, logs, exec, port-forward, custom views, jumps, plugins, hotkeys, and skins (`skins/scry.yaml`).

## Install

### Homebrew

```shell
brew install fraser-isbester/tap/scry
```

### Release binaries

Prebuilt archives (`scry_<Os>_<arch>.tar.gz` / `.zip`) and `checksums.sha256` are published under [Fraser-Isbester/homebrew-tap](https://github.com/Fraser-Isbester/homebrew-tap/releases) tagged `scry-<version>`.

### Container image

```shell
docker run --rm -it -v ~/.kube/config:/root/.kube/config ghcr.io/fraser-isbester/scry
```

Multi-arch (`linux/amd64`, `linux/arm64`) with `kubectl` bundled. Tagged with release versions, `latest`, and `edge`.

### From source

Requires Go 1.26.10+ (see `go.mod`).

```shell
git clone https://github.com/Fraser-Isbester/scry.git
cd scry
make build        # writes execs/scry
./execs/scry
```

## Quick start

```shell
# Open the current kubeconfig context
scry

# Connect to multiple clusters or a named fleet
scry --contexts prod-use1,prod-euw1
scry --fleet prod

# Start in read-only mode (all mutations disabled)
scry --readonly

# Jump straight to deployments across all namespaces
scry -c deployments -A

# Serve fleet tools over MCP stdio for an external client
scry mcp --fleet prod

# Print config, log, and socket locations
scry info
```

Press `?` for key bindings in the active view, `:` to open the command prompt (`:pods`, `:dp`, `:ctx`, `:mesh`, `:q`), `Ctrl-E` to toggle the full header, and `Ctrl-Y` to open the agent panel.

## Three-line header

The compact header keeps the same layout for 1 cluster or 500:

- **Line 1:** Active context or fleet, `[RW]` / `[RO]` / `[MIXED]`, namespace, CPU/memory meters, and the `SCRY` wordmark.
- **Line 2:** Cluster reachability breakdown, ready node count, and live informer event rate (`quiet` when all clusters are reachable and idle, `stale` if any cluster is degraded).
- **Line 3:** Contextual keys for the current view (write keys omitted in `[RO]` contexts), `<ctrl-y> ask agent`, `<ctrl-e> more`, and live agent status (`idle`, `working`, `needs approval`).

`--splashless` disables the startup ripple; `ui.animations: false` disables both startup and wordmark motion.

## Prerequisites

- 256-color terminal (`export TERM=xterm-256color`).
- Editor for resource edits (`SCRY_EDITOR`, `KUBE_EDITOR`, or `EDITOR`).
- `kubectl` on `PATH` for edit and file-copy operations.
- Standard kubeconfig (`--kubeconfig`, `KUBECONFIG`, `--context`).

## Documentation

| Guide | Covers |
| --- | --- |
| [Key bindings, logs & port-forwarding](docs/key-bindings.md) | Navigation keys, debug logs (`scry.log`), node shell, WebSocket port-forwarding, FastForwards |
| [Configuration](docs/configuration.md) | `config.yaml` (`scry:` root key), XDG paths, `SCRY_*` environment variables, CLI flags |
| [Multi-cluster, Istio, Flow, Metrics & GPU](docs/multi-cluster.md) | Fleets, grouped rows, `@istio`, `:mesh`, `:drift`, `:flow`, Prometheus/Thanos, GPU views |
| [Agent & MCP server](docs/agent-and-mcp.md) | Provider setup, slash commands, approval modes, redaction guarantees, `scry mcp` |
| [Customization](docs/customization.md) | Command aliases, hotkeys, custom views, resource jumps, plugins, skins ([`SKINS.md`](SKINS.md)) |
| [RBAC](docs/rbac.md) | Minimum cluster-scoped and namespace-scoped RBAC manifests |

## Security & non-negotiable guarantees

- **No cluster credentials read or logged** — Cluster secrets (including Istio remote secrets) are never stored, logged, or displayed. Only API server URLs are matched against your local kubeconfig.
- **Fail visibly, never cross-route** — Unresolved or unhealthy clusters are refused rather than falling back to another cluster.
- **Per-context write gating** — Read-only contexts cannot execute mutations, and grouped multi-cluster rows never trigger writes.
- **Agent key isolation** — API keys come only from environment variables (`apiKeyEnv`) or `apiKeyCommand`, are never logged or passed to child MCP servers, and tool outputs can never self-approve mutations.

See [SECURITY.md](SECURITY.md) for vulnerability reporting and [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines.

## License

Apache License 2.0. See [LICENSE](LICENSE), [COPYING](COPYING), and [NOTICE](NOTICE).
