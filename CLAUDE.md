# go-task-api conventions

@CLAUDE-baseline.md
@CLAUDE-domain-driven-design.md

## What this is

A task-management REST API written in Go, built as a learning project by an experienced
C#/.NET API developer. When explaining Go idioms, relate them to the .NET equivalent
(interface satisfaction vs. explicit implementation, `error` returns vs. exceptions,
`context.Context` vs. `CancellationToken`, packages vs. namespaces) and flag where Go
deliberately differs from what a C# developer would expect.

## Layout

Bounded contexts live under `internal/<context>/` (`task_management`, `user_management`), each
split into `domain/`, `infrastructure/http/` and `infrastructure/postgres/`. `cmd/api/main.go` is the composition root
and the only place that wires concrete types. The package map and the rules behind it are in
[`docs/architecture.md`](docs/architecture.md) and the tree in
[`docs/developer-onboarding.md`](docs/developer-onboarding.md).

Not obvious from the code:

- A context must not import another context's `domain` package; share identifiers as values
  or introduce an explicit anti-corruption seam. `internal/archtest/` bans every import between
  the two contexts and checks production files only, so an import in a `_test.go` file is not
  caught. An anti-corruption seam needs a deliberate change to those tests.
- `internal/shared_kernel/` holds technical building blocks, never domain concepts. Keep it
  small: a type that belongs to one context lives in that context.
- Ids are `PREFIX-BODY` (`shared_kernel/domainid`); each context defines its own typed id. `TASK`
  and `USER` (`user_management`'s `UserID`) are in use. `task_management`'s `OwnerID` parses
  `USER` ids itself rather than import that context, so keep the two formats in step. Likewise
  `task_management`'s `Role` repeats the role names; `cmd/api` translates one context's types to the
  other's, and implements `task_management`'s `UserDirectory` port over the user repository.
- Both contexts' repositories are composed into one `store` in `cmd/api`, so their method names
  must not collide (`List` and `ListUsers`).
- `requestid`, `logcontext`, `accesslog`, `safeheaders`, and Sentry's request middleware are wired once, in
  `run`, and sign-in once, in `newHandler`, which also gives Sentry the user id, so a new route needs none of
  them; see [`docs/request-pipeline.md`](docs/request-pipeline.md). Sentry's other wiring is listed in
  [`docs/sentry.md`](docs/sentry.md#how-it-is-wired).
- `go test ./...` and the `pre-push` hook need a container runtime, because the tests start a
  real Postgres and Keycloak. On Podman, a manual `go test` needs `TESTCONTAINERS_RYUK_DISABLED=true`; see
  [Container runtime for tests](docs/developer-onboarding.md#container-runtime-for-tests).
- The Postgres image tag is pinned in `compose.yaml`, `deploy/k8s/base/postgres.yaml`,
  `deploy/keycloak/keycloak.yaml`, `testsupport.PostgresImage`, and the workflows; a test in `archtest`
  fails when they differ. The Keycloak image is pinned the same way (`testsupport.KeycloakImage`).
- The remaining top-level directories (`deploy/`, `bruno/`, `compose.yaml`, `internal/openapi/`,
  `internal/testsupport/`) are described in the onboarding guide.

## Project-specific rules

- Module path: `github.com/farooq-teqniqly/go-task-api`.
- Postgres is the only store. `DATABASE_URL` is required and startup fails without it.
  Repository interfaces in `domain/` are the seam
  to it. Do not leak storage types through them.
- Hooks live in `.githooks/` and are activated with `git config core.hooksPath .githooks`.
  Run that once per clone.
- Commit on a feature branch, never on `main`. When a skill says "commit to the current branch" and
  you are on `main`, create the branch first. The baseline's wait-for-approval rule still applies
  unless the request asks for the commit.
- [`internal/openapi/openapi.yaml`](internal/openapi/openapi.yaml) is the hand-written
  description of the HTTP API, embedded and served at `GET /openapi.yaml` by its package.
  A change to a route, DTO, or status changes it in the same commit; follow
  [Adding an endpoint](docs/developer-onboarding.md#adding-an-endpoint). The contract test
  reads it, so the pre-push hook also runs when only the spec changes.
- The pre-push hook also runs when only `Dockerfile` or `.dockerignore` changes, to match
  CI's path filter. Only CI's `e2e` job builds the image.
- It also runs when only a file under `deploy/keycloak/` changes, because tests import the realm
  files.
- Your shell tool does not load `~/.bashrc`, so the
  [Git Bash race-detector fix](docs/developer-onboarding.md#race-detector-fails-in-git-bash)
  does not apply to it. Run the race detector as
  `PATH="/c/msys64/ucrt64/bin:$PATH" go test -race ./...`. A ThreadSanitizer or cgo
  failure without that prefix is this PATH problem, not a platform limitation.

## Keeping docs current

Docs change in the same commit as the code that makes them stale, never in a follow-up.
Before every commit, compare the staged diff against `README.md`,
`docs/developer-onboarding.md`, and the `CLAUDE*.md` files, and update any statement the
diff makes false or incomplete. Typical triggers: a new or removed package or directory,
a changed hook or tooling step, a new way to build/run/test, a changed convention.

- Link to the source of truth; do not restate it, so there is less to drift.
- The `pre-commit` hook prints a warning when the project's shape changes with no doc
  staged. Treat it as a prompt to check, not as proof either way: it cannot tell whether
  a doc is accurate, and it stays silent about changes it does not recognize.
- If nothing needs updating, say so in the commit summary rather than skipping the check.

## Agent skills

### Issue tracker

GitHub Issues, read and written through `gh api`. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default labels. See `docs/agents/triage-labels.md`.

### Domain docs

Multi-context: `GLOSSARY-MAP.md` and root `docs/adr/`. See `docs/agents/domain.md`.
