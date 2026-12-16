# Model Picker Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Default to the best everyday model the user's credentials can call, and let `/model` list and force models.

**Architecture:** `discover` lists, ranks and walks models. `provider` supplies the key and a one-request access check, injected so `discover` does not import it. A `discover.Catalog` held by the app caches and deduplicates lookups. The view gains a picker.

**Tech Stack:** Go standard library, testify, tview. No new dependency.

**Spec:** `docs/superpowers/specs/2026-12-15-model-picker-design.md`

## Global Constraints

- New Go files start with the two-line header used in `discover.go`.
- Conventional commits, no attribution lines.
- Keys and tokens never reach an error, a log or the screen.
- Network calls never run on the UI goroutine; `discover.Find` makes none.
- A model the user set is never replaced.
- At most three access checks per lookup, without retries.
- The existing `TestPickGemini` cases keep their inputs and expected values.

## Review Focus

1. A model set in `config.yaml`, then bare `/model`: that endpoint's models are listed too (Task 4).
2. A custom endpoint whose ids fit no family (`llama-3`): listed unranked, never an empty picker (Tasks 3, 4).
3. One provider hanging: the others' models still show (Task 4).
4. An account without credits: one check, the provider's message, no walk (Task 3).
5. Picker closed with Esc during a conversation: the conversation goes on (Task 4).

---

### Task 1: Rank models

**Files:** Create `internal/agent/discover/rank.go`, `rank_test.go`. Modify `discover.go`, `discover_test.go`: remove `pickModel`, `pickGemini`, the exclusion lists and version helpers; `TestPickGemini` calls `Rank` and takes the first id.

**Interfaces:** Produces `type Model struct { ID, Line string }` (`Line` is Anthropic's, else blank) and `func Rank(mm []Model) []string`, best first, ids of no known shape dropped.

- [ ] **Step 1: Failing tests.** `TestRank` asserts the first id, except where an order is given:

| Case | Input | Want |
|---|---|---|
| anthropic | the list below, with lines | `claude-opus-5-5` |
| openai | the list below | `gpt-6.2-sol` |
| gemini 4 | `gemini-3.1-pro-preview gemini-3.8-flash gemini-4-carbon gemini-4-hydrogen gemini-4-neon gemini-4-carbon-cyber-permissive` | `gemini-4-neon` |
| top tier ships first | `claude-fable-6 claude-opus-5-5` | `claude-opus-5-5`, then `claude-fable-6` |
| light tier ships first | `claude-haiku-6 claude-opus-5-5` | `claude-opus-5-5` |
| unknown tier, new major | `gemini-5-krypton gemini-4-neon` | `gemini-5-krypton` |
| unknown tier, same major | `gemini-4-krypton gemini-4-neon` | `gemini-4-neon` |
| only top | `gpt-6.3-astra` | `gpt-6.3-astra` |
| dated only | `claude-opus-4-5@20251101` | itself |
| no shape | `llama-3 gpt-image-2 gpt-audio-1.5 gpt-5.3-codex gpt-6.2-sol-healthcare gpt-5-search-api` | empty |

Anthropic: `claude-fable-5-2 claude-haiku-5-5 claude-sonnet-5-5 claude-opus-5-5 claude-fable-5-1 claude-opus-5 claude-sonnet-5 claude-fable-5 claude-opus-4-8 claude-opus-4-7 claude-sonnet-4-6 claude-opus-4-6 claude-opus-4-5-20251101 claude-haiku-4-5-20251001`.
OpenAI: `gpt-4.1 gpt-4o gpt-5.5 gpt-5.5-2026-04-23 gpt-5.5-pro gpt-5.6-sol gpt-6-astra gpt-6-luna gpt-6-sol gpt-6.1-sol gpt-6.1-terra gpt-6.2-astra gpt-6.2-sol gpt-6.2-sol-healthcare gpt-6.3-astra gpt-image-2.6-flare gpt-realtime-2.1 gpt-audio-1.5`.

- [ ] **Step 2:** `go test ./internal/agent/discover -run 'TestRank|TestPickGemini'` fails: `Rank` undefined.
- [ ] **Step 3: Implement `Rank`.** Match whole ids, one pattern per family. Claude is `claude-<tier>-<major>[-<minor>]`, the minor having at most two digits; GPT and Gemini are `<family>-<major>[.<minor>][-<tier>]`. Each allows `-preview`, and a date as `-YYYYMMDD`, `@YYYYMMDD` or `-YYYY-MM-DD`. `flash-lite` is one tier; `codex` is not a tier. Sort by the spec's ranking table and rules, the id breaking the last ties.
- [ ] **Step 4:** The same command passes.
- [ ] **Step 5:** Commit `feat(agent): rank models by tier and generation`.

### Task 2: List models and check access

**Files:** Create `internal/agent/discover/list.go`, `list_test.go`, `internal/agent/provider/check.go`, `check_test.go`. Modify `provider/provider.go` and `provider/retry.go` (a retry limit on `base`, default `maxRetries`), `discover/discover.go` (listing moves out; `Env.Token` is replaced).

**Interfaces:** Consumes `Model`. Produces
- `func (e *Env) List(ctx context.Context, c *Candidate) ([]Model, error)`
- `Env.Key func(ctx context.Context, cfg *config.Agent) (string, error)`
- `Env.Check func(ctx context.Context, cfg *config.Agent) error`
- `func provider.Key(ctx context.Context, cfg *config.Agent) (string, error)`, from `keySource`
- `func provider.Check(ctx context.Context, cfg *config.Agent) error`

- [ ] **Step 1: Failing list tests** against `httptest`: Anthropic sends `limit=1000` and `anthropic-version`, follows `last_id` while `has_more`, and keeps `line`; an `authScheme: Bearer` config sends `Authorization`; Vertex follows `nextPageToken`, sends `X-Goog-User-Project`, and reads `publishers/google` or `publishers/anthropic` by provider; an empty list is `ErrNoModel`; a 401 error holds the provider's message and not the key.
- [ ] **Step 2: Failing check tests:** a 200 stream returns nil; a 429 returns an `*agent.ProviderError` after exactly one request; the body has the model, a limit of 16 tokens and one tool; a Vertex Gemini request goes to `/endpoints/openapi/chat/completions` with the `google/` prefix.
- [ ] **Step 3:** Both packages' tests fail to compile.
- [ ] **Step 4: Implement.** Choose the API by `Config.Provider` and `Config.Vertex`, not by candidate id, so a `config.yaml` endpoint works. `Check` validates a copy of the config, calls `Stream`, reads one event and closes.
- [ ] **Step 5:** `go test ./internal/agent/...` passes.
- [ ] **Step 6:** Commit `feat(agent): list models and check access`.

### Task 3: Pick and remember

**Files:** Create `internal/agent/discover/catalog.go`, `catalog_test.go`. Modify `discover.go`: remove `Resolve` and `DefaultClaudeModel`; Claude's model is blank unless `ANTHROPIC_MODEL` is set.

**Interfaces:** Consumes `Rank`, `List`, `Env.Check`. Produces
- `type Choice struct { Model string; Refused []string }`
- `type Listing struct { Models []string; Default string }`; `Default` is blank until `Pick` has checked one
- `func NewCatalog(e *Env) *Catalog`
- `func (c *Catalog) Models(ctx context.Context, cand *Candidate, retry bool) (Listing, error)`
- `func (c *Catalog) Pick(ctx context.Context, cand *Candidate, retry bool) (Choice, error)`

- [ ] **Step 1: Failing tests,** with a fake `Check`:
  - a set model is returned without any request;
  - 404 on the first gives the second, with the first in `Refused`;
  - a 403 naming the model steps down; a 403 with "Agent Platform API has not been used in project p before or it is disabled" stops after one check;
  - 429 `insufficient_quota`, "You have no credits remaining.", stops after one check, and the error holds that text;
  - three 404s stop, and the error names all three;
  - ten concurrent `Pick` calls make one list request; a later call makes none;
  - a failure is not retried within 30 s unless `retry` is true;
  - `Models` returns ids of no known shape, sorted, when nothing ranks.
- [ ] **Step 2:** `go test ./internal/agent/discover` fails to compile.
- [ ] **Step 3: Implement.** Key entries by candidate id, base URL, and Vertex project and region. A caller's cancelled context must not fail the shared lookup: run it under its own 30 s timeout. The clock is a field, for the tests.
- [ ] **Step 4:** `go test -race ./internal/agent/discover` passes.
- [ ] **Step 5:** Commit `feat(agent): pick the best model the credentials can call`.

### Task 4: The picker

**Files:** Create `internal/view/agent_models.go`, `agent_models_test.go`. Modify `agent_wire.go`, `agent_zero_test.go`, `README.md` (model column, config example, command table).

**Interfaces:** Consumes `Catalog`. Produces `func (a *App) agentPickModel()`. The app holds one `*discover.Catalog`, with `provider.Key` and `provider.Check` in its `Env`. `agentResolve` becomes `func(ctx context.Context, c *discover.Candidate) (discover.Choice, error)`; `agentModels func(ctx context.Context, c *discover.Candidate) (discover.Listing, error)` joins it as a test hook.

- [ ] **Step 1: Failing tests:**
  - `/model` and `:agent model` without an id open a dialog listing every candidate's models as `<label> · <id>`, with ` (default)` on a checked default;
  - a candidate that fails shows `<label> · unavailable: <reason>`, and choosing it starts nothing;
  - a candidate still pending after 5 s shows `unavailable: no answer yet`, and the others are listed;
  - a `config.yaml` endpoint is listed under its host, once, even if `Find` returns the same endpoint;
  - choosing starts a conversation with that provider's config and that id;
  - Esc keeps the current conversation and the focus;
  - `/model some-id` starts with `some-id` and makes no lookup;
  - a pick with `Refused: [a]` flashes `agent: <label> · b (no access to a)`.
- [ ] **Step 2:** `go test ./internal/view -run 'Agent|ZeroConfig'` fails.
- [ ] **Step 3: Implement.** List candidates concurrently and post back through `agentOnUI`. Reuse `dialog.ShowSelection`. Usage strings read `model [id]`. Credentials without a set model show `best available` in `Candidate.Title`.
- [ ] **Step 4:** The same command passes.
- [ ] **Step 5:** Update the README, then run every command under "Before you push" in `AGENTS.md`, e2e included. All pass.
- [ ] **Step 6:** Commit `feat(agent): choose the model from a list with /model`.

### Task 5: Try it for real

- [ ] **Step 1:** Run the built binary here: Anthropic picks `claude-opus-5-5`; OpenAI shows the no-credits message; Vertex shows that its API is disabled.
- [ ] **Step 2:** On a project with Vertex access (the user's work machine), open the panel and `/model`. Expect `gemini-4-neon`. Record what a listed but refused model answers, add it as a Task 3 fixture, and adjust the step-down rule if it differs. Until then, report Vertex as unverified.
