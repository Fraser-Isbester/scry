---
title: Troubleshooting
description: Common problems, what causes them and how to fix them.
---

Start with the log. Most of the answers below are in it.

## Find the log

`scry info` prints where the log, the configuration and the skins are. On Linux the log is
`~/.local/state/scry/scry.log` unless `XDG_STATE_HOME` is set. `SCRY_LOGS_DIR` moves it, and
`--logFile` names another file for one run.

The level is `info`. To see more:

```sh
scry --logLevel debug    # or -l debug. One of error, warn, info, debug
```

## Colours look wrong

scry needs a terminal with 256 colours. Check `TERM`, and set it if it is something smaller:

```sh
export TERM=xterm-256color
```

If the colours are right but hard to read on your background, `--invert` or `ui.invert: true` turns
a dark skin light and a light one dark. [Skins](/labs/scry/skins/) has the others.

## The skin does not change

A skin is used only if its file is in the skins directory that `scry info` prints. `SCRY_SKIN` and
`ui.skin` with a name that has no file there are ignored without a message. The order is
`SCRY_SKIN`, then the `skin` of [the context's file](/labs/scry/config/#per-context-settings), then
`ui.skin` in `config.yaml`.

## A cluster is stale or does not answer

`stale` in the header means a cluster has stopped answering. The other clusters carry on, its rows
are marked stale and then leave, and they return when it does. `ctrl-v` lists the contexts with the
unreachable ones first. Check that cluster with your own credentials, for example
`kubectl --context <name> get nodes`. See [fleets](/labs/scry/fleets/#unreachable-clusters).

## Forbidden, or resources are missing

scry has no access of its own. It uses your credentials and shows what they may see. `:perm` lists
what each cluster allows you, and [cluster permissions](/labs/scry/rbac/) has roles to grant.

## CPU and memory are empty

The figures come from each cluster's `metrics-server`, or from Prometheus if the context is set up
for it. A cluster with neither has none to show. See [metrics](/labs/scry/metrics/).

## Edit does nothing

Editing runs `kubectl`, so it must be on your `PATH`. Without it the error is
`kubectl command is not in your path`. It also needs an editor: scry reads only `SCRY_EDITOR` and
passes it to `kubectl` as `KUBE_EDITOR`, and `kubectl` itself honours `KUBE_EDITOR` and `EDITOR`.
`SCRY_EDITOR` may carry arguments, such as `code -w`, but its first word must be a program on your
`PATH`.

## Changes are refused

The context is read-only, which the header shows as `[RO]`. The keys that change something are
missing, and the agent is refused with `context "<name>" is read-only`. It comes from `--readonly`,
from `readOnly: true` in `config.yaml` or in the context's file, or from a configuration file that
scry could not read. `--write` overrides the configuration for one run. See
[safety](/labs/scry/safety/).

## The agent does not answer

`No model credentials were found.` means none of the providers is set up. Set one of
`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` or `GEMINI_API_KEY`, or sign in with `ant auth login`, then
run `:agent use`. Or name the provider under `scry.agent` in `config.yaml`. See
[model setup](/labs/scry/agent/#model-setup).

## Copy does not reach the clipboard

`osc52 clipboard unavailable: stdout is not a tty or TERM=dumb` means scry tried to copy through
the terminal and could not. `SCRY_CLIPBOARD=native` uses the system's clipboard tools instead, and
`osc52` asks the terminal. The default, `auto`, tries both.

## A change to the configuration is ignored

`scry config reload failed. Check scry logs!` means scry could not load the file you saved. The
reason is in [the log](#find-the-log). Fix the file and save again.

## Reset scry

`scry info` prints the real paths on your machine. These are the defaults on Linux. Move them
away, or delete them, and scry starts as new:

- the configuration directory, `~/.config/scry`: `config.yaml`, `views.yaml`, `jumps.yaml`,
  `aliases.yaml`, `hotkeys.yaml`, `plugins.yaml` and `skins/`
- the settings of each context, `~/.local/share/scry/clusters`
- the log and the screen dumps, `~/.local/state/scry`

To try a clean setup without deleting anything, point `SCRY_CONFIG_DIR` at an empty directory:

```sh
SCRY_CONFIG_DIR=$(mktemp -d) scry
```
