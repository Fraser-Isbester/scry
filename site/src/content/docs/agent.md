---
title: Agent
description: Ask about your clusters, and approve what it changes.
---

`ctrl-y` opens a panel beside the table. The agent in it sees the view you are on and the row under
your cursor, so "why is this one crashing?" is enough.

It works on the whole fleet. "Scale api to 4" means `api` on every cluster that has it, in one
approval. Say "on prod-use1" to narrow it. A cluster it cannot reach is named in the answer and left
out of the change.

## Model setup

There is nothing to set up if one of these is in your environment:

| Provider | Found from |
| --- | --- |
| Anthropic | `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN` or `ant auth login`, and `ANTHROPIC_BASE_URL` if set |
| OpenAI | `OPENAI_API_KEY`, and `OPENAI_BASE_URL` if set |
| Gemini | `GEMINI_API_KEY` or `GOOGLE_API_KEY` |
| Claude or Gemini on Vertex AI | `gcloud auth application-default login` or `GOOGLE_APPLICATION_CREDENTIALS`. The project comes from `ANTHROPIC_VERTEX_PROJECT_ID`, `GOOGLE_CLOUD_PROJECT`, `GCLOUD_PROJECT`, `CLOUDSDK_CORE_PROJECT` or gcloud, and the region from `CLOUD_ML_REGION`, `GOOGLE_CLOUD_LOCATION` or `VERTEX_LOCATION` |

With several, the panel asks which to use. scry then picks the newest everyday model your account can
call. `ANTHROPIC_MODEL`, `OPENAI_MODEL` and `GEMINI_MODEL` choose one instead, and so does `/model`.

To settle it, or to use another endpoint, write it down:

```yaml
scry:
  agent:
    provider: anthropic            # or openai, for any compatible API
    model: claude-opus-5-5
    apiKeyEnv: ANTHROPIC_API_KEY   # the variable's name, never the key
```

`provider` is the wire protocol and must be `anthropic` or `openai`. `apiKeyCommand` takes a command
that prints the key, in place of `apiKeyEnv`. `baseURL` points at another endpoint.

[Every agent setting](/labs/scry/config/#agent-settings) is in the reference.

## Limits

| Setting | Default | Bounds |
| --- | --- | --- |
| `maxSteps` | 16 | 64 at most |
| `maxTokens` | 32000 | Thinking counts as output |
| `contextBudget` | 60000 | 4000 at least |
| `requestTimeout` | `120s` | A duration above zero |
| `maxResultBytes` | 32768 | From 4096 to 1048576 |

A server under `mcpServers` has a `timeout` of `30s` unless you set one.

## Tools

The agent uses the [read and write tools](/labs/scry/mcp/#read-tools) that `scry mcp` serves. Reads
run without asking. Writes follow the approval mode below.

## Approval modes

`shift-tab` in the panel moves between three modes. scry always starts in `safety`.

| Mode | Asks you about |
| --- | --- |
| `safety` | Every change |
| `auto` | What you did not clearly ask for. A small model compares each change with your messages, and asks you when they do not match or it cannot tell |
| `danger` | Nothing, deletes and commands in pods included. Only filing a bug report still asks |

A job is asked about once. The agent works out every change first, tries each as a dry run, and shows
one list, by cluster. Your answer covers that list and no more. If a change fails, the later ones on
that cluster are not made.

`/trust <cluster>` stops the questions for one cluster until the conversation ends. Deletes,
commands in pods, and changes to RBAC, secrets, service accounts and cluster-wide objects still ask.

No mode gets past a [read-only context](/labs/scry/safety/), an unhealthy cluster or `writes: false`.

## Commands

| Command | Does |
| --- | --- |
| `/new` | Start a new conversation |
| `/use [provider]` | Change provider |
| `/model [id]` | Change model |
| `/mode [safety\|auto\|danger]` | Show or change the mode |
| `/auto [on\|off]` | Switch between `auto` and `safety` |
| `/trust <ctx>`, `/untrust <ctx\|all>` | Stop asking for a cluster, or ask again |
| `/perms` | What the agent may change, and what your access allows |
| `/prom <query>` | Run a PromQL query and summarise it |
| `/watches` | List what it is watching |
| `/report-bug [note]` | Draft a redacted bug report. It is filed as a public GitHub issue once you approve its text |
| `/help` | List these |

Most also work outside the panel, as `:agent model` and so on.

## Keys

| Key | Does |
| --- | --- |
| `enter` | Send. `ctrl-j` or `alt-enter` starts a new line |
| `esc` | Back to the table. The agent keeps working |
| `ctrl-x` | Show, focus or hide the panel |
| `ctrl-n` | Stop the reply |
| `ctrl-t` | Show or hide the details of each step |
| `ctrl-o` | Change the width |
| `ctrl-l` | New conversation, in a tab of its own |
| `ctrl-p`, `ctrl-]` | Previous and next tab. `alt-1` to `alt-9` jump to one |
| `pgup`, `pgdn`, `ctrl-e` | Scroll, and return to the end |

`:agents` lists the conversations.

## Watches

Ask for it: "tell me when the rollout is ready", "watch for OOM kills in shop". It can wait for an
event, a condition, a number of restarts or a PromQL threshold, then tell you or look into it.
`:watches` lists them, and `ctrl-d` cancels one. A change it proposes on its own still asks you in
`auto`, except on a cluster you trusted.

## Privacy and audit log

What the agent reads goes to the model's endpoint, which the panel names the first time you open it.
Secret values are masked first, unless you set `revealSecrets: true`. In `auto`, the small model gets
your messages and the proposed changes, and nothing else.

Every tool call is written to `agent-audit.log`, beside scry's own log, with who approved it and why.
Results are not.

## MCP servers

It can use other MCP servers, started as commands. Their tools ask before they run (`confirm: always`,
the default), unless `confirm: writes` limits that to the ones that change something. `env` sets
variables for a server, `passEnv` passes yours through, and `disabled: true` turns one off. To serve
scry's own tools to another client, see [MCP server](/labs/scry/mcp/).

```yaml
scry:
  agent:
    provider: anthropic
    model: claude-opus-5-5
    mcpServers:
      - name: runbooks
        command: runbooks-mcp
        args: [--stdio]
        passEnv: [RUNBOOKS_TOKEN]
```
