# Review instructions

scry is a terminal UI for operating fleets of Kubernetes clusters, with a
built-in agent. `AGENTS.md` at the root holds the full working rules; what
follows is what to check in review.

## Report these, always

- **Title.** The PR title must be a conventional commit
  (`<type>(<scope>)!: <summary>`), because it becomes the squash commit that
  the version and changelog are read from. Flag a type that does not match the
  diff: a user-visible fix titled `chore` ships no release; a `feat` that only
  moves code ships a false one. Flag a breaking change with no `!`.
- **Credentials.** Anything that uses, stores, logs or displays a credential
  found in a cluster object (Istio remote secrets included), an agent API key,
  or a cloud token. Only an API server URL may be read from such an object.
- **Wrong cluster.** A fallback to another cluster when one cannot be resolved;
  one cluster's data shown as another's; a partial or empty read of a cache
  that is still syncing reported as the cluster's whole state.
- **Unguarded writes.** A mutation that can run on a read-only context, or on a
  row that stands for a group of clusters.
- **New RBAC needs.** Any use of `pods/proxy` or `services/proxy`.
- **Tests weakened.** A test skipped, deleted or loosened, or a golden changed,
  without the PR saying the behaviour was meant to change.
- **Licensing.** `LICENSE` or a copyright header removed or altered.
- Hand edits to `CHANGELOG.md` or `.release-please-manifest.json`.

## How to review

- **Never nit.** Do not leave minor, cosmetic, or stylistic comments, naming
  preferences, formatting suggestions, or missing-comment remarks.
- **Only comment on security or major architecture issues** (and the
  non-negotiable rules above). If there are none, approve or stay silent.
- Focus on keeping the codebase **consistent and aligned** with its package
  boundaries (`client -> watch -> dao -> model -> render -> view/ui`, plus
  `fleet` and `agent`) and single sources of truth.
- Report what would be wrong for a user or would break a rule above. Give the
  input or sequence that triggers it.
- One finding per root cause. If a fix leaves a narrower case of the same
  cause, say what would close the class, not the next case.
- Concurrency findings need an interleaving that the code allows. Name the two
  steps and what runs between them.
- Config keys and cluster-side identifiers use Scry naming (`scry:`,
  `scry.io/*`, `scry-agent`).
- Do not name or link the project this one grew out of; it is "the base
  project".
