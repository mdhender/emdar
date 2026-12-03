# Project Workflow

Guidance for agents when working in this repository.

## Priorities

Fix bugs before adding features.
When proposing what to work on next, first check for open bugs (`gh issue list --label bug --state open`).
If any are open, propose working on them instead of new features or documentation.
An explicit request from the user takes precedence; do the requested work.

## Build and test

Prefer `go run` to `go build`:

```sh
go run ./cmd/foobar <command> ...
```

Put all scratch artifacts, including game data you generate while testing, under `tmp/`.
Never write build artifacts or output files to the repository root.
`tmp/` is git-ignored, and `go.mod` has an `ignore` directive that keeps `./...` out of it.
Git does not track `tmp/`, so create it (`mkdir -p tmp`) before the first run in a fresh clone.

The checks, from the repository root:

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

Before committing, all of them must pass if the commit changes Go code, `go.mod`, or `go.sum`.
Documentation-only changes need no checks.

## Verification

Tests are the first line: every change to Go code comes with tests, and `go test ./...` passes.

Report what you ran and what you saw.
If a check was skipped or failed, say so.

## Versioning

- Semantic versioning.
  The current version lives in `version.go` as a `semver.Version` literal (`Major`, `Minor`, `Patch`, `PreRelease`), from `github.com/maloquacious/semver`.
- **Every commit that changes Go code (including `go.mod` and `go.sum`) must bump the version in `version.go`.**
  Documentation-only commits are encouraged to bump it but are not required to.
- Choose the bump by the change: patch for fixes, minor for new features, major for any breaking change.
- Releases carry no pre-release label; don't add one unless the user asks.

### Tags

- Don't create Git tags unless the user asks.

## Git workflow

Note: the upstream repo will not be built until we leave alpha.

- **Commit directly to `main`.**
  No feature branches or pull requests; history is the recovery mechanism.
  This replaces the earlier branch → PR → merge flow.
- Agents are authorized to commit and push each task to `origin` as it is completed, provided all checks pass and Go code changes include a version bump.
- One task per commit. Reference the issue in the subject (e.g., `script: add fh.turns() (#66)`) and close it from the body (`Closes #66`) when the commit finishes it.
- Never commit a database, or anything under `tmp/` or `dist/`.
- Agents are authorized to create GitHub issues and labels as needed.

## CI

Do not create GitHub Actions workflows or other GitHub CI actions.
Run the checks above locally instead.
Do not subscribe to, wait on or poll CI results after a push either: the repository runs no workflows, so the local checks are the only checks.
