---
title: Built-in Agent
description: Use the context-aware operator agent, configure providers, manage approval modes, and run background watches.
---

Press `Ctrl-Y` from any view to open the built-in operator agent panel beside your resource table.

![scry built-in operator agent panel](/labs/scry/screenshots/agent.svg)

## Provider setup

`scry` supports zero-config discovery (environment variables or Google Cloud ADC for Vertex AI) as well as explicit configuration in `config.yaml` under `scry.agent`:

```yaml
scry:
  agent:
    provider: anthropic # or openai
    model: claude-sonnet-4-20250514
    apiKeyEnv: ANTHROPIC_API_KEY
```

Supported providers include Anthropic, OpenAI, Google Vertex AI (Gemini & Claude), Gemini API, and any OpenAI-compatible local endpoint (`baseURL: http://localhost:11434/v1`).

## Approval modes

The agent operates over the same kubeconfig, RBAC, and read-only boundaries as your TUI session:

- **`safety` (default)** — Read-only tools run automatically; every write requires your approval.
- **`auto`** — A small gatekeeper model compares each write with what you typed. What you clearly asked for runs; you are asked about the rest.
- **`danger`** — Approves every write in writable (`[RW]`) contexts (read-only contexts still block all writes).

Filing a bug report asks in every mode, `danger` included, because the GitHub issue is public.

Tool outputs can never self-approve a mutation.

## Slash commands & multi-tab sessions

- Use `/model` to switch models, `/mode` to change approval mode, `/clear` to start fresh, and `/report-bug` to draft a structured bug report, which is filed as a public GitHub issue once you approve its text.
- Open multiple agent tabs; each tab persists its transcript to disk (`internal/sessionlog`) and can run background resource watches that notify you when conditions fire.
- Agent API keys come only from `apiKeyEnv` or `apiKeyCommand` and are never logged, displayed, or passed to child MCP servers.
