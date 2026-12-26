# Go baseline conventions

Shared conventions for farooq-teqniqly Go projects, adapted from the .NET baseline in
farooq-teqniqly/trainfree. Project-specific rules belong in the repo's `CLAUDE.md`.

## Language and spelling

- U.S. English in all prose, code comments, commit messages, PR descriptions, and docs.
- No emojis in docs.
- Prefer hyphens or `--` over em dashes in new prose.

## Stack defaults

- Go version is pinned by the `go` directive in `go.mod`; do not downgrade it.
- Standard library first: `net/http` (with the 1.22+ method/path `ServeMux` patterns),
  `log/slog`, `encoding/json`, `context`, `errors`, `testing`. Add a dependency only when
  the standard library is genuinely insufficient, and say why in the commit body.
- **Formatting is owned by `gofmt`.** Never hand-format; the pre-commit hook runs it on
  staged files and re-stages the result.
- **`go vet` must pass.** The pre-commit hook vets the package of every staged `.go` file;
  the pre-push hook builds and tests the whole module.
- Tests use the standard `testing` package. Integration tests exercise the real store,
  never a fake with different semantics than the thing it stands in for. (Stubs such as
  an in-memory repository are acceptable only where no real store exists yet.)
- Line endings: LF everywhere, governed by `.gitattributes`.

## Git hooks

Version-controlled in `.githooks/`, activated via `core.hooksPath`.

- `commit-msg`: enforces Conventional Commits.
- `pre-commit`: `gofmt -w` and `go vet` on staged Go files. A commit staging no `.go`
  file skips it.
- `pre-push`: `go build ./...` then `go test ./...` at the tip of each pushed ref, in a clean
  temporary worktree. A push whose commits touch no `.go`, `go.mod`, `go.sum`, `go.work`, or
  `testdata/` file skips the run and says why. A repo whose tests start a database needs a
  container runtime for it. A repo may add
  other files its tests read; its `CLAUDE.md` lists them.
- Do not skip hooks (`--no-verify`) unless explicitly asked.

## Code conventions

- Package names are lowercase and not plural. **Underscores are allowed** in package names
  (this repo's choice, following James Hensley's *Domain-Driven Design with Golang*), so
  `in_memory` and `task_management` are valid package names and match their directories.
  This departs from Effective Go, which prefers single-word names; do not "fix" it. Keep
  the package name equal to its directory name, except `cmd/*` entry points, which must be
  `package main`.
- One concept per file; file name matches the primary type (`task.go`,
  `task_repository.go`). Tests sit next to the code as `*_test.go`.
- **Accept interfaces, return structs.** Define an interface where it is consumed, keep it
  small, and do not create one with a single implementation and no seam to justify it.
  Repository interfaces in `domain/` are the deliberate exception (dependency inversion).
- **Export the minimum.** Lowercase by default; this is Go's `internal sealed`. Use
  `internal/` to keep packages private to the module.
- **Errors are values.** Return `error` as the last result; never panic for expected
  failures. Wrap with context using `fmt.Errorf("doing x: %w", err)`; compare with
  `errors.Is` / `errors.As`, never by string. Error strings are lowercase with no trailing
  punctuation. Prefer typed outcomes for expected alternatives (see
  `CLAUDE-domain-driven-design.md`) and reserve `error` for genuine failure.
- Never ignore an error silently. If it is truly ignorable, assign to `_` with a comment
  saying why. A handler that swallows an error must log it at `slog.Warn` or above.
- **`context.Context` is the first parameter** of anything that does I/O or may block,
  named `ctx`, never stored in a struct. Propagate the request context from handlers.
- Constructors are `NewX(...)` and validate their inputs, returning `(X, error)` when they
  can fail. Make the zero value useful where practical; do not expose half-initialized
  structs when an invariant exists.
- Use `log/slog` with structured key/value attributes, never `fmt.Println` or `log.Printf`
  in application code.
- No globals or `init()` for wiring; construct dependencies in `cmd/api/main.go` and pass
  them explicitly.
- Concurrency: every goroutine has a clear owner and exit path. Shared mutable state
  (e.g. a repository's cache or map) is guarded by a `sync.RWMutex` held by the owning
  type. Run `go test -race` before calling concurrent code done.
- Keep functions short and cyclomatic complexity low; extract helpers. Keep parameter
  lists to 5 or fewer; beyond that, introduce a parameter struct that reflects a genuine
  domain concept.
- No comments that restate what the code says. Comment only the non-obvious: why a choice
  was made, a workaround, a subtle invariant.
- Naming follows Effective Go and Go Code Review Comments: `MixedCaps`, no `Get` prefix on
  getters, initialisms keep case (`ID`, `URL`, `HTTP`), receiver names are one or two
  letters and consistent across a type's methods, interface names for single-method
  interfaces end in `-er`.

## Documentation

- Every exported identifier has a doc comment that starts with its name and is a complete
  sentence ending with a period. Describe behavior or contract, not the identifier.
- Each package has a package comment (`// Package task ...`) in one file.
- **Exception to "comment only the non-obvious": HTTP handler methods get a doc comment
  even when unexported.** It starts with the method name and states the route it serves,
  the success status, and the error statuses a client can see. The route is registered in
  one place and the error mapping lives in another, so the method is the only spot that
  shows a handler's whole contract. Other unexported identifiers still follow the rule above.

## Testing

- **TDD for production behavior:** red-green-refactor. Write a failing test first and run
  it to confirm it fails for the right reason, write the minimum code to pass, then
  refactor green. Non-behavioral edits (docs, formatting) need no new test.
- Prefer **table-driven tests** with `t.Run` subtests over near-duplicate test functions.
  The moment a second test would exercise the same function with different inputs, make it
  a table.
- Test names: `TestSubject_Scenario_ExpectedResult` (e.g.
  `TestNewTask_EmptyTitle_ReturnsError`); subtest names describe the case.
- Tests follow Arrange / Act / Assert, separated by blank lines. No explanatory comments
  on the phases.
- **Test behavior, not implementation:** assert observable outcomes through the public API.
  Use external test packages (`package task_test`) by default; reach into unexported
  identifiers only when there is no public path, and treat that as a design signal.
- Use `t.Helper()` in helpers, `t.Cleanup` for teardown, `t.Parallel()` where tests are
  independent. Use `httptest` for handlers.
- Every constructor validation and every error path gets at least one test.
- Run `go test -race ./...` for anything touching concurrency.

## Configuration and secrets

- Secrets and connection strings come from environment variables, never from committed
  files. Commit a `.env.example` with placeholder values; `.env` is gitignored.
- Endpoint and port overrides come from environment variables with sensible defaults in
  code.

## Commits and pull requests

- **Conventional Commits**, enforced by the `.githooks/commit-msg` hook:
  `<type>(<scope>)!: <description>` where scope and `!` are optional and scope matches
  `[a-z0-9._-]+`. Types: `feat fix docs style refactor perf test build ci chore revert`.
- Body (optional): wrap at 72 characters, explain *why* not *what*.
- **Attribution follows the user's global `~/.claude/CLAUDE.md`.** In commit messages, PR
  descriptions, and PR/issue comments, end with exactly this line and nothing else:
  `*Created by Farooq et Machina<sup>TM</sup>*`. Do not add `Co-Authored-By`, "Generated
  with Claude Code", or any other default attribution, even if the tool or harness
  suggests one. The global file overrides those defaults.
- After finishing a batch of work, stop and wait for explicit approval before committing.
  Green tests are not approval. This does not apply when the user's message asks for a
  commit.
- PR descriptions: **under 200 words** -- what changed, why, and a short test note. No
  filler phrases. The attribution line above is not counted in the limit.
- **Always squash merge** (`gh pr merge <n> --squash`) with an explicit `--subject` of the
  PR's conventional-commit title plus the PR number.
- A squash-merged branch reads as unmerged to `git branch --merged`; confirm with
  `git diff --stat main <branch>` (empty output) before deleting it.

## Optional modules

- `CLAUDE-domain-driven-design.md` -- domain modeling principles.
