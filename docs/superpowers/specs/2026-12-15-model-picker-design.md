# Model picker

## Why

Models change constantly, and people and organisations have access to different
ones. A hardcoded or badly guessed default gives someone a model they cannot
call, or a worse and dearer one than they could have had. On master, Claude is
a constant, and the Gemini rule only knows `-pro` and `-flash`, so it discards
`gemini-4-neon` before ranking it.

## Goals

- The default is the best **everyday** model the credentials can really call.
- A new model generation is picked up without a bosun release.
- `/model` lists what is available; `/model <id>` forces any id.

Non-goals: prices (the listing APIs used do not return them), saving the choice
to disk, replacing a model the user set, choosing between providers for the user.

Anti-goal: silently running on a model other than the one the user named.

## Approaches

1. **List, rank, then check access (picked).** Works for new models and for
   lists that do not reflect access. Costs one tiny request per check.
2. List and rank only. No extra request, but Vertex lists a catalogue, not what
   a project may call, which is the likely cause of the original complaint.
3. A maintained table of models and prices. Precise, but stale by design: the
   same mistake as today's constant, only larger.

## Decision tree

1. A model set by `/model`, by `config.yaml` or by the provider's environment
   variable (`ANTHROPIC_MODEL`, `OPENAI_MODEL`, `GEMINI_MODEL`) is used as is.
   If it fails, the error is shown. It is never replaced.
2. Otherwise list the provider's models: every page, in the background.
3. Keep ids shaped like a chat model: family, version, at most one tier word,
   optionally `preview` or a snapshot date. This drops image, audio, codex,
   `-healthcare` and `-cyber-permissive` variants without a list of exclusions.
4. Rank (below).
5. Check access in that order, at most three models; the first that answers wins.

### Ranking

| Family | Everyday | Light | Top |
|--------|----------|-------|-----|
| Claude | opus, then sonnet | haiku | fable, mythos |
| Gemini | neon, pro | hydrogen, flash, flash-lite | carbon, argon |
| GPT    | no tier word, sol | terra, luna, mini, nano | astra, pro |

- Everyday and **unknown** tiers come first, by major version, then known before
  unknown, then full version, then stable over preview, then undated over dated.
- Light tiers follow, then top tiers, each ordered the same way. The dearest
  tier is therefore a default only when nothing else can be used, even if it is
  the first of a new generation to ship.
- Claude's tier comes from the `line` field when the API gives one, else the id.

This table is still a small hardcode. When it is stale, a new tier name in a new
major version is tried ahead of older models, which is right for a Neon and may
be wrong for a new top tier. The panel names the model in use, and `/model`
changes it.

Expected from the lists seen on 2026-12-15: `claude-opus-5-5`, `gpt-6.2-sol`
(not `gpt-6.3-astra`), `gemini-4-neon`.

### Access check

A minimal streamed request through the provider code a conversation uses, closed
at its first event, without retries. A separate token-counting endpoint could
pass where generation fails.

- **Try the next model:** 404, or a 403 whose message names the model.
- **Stop and show the provider's message:** everything else, including 401, no
  credits (429), an API that is disabled (403) and network errors.

If all three are refused, say which were tried and point to `/model`.

## Behaviour

- `discover.Find` stays free of network calls. Listing and checking start when
  the panel or the picker first needs them, off the UI goroutine.
- One lookup in flight per provider. A success is remembered until bosun exits;
  a failure is retried after a backoff. `/use` and `/model` retry at once.
- With several credentials bosun still asks which to use, as today.
- `/model` and `:agent model` without an id open a picker over all credentials
  found, best first per provider, the default marked. Listing alone does not
  prove access, so only checked models are shown as such. A provider that fails
  is listed as unavailable with its reason, and does not hold up the others.
- Models of a kind bosun does not know are listed last, and never tried unasked.
- Picking a model starts a new conversation, as `/model <id>` does today. It
  changes the endpoint and the model only: the rest of config.yaml's agent
  section, such as `writes: false`, still holds.
- A choice wins over a lookup that ends after it. The picker never covers an
  open approval.
- The panel says which model was picked, and which better-ranked ones were
  refused.
- Keys and tokens never reach a message, a log or the picker.

## Verification

- Table tests over the lists captured from Anthropic and OpenAI and over the
  documented Gemini ids. The existing `TestPickGemini` cases pass unchanged.
- Failure fixtures from real answers: OpenAI `model_not_found` and
  `credit_balance_exhausted`, Google's disabled API.
- **Not verified yet:** what Vertex answers for a model that is listed but not
  allowed, and whether it lists Claude models. The API is disabled in the
  project available during design. An unrecognised answer is a visible error,
  never a silent step down. This needs one run on a project with access.

The README's model table changes with this; `DefaultClaudeModel` goes away. If
Vertex turns out not to list Claude, that provider asks for a model by name.
