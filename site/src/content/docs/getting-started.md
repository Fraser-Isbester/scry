---
title: Getting Started
description: Install scry, connect to a cluster or fleet, and learn the three-line header.
---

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

Multi-arch (`linux/amd64`, `linux/arm64`) with `kubectl` bundled.

### From source

Requires Go 1.26.10+ (matching `go.mod`).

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
