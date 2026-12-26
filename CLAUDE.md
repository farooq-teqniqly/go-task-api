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

Bounded contexts live under `internal/<context>/`, each split into layers:

- `domain/` -- entities, value objects, repository interfaces. No imports from
  `infrastructure/`, no HTTP, no storage types.
- `infrastructure/http/` -- handlers and request/response DTOs.
- `infrastructure/in_memory/` -- in-memory stubs (only `user_management` has one today).
- `infrastructure/postgres/` -- the Postgres repository and the context's embedded SQL migrations;
  `cmd/api/main.go` wires it, and `DATABASE_URL` is required (see
  [Using Postgres](docs/developer-onboarding.md#using-postgres)).
- `cmd/api/main.go` -- the composition root; the only place that wires concrete types.

Contexts today: `task_management`, `user_management`. A context must not import another
context's `domain` package directly; share identifiers as values or introduce an explicit
anti-corruption seam.

`deploy/` holds deployment config: the kind cluster config and the Kubernetes manifests (the API and its
Postgres StatefulSet; credentials come from a gitignored `deploy/k8s/base/postgres.env`), used by
[Running the API in kind](docs/running-in-kind.md). It is not a context and has no Go code.

`compose.yaml` starts the dev Postgres, and the API image under the `api` profile, which CI's `e2e` job
runs the Bruno collection against; see [Using Postgres](docs/developer-onboarding.md#using-postgres).
Credentials come from `.env` (copied from `.env.example`).

`bruno/` holds the Bruno collection that tests a running API end to end; see
[End-to-end tests with Bruno](docs/developer-onboarding.md#end-to-end-tests-with-bruno).

`internal/archtest/` is not a context either: its tests enforce the import rules above and in
[`docs/architecture.md`](docs/architecture.md). Break one and `go test ./...` fails. The tests check production files only, so an import
in a `_test.go` file is not caught. They ban every import between the two contexts, not
only of `domain`; an anti-corruption seam needs a deliberate change to the tests. One test there also fails if the
Postgres image tag differs between `compose.yaml`, `deploy/k8s/base/postgres.yaml`, and `testsupport.PostgresImage`;
bump all three together.

`internal/testsupport/` is not a context: it starts the real Postgres container tests use (see
[Container runtime for tests](docs/developer-onboarding.md#container-runtime-for-tests)). Production code must
not import it; `archtest` enforces that. `go test ./...` and the `pre-push` hook need a container runtime, because the API's tests start a real
Postgres. Tests that touch it need `TESTCONTAINERS_RYUK_DISABLED=true` on Podman; the `pre-push` hook sets it (and
`DOCKER_HOST` on Windows) when unset, but a manual `go test` does not. See
[Container runtime for tests](docs/developer-onboarding.md#container-runtime-for-tests).

`internal/openapi/` is not a context: it holds the API's OpenAPI document and serves it.

`internal/shared_kernel/` holds technical building blocks every context may import, never
domain concepts. Keep it small: a type that belongs to one context lives in that context.

- `shared_kernel/domainid` -- ids are `PREFIX-BODY`: a 4-letter uppercase prefix, a dash,
  and a 10-character Crockford base32 body (e.g. `TASK-7K2QXM9PZT`). Each context defines
  its own typed id (a struct with an unexported field) over `domainid.New`/`Parse`;
  `domainid` holds no context's prefixes. Prefixes in use: `TASK` (task ids); `USER` is
  reserved for `user_management` user ids, and `task_management`'s `OwnerID` parses it
  today ahead of that context's `UserID`. When `UserID` is added, it must use the same
  prefix.
- `shared_kernel/migrate` -- applies a context's embedded `NNNN_name.sql` files to that context's own
  Postgres schema under an advisory lock. It takes the schema name and files as arguments and holds no
  context's SQL.
- `shared_kernel/requestid` -- `X-Request-ID` middleware, context accessors, and the slog
  handler that adds `request_id` to log entries; `shared_kernel/accesslog` -- the Debug-level
  access log; `shared_kernel/safeheaders` -- `Cache-Control: no-store` and `nosniff` on every
  response. All three are wired once, in `run`, so a new route needs none of them; see [`docs/request-pipeline.md`](docs/request-pipeline.md).

## Project-specific rules

- Module path: `github.com/farooq-teqniqly/go-task-api`.
- Postgres is the only store for `task_management`: `DATABASE_URL` is required and startup fails without it.
  Repository interfaces in `domain/` are the seam
  to it. Do not leak storage types through them.
- Hooks live in `.githooks/` and are activated with `git config core.hooksPath .githooks`.
  Run that once per clone.
- [`internal/openapi/openapi.yaml`](internal/openapi/openapi.yaml) is the hand-written
  description of the HTTP API, embedded and served at `GET /openapi.yaml` by its package.
  A change to a route, DTO, or status changes it in the same commit; follow
  [Adding an endpoint](docs/developer-onboarding.md#adding-an-endpoint). The contract test
  reads it, so the pre-push hook also runs when only the spec changes.
- The pre-push hook also runs when only `Dockerfile` or `.dockerignore` changes, to match
  CI's path filter. Only CI's `e2e` job builds the image.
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
