---
title: Command reference
description: Every command and flag.
---

`scry` opens the terminal interface. A flag wins over the same setting in
[`config.yaml`](/labs/scry/config/), for that session.

Paths below are the defaults on Linux. `scry completion --help` explains shell completion.

<!-- Generated from --help by labs-cli-docs. Do not edit below. -->

## scry

```text wrap
Scry is a CLI to view and manage your Kubernetes clusters.

Usage:
  scry [flags]
  scry [command]

Available Commands:
  completion  Generate the autocompletion script for the specified shell
  help        Help about any command
  info        List Scry configurations info
  mcp         Serve the clusters to an MCP client over stdio
  serve       Run the scry background daemon over a Unix domain socket
  version     Print version/build info

Flags:
  -A, --all-namespaces                 Launch Scry in all namespaces
      --as string                      Username to impersonate for the operation
      --as-group stringArray           Group to impersonate for the operation
      --certificate-authority string   Path to a cert file for the certificate authority
      --client-certificate string      Path to a client certificate file for TLS
      --client-key string              Path to a client key file for TLS
      --cluster string                 The name of the kubeconfig cluster to use
  -c, --command string                 Overrides the default resource to load when the application launches
      --context string                 The name of the kubeconfig context to use
      --contexts strings               Comma separated kubeconfig contexts to connect to at once (repeatable)
      --crumbsless                     Turn Scry crumbs off
      --ephemeral                      Run an in-process ephemeral daemon instead of attaching to a persistent background daemon
      --fleet string                   The name of a fleet of contexts defined in the Scry config
      --headless                       Turn Scry header off (compact 1-row bridge bar) (default true)
  -h, --help                           help for scry
      --idle-timeout duration          Idle timeout for a spawned scry daemon (0 disables) (default 15m0s)
      --insecure-skip-tls-verify       If true, the server's caCertFile will not be checked for validity
      --invert                         Invert skin (dark to light, light to dark), preserving colors
      --kubeconfig string              Path to the kubeconfig file to use for CLI requests
      --logFile string                 Specify the log file (default "~/.local/state/scry/scry.log")
  -l, --logLevel string                Specify a log level (error, warn, info, debug) (default "info")
      --logoless                       Turn Scry logo off
  -n, --namespace string               If present, the namespace scope for this CLI request
      --readonly                       Sets readOnly mode by overriding readOnly configuration setting
  -r, --refresh float32                Specify the default refresh rate as a float (sec) (default 2)
      --request-timeout string         The length of time to wait before giving up on a single server request
      --screen-dump-dir string         Sets a path to a dir for a screen dumps
      --sessions-dir string            Directory for durable agent session logs
      --socket string                  Unix domain socket path for the scry daemon
      --splashless                     Turn Scry splash screen off
      --token string                   Bearer token for authentication to the API server
      --user string                    The name of the kubeconfig user to use
      --workspace string               Workspace ID to attach to on the scry daemon (default "default")
      --write                          Sets write mode by overriding the readOnly configuration setting

Use "scry [command] --help" for more information about a command.
```

## scry info

```text wrap
List Scry configurations info

Usage:
  scry info [flags]

Flags:
  -h, --help   help for info
```

## scry mcp

```text wrap
Serve a fleet of clusters as MCP tools over stdio, for an MCP client to use.

Standard output carries the protocol and nothing else. Tools only read, unless
--allow-writes names the contexts that may be changed: then the changing tools
are listed too, for those contexts alone. Every call is audited.

Usage:
  scry mcp [flags]

Flags:
      --allow-exec                     List the exec tool, for the contexts of --allow-writes
      --allow-writes strings           Comma separated contexts the client may change. Names only, no wildcards. Without it, nothing can be changed
      --as string                      Username to impersonate for the operation
      --as-group stringArray           Group to impersonate for the operation
      --audit-log string               The file every call is recorded in (default "~/.local/state/scry/agent-audit.log")
      --certificate-authority string   Path to a cert file for the certificate authority
      --client-certificate string      Path to a client certificate file for TLS
      --client-key string              Path to a client key file for TLS
      --cluster string                 The name of the kubeconfig cluster to use
      --context string                 The name of the kubeconfig context to use
      --contexts strings               Comma separated kubeconfig contexts to connect to at once (repeatable)
      --fleet string                   The name of a fleet of contexts defined in the Scry config
  -h, --help                           help for mcp
      --insecure-skip-tls-verify       If true, the server's caCertFile will not be checked for validity
      --kubeconfig string              Path to the kubeconfig file to use for CLI requests
      --logFile string                 Specify the log file (default "~/.local/state/scry/scry.log")
  -l, --logLevel string                Specify a log level (error, warn, info, debug) (default "info")
      --max-writes int                 The most changes one run may make (default 25)
  -n, --namespace string               If present, the namespace scope for this CLI request
      --request-timeout string         The length of time to wait before giving up on a single server request
      --token string                   Bearer token for authentication to the API server
      --user string                    The name of the kubeconfig user to use
```

## scry serve

```text wrap
Run the scry core gRPC daemon over a local Unix domain socket.

Clients attach to the daemon to share warm caches, workspace state, and
durable agent sessions across TUI restarts. The daemon exits cleanly once
it has been idle for --idle-timeout (or stays up when set to 0).

Usage:
  scry serve [flags]

Flags:
  -h, --help                    help for serve
      --idle-timeout duration   Shut down after this much idle time with no active streams, RPCs, or turns (0 disables) (default 15m0s)
      --readonly                Sets readOnly mode by overriding readOnly configuration setting
      --sessions-dir string     Directory for durable agent session logs (default "~/.local/state/scry/sessions")
      --socket string           Unix domain socket path for the scry daemon (default "/run/user/1000/scry/scry.sock")
      --write                   Sets write mode by overriding the readOnly configuration setting
```

## scry version

```text wrap
Print version/build information

Usage:
  scry version [flags]

Flags:
  -h, --help    help for version
  -s, --short   Prints Scry version info in short format
```
