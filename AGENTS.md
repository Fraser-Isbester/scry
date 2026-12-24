# Working in this repository

scry is a terminal UI for operating fleets of Kubernetes clusters, with a
built-in agent. Go, single binary. Module: `github.com/fraser-isbester/scry`.

## Pull requests and commits

Pull requests are squash-merged: **the PR title becomes the commit on master**,
and the next version and the changelog are read off those commits. CI rejects a
title that is not a conventional commit.

```
<type>(<scope>)!: <summary>
```

| Type | Use for | Release |
|------|---------|---------|
| `feat` | something a user can now do | minor |
| `fix` | something that was wrong for a user | patch |
| `perf` | faster, same behaviour | patch |
| `refactor`, `test`, `docs`, `build`, `ci`, `chore`, `revert` | everything else | none |

- `!` after the type or scope marks a breaking change. Say what breaks in the body.
- The scope is optional: a package or view, lower case (`fix(flow): …`).
- The summary is what changed for the reader of a changelog, in the imperative,
  with no trailing period. Not what you did to the code.
- Pick the type by what a user would notice. A refactor that fixes a bug is a `fix`.
- Keep PRs small and about one thing. Describe what changed and why in a few
  lines; say what you ran and what you did not.
- No attribution lines for tools or assistants in commits, PR bodies or code.
- The README credits the project this one was forked from by name and link.
  Everywhere else, in commits, PRs and docs, refer to it as "the base project".

## Releases

Nobody tags by hand. release-please keeps one pull request open with the next
version and its changelog; merging it tags the commit, and CI publishes the
binaries and the Homebrew formula to the tap. Do not edit `CHANGELOG.md` or
`.release-please-manifest.json` yourself.

A PR that touches `.goreleaser.yml`, `hack/brew-formula.sh` or the release
workflow runs the release build as a dry run. Wait for it.

## Before you push

```bash
go build ./...
go vet -tags e2e ./internal/e2e/...
golangci-lint fmt ./... && golangci-lint run --timeout 20m
golangci-lint run --timeout 20m --build-tags e2e
go test -race -count=1 ./...
go test -tags e2e -count=1 -timeout 30m ./internal/e2e/...   # ~8 min; run it when views, the fleet or config change
```

- A failing test is fixed at its cause. Never skip, delete or loosen one to get
  green, and "flaky" is not a diagnosis.
- Goldens under `testdata/` change only when the output was meant to change.
  Say so in the PR.
- Add no dependency without a reason the standard library cannot meet.

## Rules that are not negotiable

- **Credentials in cluster objects are never used, stored, logged or shown.**
  This includes Istio remote secrets. Only an API server URL may be read from
  one, to match it to a context of the user's own kubeconfig.
- **Fail visibly.** A cluster that cannot be resolved or is unhealthy is named
  and refused. Never fall back to another cluster, and never show one cluster's
  data as another's. An empty listing from a cache that is still filling is not
  "this cluster has none".
- **Writes are gated per context.** A read-only context writes nothing, and a
  row that stands for a group of clusters never reaches a mutation.
- **No `pods/proxy`, and `services/proxy` only for metrics sources.** A source
  the user configures as a `service`, or finds with `discover`, is read through
  it with `get`. No other feature may use it, and none may need it.
- **Agent keys** come from the environment, `apiKeyEnv` or `apiKeyCommand` only.
  They are never logged, audited, displayed or passed to child MCP servers.
  Cloud tokens (ADC) never reach a log or an error message. A tool result never
  approves an action.
- **Licensing.** `LICENSE` and the copyright headers stay as they are.
  New files carry the same header.

## Engineering approach

- **Think holistically before patching.** Model the underlying system—state
  machines, single sources of truth, capability tables, and provable
  transitions—instead of bolting on point solutions or one-off flags. Only ship
  a narrow workaround when explicitly agreed as a short-term stopgap.
- **Verify against the current code first.** Before planning or implementing an
  issue, check the live codebase and recent commits to confirm it is not already
  fixed, partially done, or superseded.
- **Carry end-to-end requests to completion.** When asked to ship or clean up,
  execute through verification, PRs, and merge without pausing for routine
  confirmations.

## Shape of the code

- `internal/client` talks to clusters; `internal/watch` owns informers and
  caches; `internal/dao` reads resources; `internal/model` turns them into
  tables; `internal/render` formats rows; `internal/view` and `internal/ui`
  draw. `internal/fleet` holds the sessions of a multi-cluster run;
  `internal/agent` is the built-in agent. Dependencies point down that list,
  not up.
- Define the interface where it is used, keep it small, and put a new concern
  in its own file with its own test rather than widening an existing type.
- Comments say why, or what would surprise. They do not narrate the code.
- Config keys and cluster-side identifiers use Scry naming everywhere: the
  `scry:` root key, `scry.io/*` annotations, and the `scry-agent` field
  manager. `LICENSE`, `NOTICE`, and copyright headers stay intact.
