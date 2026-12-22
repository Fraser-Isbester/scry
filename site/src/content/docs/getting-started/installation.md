---
title: Installation
description: Install scry via Homebrew, release archives, Docker, or from source.
---

## Homebrew (macOS & Linux)

```shell
brew install fraser-isbester/tap/scry
```

## Prebuilt binaries

Download `scry_<Os>_<arch>.tar.gz` (or `.zip` on Windows) and `checksums.sha256` from [Fraser-Isbester/homebrew-tap](https://github.com/Fraser-Isbester/homebrew-tap/releases) tagged `scry-<version>`.

## Container image

Multi-arch images (`linux/amd64`, `linux/arm64`) are published to GHCR with `kubectl` bundled:

```shell
docker run --rm -it -v ~/.kube/config:/root/.kube/config ghcr.io/fraser-isbester/scry
```

## Build from source

Requires Go 1.26.10+ (matching `go.mod`):

```shell
git clone https://github.com/Fraser-Isbester/scry.git
cd scry
make build        # writes execs/scry
./execs/scry
```

## Prerequisites

- A 256-color terminal (`export TERM=xterm-256color`).
- A standard kubeconfig (`--kubeconfig`, `KUBECONFIG`, or `~/.kube/config`).
- `kubectl` on `PATH` for resource editing and file copy operations.
- An editor configured via `SCRY_EDITOR`, `KUBE_EDITOR`, or `EDITOR`.
