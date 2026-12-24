# Contributing to scry

Contributions are welcome. Keep pull requests focused on a single concern and follow the conventions below.

## Development Setup

Requirements:

- Go 1.26.10+ (matching `go.mod`)
- `golangci-lint` v2 for formatting and linting
- `protoc`, `protoc-gen-go`, and `protoc-gen-go-grpc` if modifying `proto/scry/v1/*.proto` (run `./hack/gen-proto.sh`)

```shell
git clone https://github.com/Fraser-Isbester/scry.git
cd scry
make build
```

## Checks Before Opening a PR

```shell
go build ./...
go vet -tags e2e ./internal/e2e/...
golangci-lint fmt ./... && golangci-lint run --timeout 20m
go test -race -count=1 ./...
```

When changing views, fleet routing, or configuration loading, also run the end-to-end suite:

```shell
go test -tags e2e -count=1 -timeout 30m ./internal/e2e/...
```

## Website

The site and user documentation live in `site/`. `npm run cli` regenerates the command reference from the binary; the
plugin and skin pages are read from `plugins/` and `skins/` at build time.

```shell
go build -o execs/scry .
cd site && npm ci && npm run cli
npm run dev
```

Every picture of scry is a capture of it running. `make screenshots` retakes them; do not redraw or recolour them.

## Pull Request & Commit Conventions

Pull requests are squash-merged into `master`, and releases/changelogs are generated automatically from PR titles via `release-please`. Use Conventional Commits:

```text
<type>(<scope>): <imperative summary>
```

- `feat`: new user-facing capability (minor release)
- `fix`: bug fix (patch release)
- `perf`: performance improvement without behavior change (patch release)
- `refactor`, `test`, `docs`, `build`, `ci`, `chore`, `revert`: non-release changes

## Design Principles

- Fix failing tests at the root cause; do not skip or loosen assertions.
- Only update golden files under `testdata/` when the rendered output intentionally changes.
- Avoid adding third-party dependencies when the Go standard library suffices.
- Preserve existing Apache-2.0 license headers (`LICENSE`, `NOTICE`, `COPYING`).
