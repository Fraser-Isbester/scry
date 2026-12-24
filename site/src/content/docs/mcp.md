---
title: Use it from another agent
description: Serve your clusters as MCP tools with scry mcp.
---

`scry mcp` gives another agent the tools that scry's own has, over standard input and output:

```sh
claude mcp add scry -- scry mcp --fleet prod
```

Or in a client's configuration file:

```json
{
  "mcpServers": {
    "scry": { "command": "scry", "args": ["mcp", "--fleet", "prod"] }
  }
}
```

It takes the same `--contexts`, `--fleet` and `--kubeconfig` as scry. A read covers every cluster
unless it names one, and says what each answered. Secret values are masked.

## Tools that read

| Tool | Does |
| --- | --- |
| `list_clusters` | The clusters, their health and whether they can be changed |
| `list_api_resources` | The resource types they serve |
| `list_resources` | Objects of a type, as a table |
| `get_resource`, `describe_resource` | One object, wherever it is |
| `get_logs`, `list_events` | A pod's logs, and events |
| `fleet_drift`, `drift_diff` | What differs between clusters |
| `mesh_identity` | Each cluster's place in the Istio mesh |
| `prom_query`, `fleet_metrics` | PromQL, and the state of the metrics sources |
| `check_permissions` | What your access allows |
| `gpu_summary`, `inference_metrics` | GPUs, and vLLM, SGLang and TensorRT-LLM serving metrics |

## Let it change things

Nothing can be changed until you name the contexts. There are no patterns, and no dialog will ask
you: the flag is your approval.

```sh
scry mcp --fleet prod --allow-writes prod-staging
```

This adds `apply_manifest`, `patch_resource`, `scale`, `restart`, `label_resource`,
`annotate_resource` and `delete_resource`, for those contexts alone. `--allow-exec` adds `exec`.

A run may make 25 changes; `--max-writes` moves that. A read-only context stays read-only. Every call
is recorded in the audit log.
