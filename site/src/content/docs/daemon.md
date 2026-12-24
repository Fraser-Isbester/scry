---
title: The background process
description: Why scry leaves something running, and how to stop it.
---

The first `scry` you open starts a second one behind it, `scry serve`. It holds the agent's
conversations, so closing the terminal does not end them. The next `scry` finds it and connects.

It stops by itself after 15 minutes with nothing to do. `--idle-timeout` changes that, and `0` keeps
it up.

Only you can reach it. It listens on a Unix socket that other users cannot open, and it checks who is
calling. Nothing listens on the network.

| | Where |
| --- | --- |
| Socket | `$XDG_RUNTIME_DIR/scry/scry.sock`, or `scry-<uid>/scry.sock` in the temporary directory |
| Conversations | `$XDG_STATE_HOME/scry/sessions`, usually `~/.local/state/scry/sessions` |

`--socket` and `--sessions-dir` move them. `--workspace <name>` keeps separate sets of conversations
in one process.

## Do without it

```sh
scry --ephemeral       # or SCRY_EPHEMERAL=1
```

Everything then runs in the one process and ends with it.

## Run it yourself

`scry serve` runs it in the foreground, for a service manager or to watch what it does. Stop one that
is in the background with:

```sh
pkill -f 'scry serve'
```
