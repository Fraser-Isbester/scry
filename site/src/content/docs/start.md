---
title: Get started
description: Install scry, connect to your clusters and find your way around.
---

scry is a Kubernetes ops agent harness: an agent that reads and changes your clusters, the approvals and
limits around it, and a terminal UI where you both work. The same tools are open to other agents
[over MCP](/labs/scry/mcp/).

It is one binary. It reads your kubeconfig and talks to the clusters with the credentials you
already have. Nothing is installed in them. Only the [agent](/labs/scry/agent/) needs access to a model.

## Install

```sh
brew install fraser-isbester/tap/scry
```

For other ways to install, see [Install](/labs/scry/install/). Archives for macOS, Linux and Windows
are in the tap's [releases](https://github.com/Fraser-Isbester/homebrew-tap/releases), tagged
`scry-<version>`.

To build it, with Go 1.26.10 or newer:

```sh
git clone https://github.com/Fraser-Isbester/scry
cd scry && make build    # writes execs/scry
```

You also need:

- a terminal with 256 colours (`TERM=xterm-256color`)
- `kubectl` on your `PATH`, to edit resources and copy files
- an editor in `SCRY_EDITOR`, `KUBE_EDITOR` or `EDITOR`, to edit resources

## Run

```sh
scry                                  # your current context
scry --contexts prod-use1,prod-euw1   # several clusters in one table
scry -c deployments -A                # start on deployments, in every namespace
scry --readonly                       # nothing can be changed
```

## The header

The first three lines stay the same whether you are on one cluster or a hundred.

1. The context or fleet, whether it can be written to (`[RW]`, `[RO]` or `[MIXED]`), the namespace,
   and CPU and memory use.
2. How many clusters answer, how many nodes are ready, and whether the data is live. `stale` means a
   cluster has stopped answering.
3. The keys that matter in this view, and what the agent is doing.

`ctrl-e` opens the full header.

## Basic keys

| Key | Does |
| --- | --- |
| `:` | Go to a resource: `:pods`, `:deploy`, `:svc`, or any custom resource |
| `/` | Filter what is on screen |
| `enter` | Go into the row: a deployment's pods, a pod's containers |
| `esc` | Go back |
| `d` | Describe |
| `y` | YAML |
| `l` | Logs |
| `s` | Shell into a pod |
| `ctrl-y` | Ask the agent about what you are looking at |
| `?` | Every key of the current view |

`:q` or `ctrl-c` quits. All keys are listed in [Keys](/labs/scry/keys/).

## Next

- [Browse and edit resources](/labs/scry/browse/)
- [Logs, shells and ports](/labs/scry/logs/)
- [Fleets](/labs/scry/fleets/)
- [Configuration](/labs/scry/config/) and the [command line](/labs/scry/cli/)
- [Troubleshooting](/labs/scry/troubleshooting/)

## Demo clusters

The repository has a simulator. It starts fake clusters and prints the command that opens scry on
them:

```sh
go run ./hack/fleetlab                 # pods and deployments, on three clusters
go run ./hack/fleetlab -clusters 5 -pods 50   # more clusters, more pods in each
go run ./hack/fleetlab -profile shop   # four clusters with the same applications, and some drift
go run ./hack/fleetlab -profile gpu    # GPU nodes with live metrics
```

For real ones, `hack/fleet-kind.sh up 3` makes three [kind](https://kind.sigs.k8s.io) clusters whose
workloads differ.
