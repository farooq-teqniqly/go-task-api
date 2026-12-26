# Postgres is the only store

Tasks are persisted in PostgreSQL, and the in-memory task repository is removed rather than kept as a
fallback. Two implementations would need two sets of semantics (ordering, duplicate handling, transactions)
kept in step, and the in-memory one would hide the failures the real store produces. `DATABASE_URL` is
therefore required; the API refuses to start without it.

## Considered Options

- **Keep in-memory as the default when `DATABASE_URL` is unset.** Lets `go run` work with no database, but
  the two repositories drift, and the fallback means a misconfigured deployment silently loses data on
  restart.

## Consequences

- Every test that needs a repository needs a real Postgres; see
  [ADR 0002](0002-real-postgres-in-tests.md).
- The container image cannot run alone. Local runs and the Bruno e2e job use `compose.yaml`.
- The Postgres schema is `task_management`; each bounded context owns its own schema and migrations.
