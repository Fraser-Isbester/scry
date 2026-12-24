# Built-in Agent & MCP Server

## Agent

scry can open a chat panel beside your views, where a language model answers questions about the clusters you are looking at, and, when you allow it, changes them.
Press `ctrl-x`. No configuration is needed: the first time the panel opens, scry looks for model credentials where you already keep them.

| Provider               | Found from                                                                                 | Model                      |
|------------------------|--------------------------------------------------------------------------------------------|----------------------------|
| Anthropic              | `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, or an `ant auth login` | the best available, or `ANTHROPIC_MODEL` |
| Claude on Vertex AI    | Google application default credentials (`gcloud auth application-default login`), with a project from `GOOGLE_CLOUD_PROJECT`, the credentials or the active gcloud configuration. `CLOUD_ML_REGION` sets the region (`global` by default). | as for Anthropic |
| Gemini on Vertex AI    | the same credentials                                                                       | the best available, or `GEMINI_MODEL` |
| OpenAI                 | `OPENAI_API_KEY` (and `OPENAI_BASE_URL`)                                                   | the best available, or `OPENAI_MODEL` |
| Gemini                 | `GEMINI_API_KEY` or `GOOGLE_API_KEY`                                                        | the best available, or `GEMINI_MODEL` |

With one set of credentials the panel starts at once; with several, it asks which to use; with none, it says how to set one up. The choice holds until scry exits; `:agent use` picks again. Keys are read where they are, never copied.

#### Which model is used

A model you set, with `/model <id>`, in `config.yaml` or in the variables above, is used as it is. If it fails, the panel says so: it is never replaced by another.

Otherwise scry asks the provider which models it has, and takes the first one that answers:

1. Everyday models first: Claude Opus, then Sonnet; Gemini Neon, then Pro; GPT Sol. The newest generation wins, and a kind of model scry does not know yet counts as an everyday one.
2. Then the light ones (Haiku, Hydrogen, Flash, Terra, Luna, mini).
3. The dearest ones (Fable, Mythos, Carbon, Argon, Astra) only when there is nothing else. Choose them with `/model`.

Being listed does not mean you have access, so scry sends the model a request of a few tokens before it settles on it, and tries at most three. A problem with the account, such as a bad key or no credits left, is shown instead of trying others. The result is kept until scry exits.

To fix the choice, or to use another endpoint, add `scry.agent` to your `config.yaml`:

```yaml
# $XDG_CONFIG_HOME/scry/config.yaml
scry:
  agent:
    provider: anthropic          # anthropic (Messages API) or openai (Chat Completions API)
    model: claude-opus-5-5
    apiKeyEnv: ANTHROPIC_API_KEY # the name of the variable holding the key, never the key
    # apiKeyCommand: pass show anthropic   # or a command that prints it, run without a shell, again every 5 minutes
    # authScheme: Bearer         # prefix of the key in the auth header
    # baseURL: https://llm.internal.example.com/v1   # any compatible endpoint
    # vertex:                    # Vertex AI, signed with the application default credentials: no key
    #   project: my-project
    #   region: global
    # writes: false              # true by default; false makes the agent read-only
```

With `vertex`, `provider: anthropic` runs Claude and `provider: openai` runs Gemini (give a Gemini model id). The key is never stored in the file. A bad `agent` section does not stop scry: the panel opens and says what is wrong.

### Using the panel

| Key        | Action                                                                              |
|------------|-------------------------------------------------------------------------------------|
| `ctrl-x`   | Show the panel and focus it. Pressed again: focus it if it is shown, hide it if it has the focus. The conversation is kept. |
| `esc`      | Give the keyboard back to the views. A running turn goes on, and the panel stays in sight. |
| `ctrl-n`   | Stop the turn that is running. Shown in the hints and the status line only while one runs. |
| `enter`    | Send. `ctrl-j`, `alt-enter` or `shift-enter` add a new line; a pasted text keeps its lines. |
| `up`/`down`| Move in the text, then browse what you sent before.                                  |
| `tab`      | Take what is shown dimmed after the cursor: the rest of a `/command`, or of a cluster, alias, fleet, namespace or resource name. `right` at the end does the same. |
| `pgup`/`pgdn` | Scroll. `ctrl-e` jumps to the end and follows the answer again.                   |
| `ctrl-t`   | Expand or collapse the details of the tool calls.                                    |
| `ctrl-o`   | Change the width of the panel: narrow, wide, full.                                   |
| `ctrl-l`   | Start a new conversation.                                                            |
| `shift-tab`| Go to the next [approval mode](#approval-modes): safety, auto, danger.                 |
| `ctrl-c`   | Quits scry, as everywhere.                                                            |

While the panel has the keyboard, everything you type is text for the agent, `?`, `:`, `/`, `-` and `[` included. Press `esc` to go back to the views while the agent keeps working; a change that needs your approval takes the keyboard in a dialog wherever it is.
The panel takes 35% of the screen (at least 44 columns), 50% when wide. On a small terminal, where the views would be left with fewer than 60 columns, it covers them instead.

The agent sees the view you are on, and the row under the cursor, so "why is this one crashing?" works. Every cluster of a [fleet](#multi-cluster) is shown with the alias and color you gave it.

The agent thinks in fleets, not clusters. An object is its kind, namespace and name, so `api` in `prod` on five clusters is one deployment in five places: "scale api to 4" scales it wherever it is, in one approval, and "why is api slow?" reads all five. It asks only when the name is ambiguous, such as `api` in two namespaces, or when you narrow it yourself ("on prod-use1", "this one"). A cluster it cannot reach is named in the answer and left out of a change, never taken for one without the object.

### Commands

| Command                   | Action                                                                  |
|---------------------------|-------------------------------------------------------------------------|
| `:agent`                  | Show the panel and focus it.                                            |
| `:agent new`              | Drop the conversation and start another.                                |
| `:agent use [provider]`   | Switch credentials for the active conversation (`anthropic`, `vertex-claude`, `vertex-gemini`, `openai` or `gemini`; without one, a list of those found), keeping its history, transcript, trusted clusters, budget and approval mode. Other sessions and watches carry on untouched, and the choice becomes the default for new sessions. `/use` in the panel does the same. |
| `:agent model [id]`       | Switch the model of the active conversation without losing its history, transcript, trusted clusters, budget or approval mode (during a reply, the switch applies from the next message). Without an id, a list of the models of every provider found. Other sessions and watches carry on untouched, and the chosen model becomes the default for new sessions. `/model` in the panel does the same. |
| `:agent mode [name]`      | Set the [approval mode](#approval-modes): `safety`, `auto` or `danger` (`skip` still works). Without a name, say which is on. `/mode` in the panel does the same. |
| `:agent auto [on\|off]`   | Shorthand for the modes `auto` and `safety`.                            |
| `:agent trust <cluster>`  | Stop asking before writes to one cluster, until the conversation ends. It does not cover deletes, exec, or changes to RBAC, Secrets, ServiceAccounts or objects outside a namespace. It is your standing approval, whoever asks: it also covers the turns that a watch starts. |
| `:agent untrust <cluster>`| Ask again. `untrust all` does it for every cluster.                     |

`<cluster>` is a context name or the alias you gave it in the fleet. An alias named `agent` is shadowed by the command; `agents` still works.

To put the panel on a key of your own, for instance if `ctrl-x` is already one of your hotkeys, add one to `hotkeys.yaml`:

```yaml
hotKeys:
  shift-a:
    shortCut: Shift-A
    description: Agent
    command: agent
```

### Approval modes

`shift-tab` goes from one to the next, and the panel names the one that is on, on the line above the input. Auto and danger are also named in the header, next to the agent's state, so they stay in sight with the panel hidden. scry always starts in safety mode; a change of mode holds for every conversation until it exits.

| Mode               | What asks                                                                                     |
|--------------------|-----------------------------------------------------------------------------------------------|
| `safety`           | Every change.                                                                                 |
| `auto`             | What you did not clearly ask for. A small model, the gatekeeper, compares the changes with your messages: what you asked for runs, whatever its size and deletes included; if the changes go further, or the request was ambiguous, you are asked, with the reason. If it fails or does not answer in 20 seconds, you are asked too. |
| `danger`           | Nothing, deletes, exec, RBAC and the tools of other MCP servers included, except filing a bug report: the issue is public, so you always approve its text. It was called `skip`. |

A job is asked about once, however many changes and clusters it takes: the agent finds everything first, every change is checked with a dry run, and one dialog lists them all by cluster. Your answer covers exactly that list. If a change fails, or a command exits with an error, the later ones on the same cluster are not made; other clusters go on.

No mode lifts the limits: read-only clusters, `writes: false`, clusters that are not healthy and the budget of changes still refuse. A turn that a watch started never counts as your request, so in auto mode its changes ask, except on a cluster you [trust](#commands).

### What is sent, and what asks first

* What the agent reads, from your clusters or your questions, is sent to the endpoint of your configuration. The panel says which one the first time you open it. Secret values are masked before they leave your machine unless you set `revealSecrets: true`.
* In auto mode, the gatekeeper is sent the messages you typed in the conversation and the changes about to run, Secret values masked, and nothing else. Of a new value that is masked it is told only whether you typed it. It is at the same endpoint, with the same credentials: the cheapest light model they can call (Haiku, Flash, Luna...), or the model of the conversation if there is none.
* The dialog shows what will change, on which cluster, and defaults to Deny. `Esc` denies.
* Every tool call, allowed or refused, is written to an audit log, with the mode, who decided (you, your trust in the cluster, the gatekeeper or danger mode) and why (by default `agent-audit.log` next to the scry log, `auditLog` changes it). Neither results nor the arguments of a command are stored in it.
* In a read-only cluster, or with `writes: false`, the agent cannot write at all.

### `scry mcp`: the same tools for another client

`scry mcp` serves the clusters of a [fleet](#multi-cluster) as [MCP](https://modelcontextprotocol.io) tools over standard input and output, for any MCP client to start and use. It takes the cluster flags of scry (`--kubeconfig`, `--context`, `--contexts`, `--fleet`, ...). A read that names no cluster reads every cluster of the fleet and says what each answered; a change names the cluster it is made to. Results are capped and secrets are masked.

It only reads, unless you say which clusters it may change:

| Flag                          | Effect                                                                                                      |
|-------------------------------|-------------------------------------------------------------------------------------------------------------|
| `--allow-writes ctx1,ctx2`    | List the tools that change a cluster, for these contexts alone. Names only, no patterns, and each must be one of the clusters served. A read-only context stays read-only. |
| `--allow-exec`                | Also list `exec`, for the same contexts. Needs `--allow-writes`.                                             |
| `--max-writes N`              | The most changes one run may make (default 25, `0` for no limit).                                            |
| `--audit-log FILE`            | Where every call is recorded (default `agent-audit.log` next to the scry log).                                |

No dialog asks you there: the contexts of `--allow-writes` are your approval, so name only the ones you mean, and let the client confirm the calls it makes. A client's configuration looks like this, whatever its exact file is called:

```json
{
  "mcpServers": {
    "scry": {
      "command": "scry",
      "args": ["mcp", "--fleet", "prod", "--allow-writes", "prod-staging"]
    }
  }
}
```
