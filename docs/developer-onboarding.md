# Developer onboarding

Get a working checkout, understand the layout, and know what the git hooks will do to your
commits.

## Prerequisites

- **Go** at the version in `go.mod` (`go version` to check).
- **Git**. On Windows, Git for Windows provides the `sh` the hooks run under.
- **GitHub CLI (`gh`)**, only if you open or merge pull requests.

## Setup

```sh
git clone https://github.com/farooq-teqniqly/go-task-api.git
cd go-task-api
git config core.hooksPath .githooks   # once per clone; activates the hooks
go build ./...
go test ./...
```

The `core.hooksPath` step is easy to forget and nothing warns you if you skip it. Without
it, none of the checks below run locally.

## Project layout

```
cmd/api/                         composition root; the only place concrete types are wired
internal/<context>/
  domain/                        entities, value objects, repository interfaces
  infrastructure/http/           handlers and request/response DTOs
  infrastructure/in_memory/      repository implementations
```

Current bounded contexts: `task_management` and `user_management`. Dependencies point
inward: `infrastructure` imports `domain`, never the reverse. A context must not import
another context's `domain` package directly.

Underscores in package names (`task_management`, `in_memory`) are intentional. See
`CLAUDE-baseline.md`.

The API is at the scaffolding stage: the domain, handler, and repository files are
placeholders and `cmd/api/main.go` has an empty `main` that does not yet start a server.

## Git hooks

Hooks live in `.githooks/` and are version controlled.

| Hook | Runs | Does |
|------|------|------|
| `commit-msg` | on every commit | Rejects subjects that are not Conventional Commits |
| `pre-commit` | on every commit | Warns (never blocks) if the project's shape changes with no doc staged; if `.go` files are staged, `gofmt -w` on them (re-staged), then `go vet` on their packages |
| `pre-push` | on push | `go build ./...` then `go test ./...` at the tip of each pushed ref, run in a clean temporary worktree (intermediate commits are not tested individually); skipped when the push has no `.go`, `go.mod`, `go.sum`, `go.work`, or `testdata/` changes |

Notes:

- `gofmt` rewrites and re-stages files that have no unstaged changes. A partially staged file is
  only checked: if it is unformatted the commit fails, so run `gofmt -w` and re-stage the hunks you want.
- `go vet` reads the working tree, not the index.
- Tests that read non-Go inputs other than `testdata/` (e.g. `//go:embed` assets) are not
  detected by the pre-push skip check.
- Do not bypass with `--no-verify` unless there is a specific reason.
- If a hook reports `go not found`, put Go on your `PATH` for the shell git uses.

## Commit messages

Conventional Commits: `<type>(<scope>)!: <description>`. Scope and `!` are optional; scope
matches `[a-z0-9._-]+`.

Types: `feat fix docs style refactor perf test build ci chore revert`.

```
feat(task_management): add task creation
fix!: reject empty task titles
docs: explain hook setup
```

Wrap the body at 72 characters and explain why, not what.

## Pull requests

- Keep the description under 200 words: what changed, why, and a short test note.
- Squash merge only: `gh pr merge <n> --squash --subject "<conventional title> (#<n>)"`.

## Conventions

The full rules are in the repo's Claude files, which apply to people as much as to AI
tools:

- [`CLAUDE.md`](../CLAUDE.md): project overview, layout, and project-specific rules
- [`CLAUDE-baseline.md`](../CLAUDE-baseline.md): Go coding, testing, and commit conventions
- [`CLAUDE-domain-driven-design.md`](../CLAUDE-domain-driven-design.md): domain modeling
  rules (value objects, state as types, outcomes as types)

Highlights worth knowing before your first change:

- Test first (red, green, refactor); prefer table-driven tests.
- Wrap domain concepts in named types instead of bare `string`/`int`.
- Model state as distinct types, not enums; return outcome types for expected alternatives
  and keep `error` for genuine failure.
- `ctx context.Context` is the first parameter of anything that does I/O.
