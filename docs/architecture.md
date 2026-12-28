# Architecture

How go-task-api applies the definition of software architecture from
[*Fundamentals of Software Architecture*](https://www.oreilly.com/library/view/fundamentals-of-software/9781492043447/)
(Richards and Ford). The book defines architecture along four dimensions, and all four are
needed to describe a system:

| Dimension | What it captures | In this repo |
|-----------|------------------|--------------|
| [Structure](#structure) | The architecture styles the system uses | A modular monolith of bounded contexts, each a set of ports-and-adapters layers |
| [Characteristics](#characteristics) | The "-ilities" the system must support | Testability, security, learnability, and agility first; scale and availability deferred |
| [Decisions](#decisions) | **Rules** for how the system is constructed | Dependency direction, one composition root, spec-and-code in one commit, and others |
| [Principles](#principles) | **Guidelines** for how the system is constructed | Standard library first, accept interfaces, model with types, test first |

The difference between the last two matters: a decision is a rule that a change must not
break, and a principle is a default that a developer may depart from with a reason. Each
section links to the code or document that is the source of truth, so this page describes
the shape and the reasons rather than restating details that can drift.

## Contents

- [Structure](#structure)
- [Characteristics](#characteristics)
- [Decisions](#decisions)
- [Principles](#principles)
- [Tradeoffs](#tradeoffs)
- [Gaps](#gaps)

## Structure

The API is one deployable process, a **modular monolith**, divided into **bounded contexts**
from domain-driven design. Inside each context the code follows a **layered,
ports-and-adapters** style: the domain sits at the center and defines the interfaces it
needs, and infrastructure adapts HTTP and storage to it.

```text
cmd/api/main.go                      composition root: wires concrete types, owns the process
internal/
  task_management/                   bounded context
    domain/                          entities, value objects, repository interface (port)
    infrastructure/http/             HTTP adapter: handlers, DTOs, problem responses
    infrastructure/postgres/         storage adapter: Postgres repository and the context's migrations
  user_management/                   bounded context: sign-in in front of the routes, and the user list
    domain/                          user, identity, repository interface (port)
    infrastructure/http/             bearer token verification, recording the signed-in user, `GET /users`
    infrastructure/postgres/         storage adapter: Postgres repository and the context's migrations
  shared_kernel/domainid/            technical building block every context may import
  shared_kernel/requestid/           request id middleware and log handler, also shared
  shared_kernel/accesslog/           Debug-level access log middleware, also shared
  shared_kernel/logcontext/          per-request log attributes, such as the user id, also shared
  shared_kernel/safeheaders/         no-store and nosniff headers middleware, also shared
  shared_kernel/problem/             RFC 9457 problem responses, the one error format
  shared_kernel/migrate/             applies a context's embedded SQL migrations to its own Postgres schema
  testsupport/                       test-only containers and a fake token issuer; production code must not import it
  keycloaktest/                      tests of the Keycloak realm files; no production code
  openapi/                           the API description, embedded and served
```

Dependencies point inward:

```text
main ──> http adapter ──> domain <── postgres adapter
  └──────────────────────────────────────┘
```

- **Domain** -- [`Task`](../internal/task_management/domain/task.go), the value objects
  `TaskID`, `Title`, and `OwnerID`, the
  [`Attempt`](../internal/task_management/domain/attempt.go) that an audit entry records, and the
  [`TaskRepository`](../internal/task_management/domain/task_repository.go) interface. It
  imports nothing from infrastructure.
- **HTTP adapter** --
  [`TaskHandler`](../internal/task_management/infrastructure/http/task_handler.go) turns
  requests into domain calls and domain errors into RFC 9457 problem responses
  ([`problem.go`](../internal/task_management/infrastructure/http/problem.go)).
- **Storage adapter** --
  [`postgres.TaskRepository`](../internal/task_management/infrastructure/postgres/task_repository.go)
  implements the port, writing each change and its audit entry in one transaction
  ([ADR 0005](adr/0005-audit-in-the-task-transaction.md)); `main.go` requires `DATABASE_URL` and has no other store; see
  [ADR 0001](adr/0001-postgres-is-the-only-store.md).
- **Composition root** -- [`cmd/api/main.go`](../cmd/api/main.go) is the only place that
  knows which adapter fills which port.

Compared with the book's classic layered architecture (presentation, business,
persistence, database), there is **no separate service or application layer**: a handler
loads a task through the repository, calls a domain behavior such as `Complete`, and saves
it. With a handful of endpoints and no cross-aggregate workflows, a service layer would only pass
calls through. In the book's terms the business logic lives in the domain layer and the
handler plays both presentation and a thin application role.

For a step-by-step view of one request through these pieces, see
[Request pipeline](request-pipeline.md).

## Characteristics

The book warns against supporting every "-ility": each one costs design effort and often
trades against another. The table lists what this project optimizes for, what it
deliberately does not, and where the choice shows up.

### Prioritized

| Characteristic | How the architecture supports it |
|----------------|----------------------------------|
| **Testability** | The domain has no I/O, so it is tested directly. Handlers take a repository interface and a clock function (`now func() time.Time`), so tests fix time and use a real Postgres in a container. `run` in `main.go` takes a listener and a context, so the whole server is started and stopped in a test. Bruno tests exercise a running API end to end. |
| **Security** | Every task route and `GET /users`, which only an administrator may call, need a Keycloak bearer token, and the server binds to loopback by default because there is no TLS; `guardHost` rejects DNS-rebinding requests with 421 there and when `REQUIRE_LOOPBACK_HOST` is set, as the container image does. Server timeouts are set explicitly, request bodies are capped (`maxBodyBytes`), and responses are marked `no-store` and `nosniff`. Every read and delete takes a scope, which is the caller's own tasks unless they are an administrator, and a task outside it looks the same as a missing one (404). Unexpected errors reach the client only as a generic 500. |
| **Reliability** | Value objects validate in their constructors, so an invalid title or id never reaches the domain. `Complete` and `Reopen` are idempotent, so a retried request is safe. State lives in Postgres, so it survives a restart; tests run with the race detector. Shutdown is graceful: in-flight requests finish before the process exits. |
| **Agility (maintainability)** | Bounded contexts and the repository port limit how far a change spreads. Replacing the store means adding one adapter and changing one line in the composition root. |
| **Learnability** | The project is a learning vehicle for a C#/.NET developer. Code comments and docs relate Go idioms to their .NET equivalents, and the docs explain why, not only what. |
| **Interoperability** | The hand-written [OpenAPI document](../internal/openapi/openapi.yaml) is served at `GET /openapi.yaml`, a contract test keeps it honest, and errors use the standard RFC 9457 problem format. |

### Deferred on purpose

| Characteristic | Status |
|----------------|--------|
| **Scalability, elasticity** | State is in a shared Postgres, so nothing in the code prevents more than one instance; the deployment runs one replica for now. |
| **Availability, recoverability, fault tolerance** | Postgres keeps state across restarts. Backups, replication, and failover are out of scope. |
| **Performance** | No targets. |
| **Concurrency control across requests** | `Save` is last-write-wins with no version check. The conditions for adding optimistic concurrency are recorded in [issue #8](https://github.com/farooq-teqniqly/go-task-api/issues/8). |

## Decisions

Decisions are rules: a change that breaks one is wrong unless the decision itself is
revisited. Most are recorded in [`CLAUDE.md`](../CLAUDE.md) and
[`CLAUDE-baseline.md`](../CLAUDE-baseline.md); this section groups them and shows how each
is held in place.

| Decision | How it is held in place |
|----------|-------------------------|
| `domain/` imports nothing from `infrastructure/`, `cmd/`, `net/http`, `database/sql`, or any third-party module. | Architecture tests in [`arch_test.go`](../internal/archtest/arch_test.go), run by the pre-push hook and CI. `shared_kernel/` is held to the same no-third-party rule, because every domain imports it. They check production files only, not `_test.go` files. |
| Production code does not import `internal/testsupport`. | Architecture tests in [`arch_test.go`](../internal/archtest/arch_test.go) cover `internal/` and `cmd/`. |
| A context does not import another context's `domain` package; identifiers cross the boundary as values, translated in `cmd/api` ([`auth.go`](../cmd/api/auth.go), [`user_directory.go`](../cmd/api/user_directory.go)). `OwnerID` parses the `USER` prefix rather than importing a `UserID`. | Architecture tests in [`arch_test.go`](../internal/archtest/arch_test.go): neither context imports any package of the other, which is stricter than the `domain`-only rule so that a seam cannot appear unnoticed. Adding an anti-corruption seam means changing these tests in the same commit. |
| `cmd/api/main.go` is the only place that wires concrete types. No globals or `init()` wiring. | Convention; an architecture test in [`arch_test.go`](../internal/archtest/arch_test.go) keeps `infrastructure/http` from importing `infrastructure/postgres`; `newHandler` is tested to build the same object graph production uses. |
| Repository interfaces live in `domain/` and do not leak storage types. | The compiler: `var _ domain.TaskRepository = (*TaskRepository)(nil)` fails the build if the adapter drifts from the port. |
| Packages are private to the module. | Go's `internal/` directory, enforced by the compiler. |
| Domain fields are unexported and set only through validating constructors. | The compiler: code outside `domain` cannot set them. |
| Expected client errors map to fixed statuses in one table; anything unmatched is a logged 500. | `problemRules` in [`problem.go`](../internal/task_management/infrastructure/http/problem.go) and handler tests. |
| Anything that does I/O or may block takes `ctx context.Context` as its first parameter, never stores it in a struct, and handlers pass the request context down. Every repository method returns the context's error without touching storage once `ctx` is done. | Convention and review for the signature (see [Gaps](#gaps)); repository tests for the cancellation behavior. |
| Errors are values: an expected failure returns an `error`, never a panic. Errors are wrapped with context using `%w` and compared with `errors.Is` or `errors.As`, never by string. No error is ignored silently. | Convention and review (see [Gaps](#gaps)); tests assert sentinel errors with `errors.Is`. |
| Ids are `PREFIX-BODY` with a 10-character Crockford base32 body. | [`domainid`](../internal/shared_kernel/domainid/domainid.go) and its tests. |
| A change to a route, DTO, or status updates the OpenAPI document in the same commit. | The OpenAPI contract test, run by the pre-push hook and CI. |
| Code is formatted by `gofmt` and passes `go vet`; commits follow Conventional Commits. | The [git hooks](developer-onboarding.md#git-hooks) and [CI](developer-onboarding.md#continuous-integration). |
| Docs change in the same commit as the code that makes them stale. | Convention; the pre-commit hook warns when the project's shape changes with no doc staged. |
| Docs link to the source of truth rather than restate it, so there is less to drift. This page follows the same rule. | Review, usually AI-assisted (see [Tradeoffs](#tradeoffs)). |

This is the dimension the book's example illustrates with "only the business and services
layer can access the persistence layer". The equivalent here: only the domain defines what
storage looks like, and only the composition root chooses an implementation.

## Principles

Principles are guidelines: they set the default and leave room for judgment. Departing
from one is fine with a reason, ideally written down where the departure happens.

- **Standard library first.** `net/http` with method-and-path patterns, `log/slog`,
  `encoding/json`, `testing`. A dependency needs a reason in its commit message.
- **Accept interfaces, return structs.** Define an interface where it is consumed and keep
  it small. The repository port is the deliberate exception, because it is the
  dependency-inversion seam.
- **Export the minimum.** Lowercase by default, like `internal sealed` in C#.
- **Model the domain with types.** No primitive obsession; prefer one type per state over a
  status enum with optional fields; return typed outcomes rather than sentinel errors for
  expected alternatives. `Task.Status` stays a plain `Open`/`Done` flag because it meets
  the documented exception. See
  [`CLAUDE-domain-driven-design.md`](../CLAUDE-domain-driven-design.md).
- **Test first.** Red-green-refactor, table-driven tests, behavior through the public API.

## Tradeoffs

The book's first law: everything in software architecture is a tradeoff, and an apparent
free choice is one whose cost has not been found yet. Its second law: why matters more
than how. Each row below names what a choice gained, what it cost, and why the cost was
accepted.

| Choice | Gained | Cost | Why |
|--------|--------|------|-----|
| Postgres as the only store | State survives restarts; tests exercise the real database | Tests and the pre-push hook need a container runtime | See [ADR 0001](adr/0001-postgres-is-the-only-store.md) and [ADR 0002](adr/0002-real-postgres-in-tests.md). |
| No service layer | Fewer layers and no pass-through calls | Handlers own load, act, save. A workflow across aggregates, or one that needs a transaction, has no home yet. | A handful of endpoints and no cross-aggregate workflows give a service layer nothing to coordinate. |
| Repository takes and returns copies | No caller can change stored state by accident | `Task` may hold only value fields (see its doc comment); `transition` compares before and after so it does not save an unchanged copy | A row read from the database is a copy anyway, so the domain never shares state with the store. |
| Last-write-wins `Save` | No versions, no 409 handling | Concurrent changes to one task can lose an update silently | With only a status to change, lost updates rarely matter. [Issue #8](https://github.com/farooq-teqniqly/go-task-api/issues/8) records when to revisit. |
| `Status` as a plain `Open`/`Done` flag | Less code; transitions never fail and are idempotent | Relies on the exception in [`CLAUDE-domain-driven-design.md`](../CLAUDE-domain-driven-design.md#4-one-type-one-concept). The first state-specific field forces a split into state types that reaches the repository and handlers. | Both states have the same data and the same valid operations. |
| Tokens are verified in the API, without asking Keycloak | No call to the identity provider per request | A disabled user or changed role takes effect only when the token expires (5 minutes). | See [ADR 0003](adr/0003-keycloak-is-the-identity-provider.md). |
| Another owner's task is a 404, not a 403 | A caller cannot learn whether a task id exists | "Wrong owner" and "no such task" look the same when debugging | Privacy over diagnostics. |
| Hand-written OpenAPI document | Full control over the contract and how it reads | It can drift from the code, so it needs the contract test and the same-commit rule | A readable contract was worth more than generated output. |
| Standard library first | No dependencies; every mechanism is visible | More code to own: problem responses, body limits, the escape check in [`text.go`](../internal/task_management/infrastructure/http/text.go) | It is a learning project, and each dependency must justify itself. |
| Value objects with validating constructors (`Title`, `TaskID`, `OwnerID`) | Every non-zero value is valid, and is created whole in one operation | More code at every boundary. Go always allows the zero value, which skips the constructor, so code that needs a validated value must check `IsZero`. | Cunningham's Whole Value pattern, as Vernon applies it in *Implementing Domain-Driven Design*: with immutability, the constructor is what ensures the Whole Value is created in one operation. The integrity of the value outweighs the extra code. |
| Repository lookups report a missing task as `ErrTaskNotFound`, an `error` | Code reads as ordinary Go: `(T, error)` results checked with `errors.Is`, mapped to statuses in one table | Departs from the DDD guide, which reserves `error` for genuine failure and asks for typed outcomes for expected alternatives | Where Go idiom and pure DDD conflict, the idiom wins. The standard library reports absence the same way (`sql.ErrNoRows`, `fs.ErrNotExist`), and a sealed outcome type for a lookup would be an anti-idiomatic pattern forced onto the code. |
| Link rather than restate | Less drift: each fact lives in one place | Readers jump between files, and no doc reads entirely on its own | Readers are expected to navigate with an AI assistant, which follows links at no cost. A restated copy that goes stale misleads human and AI readers alike. |
| Judgment rules held by review rather than tooling | No tool can check them, and review catches drift | A reviewer can miss a violation, and review runs only when someone invokes it | `CLAUDE.md` is loaded into every AI session and a standards review checks each diff against it. This assumes an AI is in the loop on every change. Mechanical rules do not get this exemption; they belong in tooling (see [Gaps](#gaps)). |
| `OwnerID` parses the `USER` prefix itself | Contexts stay independent | The id format is duplicated, held in step by a comment | The no-cross-context-import rule outranks avoiding duplication. |

## Gaps

Where the architecture as described is not yet fully in place:

- The context-first signature is also unchecked. `go vet` does not test it; a linter rule
  such as revive's `context-as-argument` would.
- The error rules are unchecked too. `errcheck` would catch an ignored error, and
  `errorlint` would catch comparison by `==` or by string where `errors.Is` belongs.
- The audit covers only changes that succeed. Reads, refusals and not-found lookups, described in
  the [user management spec](specs/user-management.md#audit), are not recorded yet.
- `GET /tasks` has no pagination or size limit, so an administrator's unfiltered list loads
  every task.
- `POST /tasks` is not idempotent. Ids are generated by the server, so a client that
  retries after a lost response creates a second task. The planned fix is an
  `Idempotency-Key` request header, scoped to the owner, that replays the first response;
  see [issue #28](https://github.com/farooq-teqniqly/go-task-api/issues/28).
