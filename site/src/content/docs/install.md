---
title: Install
description: Install scry with Homebrew, from a release archive, as a container image or from source.
---

scry is one binary. Nothing is installed in your clusters.

## Homebrew

On macOS and Linux:

```sh
brew install fraser-isbester/tap/scry
```

The formula installs the released binary. Nothing is built on your machine.

To upgrade:

```sh
brew update
brew upgrade scry
```

## Release archives

Archives are published on the tap repository's
[releases](https://github.com/Fraser-Isbester/homebrew-tap/releases), tagged `scry-<version>`.

| OS | Architecture | Archive |
| --- | --- | --- |
| Linux | amd64 | `scry_Linux_amd64.tar.gz` |
| Linux | arm64 | `scry_Linux_arm64.tar.gz` |
| macOS | amd64 | `scry_Darwin_amd64.tar.gz` |
| macOS | arm64 | `scry_Darwin_arm64.tar.gz` |
| Windows | amd64 | `scry_Windows_amd64.zip` |
| Windows | arm64 | `scry_Windows_arm64.zip` |

Each archive holds the `scry` binary. Unpack it and put the binary on your `PATH`:

```sh
tar -xzf scry_Linux_amd64.tar.gz scry
sudo install scry /usr/local/bin/scry
```

### Verify the download

Each release has a `checksums.sha256` file. Download it next to the archive, then:

```sh
sha256sum --check --ignore-missing checksums.sha256       # Linux
shasum -a 256 --check --ignore-missing checksums.sha256   # macOS
```

## Container image

A multi-architecture image (amd64 and arm64) is published to the GitHub container registry as
`ghcr.io/fraser-isbester/scry`.

| Tag | Is |
| --- | --- |
| `latest` | The last stable release |
| `<version>` | One release, as tagged |
| `edge` | The latest commit on master |

The image holds scry and `kubectl`. Mount your kubeconfig to run it:

```sh
docker run --rm -it -v ~/.kube/config:/root/.kube/config ghcr.io/fraser-isbester/scry
```

A kubeconfig that calls a helper program to log in, such as a cloud provider's CLI, will not work
in the container unless that program is there too.

## Build from source

You need Go 1.26.10 or newer and `make`.

```sh
git clone https://github.com/Fraser-Isbester/scry
cd scry && make build    # writes execs/scry
```

## Requirements

- a terminal with 256 colours (`TERM=xterm-256color`)
- a kubeconfig. `--kubeconfig`, `KUBECONFIG` and `--context` work as they do in `kubectl`
- `kubectl` on your `PATH`, to edit resources and copy files
- an editor, to edit resources. scry reads only `SCRY_EDITOR` and passes it to `kubectl` as
  `KUBE_EDITOR`, and `kubectl` itself honours `KUBE_EDITOR` and `EDITOR`.

Only the [agent](/labs/scry/agent/) needs access to a model.

## Check the install

```sh
scry version      # version, commit and build date
scry version -s   # the same, without the logo
scry info         # where scry keeps its files
```

## Where scry keeps its files

scry follows the XDG base directories.

| What | Where |
| --- | --- |
| Configuration, skins, plugins, hotkeys, aliases | `$XDG_CONFIG_HOME/scry` |
| Settings kept for each cluster and context | `$XDG_DATA_HOME/scry/clusters` |
| Logs and screen dumps | `$XDG_STATE_HOME/scry` |

Two variables move them:

| Variable | Does |
| --- | --- |
| `SCRY_CONFIG_DIR` | Keeps configuration, cluster settings and screen dumps in this one directory. The log then goes to a temporary directory, unless `SCRY_LOGS_DIR` is set |
| `SCRY_LOGS_DIR` | Writes the log file to this directory |

`scry info` prints the paths in use. [Configuration](/labs/scry/config/) covers the files
themselves.

## Uninstall

```sh
brew uninstall scry
```

If you installed from an archive or built from source, delete the binary instead.

To remove your settings as well, delete the directories that `scry info` lists. Do this before you
remove the binary.

## Next

[Get started](/labs/scry/start/) covers the first run. If scry does not start, see
[Troubleshooting](/labs/scry/troubleshooting/).
