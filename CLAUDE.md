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
- `infrastructure/in_memory/` -- repository implementations.
- `cmd/api/main.go` -- the composition root; the only place that wires concrete types.

Contexts today: `task_management`, `user_management`. A context must not import another
context's `domain` package directly; share identifiers as values or introduce an explicit
anti-corruption seam.

## Project-specific rules

- Module path: `github.com/farooq-teqniqly/go-task-api`.
- Storage is in-memory for now; repository interfaces in `domain/` are the seam for a
  real store later. Do not leak storage types through them.
- Hooks live in `.githooks/` and are activated with `git config core.hooksPath .githooks`.
  Run that once per clone.
