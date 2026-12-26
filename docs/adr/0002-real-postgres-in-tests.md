# Tests run against a real Postgres started by testcontainers

Repository and handler tests use a real PostgreSQL container started by `testcontainers-go`: one container
per test binary, and an isolated database cloned from a migrated template for each test. The baseline already
forbids fakes whose semantics differ from the store they stand in for, and a container is cheap enough that
no fake is needed. A missing container runtime fails the tests; they are never skipped, so CI cannot go
green without them.

## Considered Options

- **Compose database plus a required `TEST_DATABASE_URL`.** No extra dependency, but every contributor must
  remember `compose up` before `go test`, and test isolation is hand-rolled. It is the fallback if
  testcontainers cannot run on Podman for Windows.

## Consequences

- `go test ./...`, the pre-push hook, and CI all need a Docker-compatible container runtime.
- The test-support code lives in `internal/testsupport/`, which production code must not import.
