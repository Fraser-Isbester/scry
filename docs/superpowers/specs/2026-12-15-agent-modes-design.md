# Agent approval modes

## Why

Today the agent asks for every change, or, in auto mode, for an arbitrary list
of kinds (deletes, RBAC, Secrets...). "Delete all the Prometheus deployments"
on six clusters is six dialogs, though the user already said what they want.

## Goals

- Three modes that are quick to change: safety, auto and skip permissions.
- One question per job, whatever its size.
- What the user clearly asked for is already approved, in auto mode.

Non-goals: saving a mode, rules per kind or namespace, undo.

Anti-goal: anything but the user's own words counting as the user's approval.

## Modes

| Mode | Who decides |
|------|-------------|
| safety (at startup) | the user, once per set of changes |
| auto | a gatekeeper model; what it does not allow goes to the user |
| skip permissions | nobody: everything is approved, external tools included |

`shift-tab` goes safety, auto, skip, safety. `/mode [name]` and `:agent mode
[name]` set one; without a name they say which is on. `/auto [on|off]` stays: off
is safety. A mode applies to every conversation of the run, hidden ones
included, so that none is left in skip out of sight. It ends with bosun.

In every mode these still block: `writes: false`, read-only contexts, contexts
that are not allowed, exec when disabled, unhealthy clusters, the change budget.
They are checked before the plan and again right before each change runs, as a
question may stay open for long.

`trust <cluster>` is the user's word for one cluster, in any mode. Its limits
stay: no deletes, exec, RBAC, Secrets or cluster-scoped objects. It only
applies if it covers every change of the set; otherwise the whole set is asked.
It also covers turns started by a watch: it is a standing approval, not a request.

## One pipeline

Every change, alone or not, goes: guard, dry run, drop if nothing changes,
decide, spend the budget, run the stored plan, audit. The decision is taken on a
set. A set is:

- the changes of one `apply_changes` call, a new tool that takes a list of
  `{tool, args}` for the existing write tools over any clusters (200 at most); or
- all the changes requested in one step of the model, external tools included.
  Reads of that step that come before the first change run before it, the others
  after the last one.

An approval is for the plans that were shown: it is not remembered.

**A change that cannot be planned** refuses the whole `apply_changes` set before
anyone is asked, naming every problem. The model fixes the set and the user
gets one question, not one per attempt. In a step of separate calls only that
call is refused, as today.

**Two changes to one object** cannot be planned together: the second would be
shown against a state that will be gone. `apply_changes` refuses the set. Separate
calls are asked about in turn, the second planned again after the first ran.

**A change that fails** stops the later changes to the same cluster; the other
clusters go on. A command that exits with an error has failed too, and its output
is kept. Nothing more is asked about a cluster where a change failed. Order
matters inside a cluster ("apply the new one, then delete the old one"), while clusters are independent. The dialog says so, and the result
tells for every change whether it was made, failed or was not run. A staged
rollout takes one set per stage.

`bosun mcp` does not list `apply_changes` and keeps its behaviour.

## The gatekeeper

It gets a fixed prompt, the user's messages and the changes, and no tools. It
answers `{"decision": "allow"|"ask", "reason": "..."}`.

- **Allow** when the user clearly asked for this, whatever its size, deletes
  included. **Ask** when the changes go beyond the request, or the request could
  mean something else.
- **Ask** also on: an error, 20 seconds without an answer, an answer that is not
  exactly the above, input that is too large to send whole, no user message.
- "Ask" opens the usual dialog, with the reason.

**The user's messages** are what was typed in the input, recorded apart from the
history: there, tool results have the user's role, and a watch that fires submits
a prompt with text from a cluster. The gatekeeper never allows the changes of a
turn started by a watch.
The assistant's text is not sent, so "yes, do it" alone asks.

**The changes** are untrusted: names, manifests and patches may hold text meant
for the gatekeeper. They are sent as JSON between markers with a random value per
request, and the prompt says they are data. Secret values are always masked, even
with `revealSecrets`. Summaries hold no values. For each new value that is
masked, bosun compares it with the user's messages and tells only whether they
hold it as a whole: if the user named a value and another one is about to be
written, the gatekeeper asks. This makes an injection harder, not impossible:
auto mode trusts a model's judgement, safety does not.

Its reason was written by a model that read untrusted text: it is cut, scrubbed
and labelled as the gatekeeper's.

### Which model

The light tiers of the newest generation, the smallest first: Haiku; Flash-Lite,
Flash, Hydrogen; nano, mini, Luna, Terra. The listing APIs give no prices, so
the order of the tier table stands for price. A newer generation comes before a
smaller tier of an older one. As for the main model, listing is not access: up to
three are tried.

None found, a listing that fails or an unknown family: the conversation's own
model. No light model is an answer and is remembered; a listing that fails is
tried again at a later decision, after the catalog's backoff. Same endpoint and credentials in every case. The lookup starts in the
background when auto mode is first used, runs once, and is waited for within the
gatekeeper's 20 seconds.

## What is shown

The dialog of a set lists all its changes by cluster, numbered in the order they
run, then the diff of each. Nothing is left out: the dialog scrolls, says which
lines are in view, and wraps long lines, so the end of a command cannot hide. A
set over several clusters offers no trust button.

The title names the mode, before the model so that a narrow panel does not cut
it. Skip is in the colour of errors.

## Audit

One record per change, plus the one of the `apply_changes` call. New fields:
`mode`, `decidedBy` (`user`, `trust`, `gatekeeper`, `skip`) and `gatekeeper` (its
model). `reason` holds the gatekeeper's reason, also when the user then decided.

## Verification

Fakes only: the fake clusters, a scripted provider, a local listing endpoint.
The injection tests prove what the gatekeeper is sent, not how a model reacts.

## What is shown is what changes

A change is planned, shown, decided on, then made, and the cluster does not wait
meanwhile. So:

- Delete names the UID of the object shown.
- Patch, label, annotate, restart and apply look at the object again right
  before the write. It must have the same UID and the same content, but for the
  status and the bookkeeping of the server. The write then names the version
  just looked at, so the server refuses it if the object changed since.
  The version of the dry run would not do: it changes with every update of the
  status, and a Deployment could not be patched during a rollout.
- What was shown as new is made with a create, which fails if somebody made it
  in the meantime; an apply would merge into it. The server takes a create and
  an apply for two owners of the fields, so the ownership is then rewritten as
  applied, as kubectl does. Otherwise the next apply would be in conflict with
  our own create.
- Scale does the same with the replica count shown.
- While the question is open, a plan keeps a digest of the object, its UID and the
  redacted text, not the object. Of raw values it keeps only the body to send.
  (The call itself, as the model wrote it, stays in the conversation.)
- The status is shown if the request changes it, as it can where that is not a
  subresource. If the object moves between the look and the dry run, the plan
  looks again, so that what a controller wrote is not taken for the request's.
- A refusal is a failure that says the object changed. It is not retried: the
  model plans again, and the new plan is decided on again.

Whether something changes is told from the real values, before redaction. Where
the redacted diff shows nothing of a change, it names the field.

The mode that decides is the strictest of all those that were on since the change
was asked for, the dry run included. Each change is in the audit log before the next one runs.
