---
title: Local Daemon
description: Understand how scry serve manages cluster watches, workspace state, and persistent agent sessions.
---

`scry` uses a three-tier architecture where a lightweight local daemon (`scry serve`) owns cluster informers, workspace state, and agent session logs over a Unix domain socket (`scry.sock`).

## Automatic lifecycle

When you run `scry`, it automatically attaches to an existing daemon at `$XDG_RUNTIME_DIR/scry/scry.sock` (or `/tmp/scry-<uid>/scry.sock`) or spawns one in the background.

- Closing the TUI disconnects only the terminal client; active agent runs, session transcripts, and background watches continue running.
- When no clients or active watches remain, the daemon shuts down automatically after its idle timeout.
- The socket directory is created with `0700` permissions, the socket with `0600`, and peer-credential verification ensures only your own UID can connect.

## Running or stopping the daemon manually

```shell
# Run the daemon in the foreground
scry serve

# Inspect socket, config, and log locations
scry info

# Gracefully stop any running local daemon
pkill -TERM -f 'scry serve'
```
