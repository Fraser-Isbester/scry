---
title: MCP Server
description: Expose scry's fleet-aware Kubernetes tools to external MCP clients over stdio.
---

`scry mcp` exposes the same read-only and approval-gated Kubernetes fleet tools over the Model Context Protocol (MCP) stdio transport, so external clients (IDEs, CLI agents, or custom orchestrators) can inspect your clusters through `scry`.

## Usage

```shell
# Serve the current kubeconfig context
scry mcp

# Serve a multi-cluster fleet
scry mcp --fleet prod

# Enforce read-only mode
scry mcp --fleet prod --readonly
```

## Example MCP client configuration

```json
{
  "mcpServers": {
    "scry": {
      "command": "scry",
      "args": ["mcp", "--fleet", "prod", "--readonly"]
    }
  }
}
```

All non-negotiable security boundaries apply: cluster secrets are never returned, read-only contexts reject writes, and agent API keys are stripped from child MCP server environments.
