# Developer onboarding

Get a working checkout, understand the layout, and know what the git hooks will do to your
commits.

## Contents

- [Prerequisites](#prerequisites)
- [Setup](#setup)
- [Project layout](#project-layout)
- [Running the API](#running-the-api)
  - [Error monitoring](#error-monitoring)
  - [Using Postgres](#using-postgres)
- [Running tests](#running-tests)
  - [Container runtime for tests](#container-runtime-for-tests)
- [End-to-end tests with Bruno](#end-to-end-tests-with-bruno)
- [Adding an endpoint](#adding-an-endpoint)
- [Git hooks](#git-hooks)
- [Continuous integration](#continuous-integration)
- [Releasing](#releasing)
- [Commit messages](#commit-messages)
- [Pull requests](#pull-requests)
- [Conventions](#conventions)
- [Troubleshooting](#troubleshooting)
  - [Race detector fails in Git Bash](#race-detector-fails-in-git-bash)
  - [CRLF warnings on every commit](#crlf-warnings-on-every-commit)

## Prerequisites

- **Go** at the version in `go.mod` (`go version` to check).
- **Git**. On Windows, Git for Windows provides the `sh` the hooks run under.
- **GitHub CLI (`gh`)**, only if you open or merge pull requests.
- **[Bruno](https://www.usebruno.com/)**, the app or the CLI, only to run the
  [end-to-end tests](#end-to-end-tests-with-bruno).
- **[Podman](https://podman.io/)** (or another Docker-compatible runtime). `go test ./...` needs one, because
  tests start a real Postgres and Keycloak; see [Container runtime for tests](#container-runtime-for-tests). It also runs
  the API [in a container](#in-a-container).
- **[kind](https://kind.sigs.k8s.io/) and kubectl**, only to run the API
  [in Kubernetes](running-in-kind.md).
- **A C compiler**, only for `go test -race` (the race detector needs cgo). The race
  detector supports only some platforms; check
  [its requirements](https://go.dev/doc/articles/race_detector#Requirements) for yours.
  On Windows x64 (`windows/amd64`), install MSYS2's UCRT64 GCC
  (`pacman -S mingw-w64-ucrt-x86_64-gcc`) and add `C:\msys64\ucrt64\bin` to your PATH.
  Git Bash users: see [Race detector fails in Git Bash](#race-detector-fails-in-git-bash).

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

```text
.claude/skills/                   repo-local Claude skills: local-review, pr-review-loop
.editorconfig                    editor settings; LF line endings
.github/workflows/               GitHub Actions CI
bruno/                           Bruno collection: end-to-end tests against a running API
cmd/api/                         composition root; the only place concrete types are wired
compose.yaml                     dev Postgres and Keycloak, plus the API image (`api` profile) and pgAdmin (`tools` profile)
docs/adr/                        decision records
docs/agents/                     issue tracker, label and domain doc settings for the skills
docs/specs/                      designs agreed before implementation
GLOSSARY-MAP.md                  domain terms: points to each context's GLOSSARY.md
deploy/                          kind start/stop scripts, cluster config and Kubernetes manifests (see running-in-kind.md)
deploy/keycloak/                 Keycloak realm files and kind manifests (see keycloak.md)
deploy/sentry/                   the Sentry dashboard and its export/apply script (see sentry.md)
internal/<context>/
  domain/                        entities, value objects, repository interfaces
  infrastructure/http/           handlers and request/response DTOs
  infrastructure/postgres/       Postgres repository and the context's SQL migrations
internal/openapi/                hand-written OpenAPI description of the HTTP API, and serving it
internal/archtest/               tests that enforce import rules and the image pins
internal/testsupport/            test helpers: real Postgres and Keycloak containers, and a fake token issuer; never imported by production code
internal/keycloaktest/           tests of the realm files against a real Keycloak
internal/shared_kernel/          technical building blocks shared by all contexts
  domainid/                      PREFIX-BODY Crockford base32 ids, e.g. TASK-7K2QXM9PZT
  requestid/                     X-Request-ID middleware, context accessors, slog handler
  logcontext/                    lets inner handlers add attributes to every log entry of a request
  accesslog/                     Debug-level one-line-per-request log
  safeheaders/                   Cache-Control no-store and nosniff on every routed response
  problem/                       writes RFC 9457 problem responses
  migrate/                       applies a context's embedded SQL files to its own Postgres schema, one lock per schema
```

Current bounded contexts: `task_management` and `user_management`. Dependencies point
inward: `infrastructure` imports `domain`, never the reverse. A context must not import
another context's `domain` package directly.

Underscores in package names (`task_management`, `user_management`) are intentional. See
`CLAUDE-baseline.md`.

The `task_management` context is implemented end to end: domain, Postgres repository,
and HTTP handler, wired in `cmd/api/main.go`. `shared_kernel/domainid`, `requestid`, `logcontext`, `accesslog` and `safeheaders` are
implemented and tested too. `user_management` has its domain, its Postgres repository, which records who has signed in,
middleware that verifies bearer tokens, and `GET /users`. `cmd/api` puts that sign-in in front of
those routes, hands the signed-in user to `task_management`, and answers its question whether a
named task owner is known.

For the architecture behind this layout (its style, the characteristics it favors, and the
rules and guidelines that keep it in shape), see [Architecture](architecture.md).

## Running the API

The API needs a Postgres, and a Keycloak to get tokens for task requests;
`podman compose up -d` starts [both](#using-postgres). Then:

```sh
DATABASE_URL='postgres://tasks:change-me@127.0.0.1:5432/tasks?sslmode=disable' go run ./cmd/api
```

The server listens on `127.0.0.1`, on the port in the `PORT` environment variable (default
`8080`), and shuts down gracefully on Ctrl+C. Every request except `GET /openapi.yaml` and
`GET /readyz` needs a [Keycloak](keycloak.md) access token in an `Authorization: Bearer`
header, with exactly one of the `administrator` and `subscriber` roles and an email address.
A missing or unusable token is a 401, a wrong role or email a 403, and signing keys that
cannot be fetched a 503. A subscriber sees and changes only their own tasks, an administrator
anyone's, and a user is recorded on their first request. Only an administrator may list users or
create a task for another one.

Two settings say which tokens to accept: `OIDC_ISSUER`, the exact `iss` claim (default
`http://localhost:8081/realms/go-task-api`, the compose Keycloak), and `OIDC_KEYS_URL`, where
the signing keys are fetched from (default: `<issuer>/protocol/openid-connect/certs`). Set both
when the API reaches Keycloak at another address than the browser does, as in a container.

There is no TLS, so whoever can watch the network can take a token and use it. Listening beyond
loopback therefore has to be asked for with the `BIND_HOST` environment variable (for example
`0.0.0.0`); do that only on a network you trust. While the listener is on a loopback address, or `REQUIRE_LOOPBACK_HOST`
is `true`, a request whose `Host`
header is not `localhost` or a loopback IP gets a plain-text 421, so a web page cannot reach
the API by pointing its own domain name at your machine (DNS rebinding). Otherwise a wider
binding accepts any `Host`. Every response carries an `X-Request-ID` header (yours if you send a valid
one, and it is not authenticated, so use it to correlate log lines, not as proof of who
called), and the server's log entries for that request include it as `request_id`. Logs go to
stderr as `key=value` text. Set `LOG_LEVEL=debug` (default `info`; an unrecognized value logs a
warning and uses `info`) to log every request with its id, status and duration (and, for a
signed-in request, its `user_id`):
`LOG_LEVEL=debug` in front of the command above. Task routes are registered in
[`task_handler.go`](../internal/task_management/infrastructure/http/task_handler.go), and
[`openapi.Mount`](../internal/openapi/openapi.go) serves the OpenAPI document.
[`ReadinessHandler`](../internal/task_management/infrastructure/http/readiness_handler.go) serves
`GET /readyz`, 200 when the database answers a ping and a 503 problem when it does not. Errors
from the task handlers are RFC 9457 `application/problem+json` responses; an unknown path or
unsupported method gets the router's plain-text 404 or 405. Every response is sent with
`Cache-Control: no-store`. Timestamps are RFC 3339 in UTC with up to nine fractional-second
digits (trailing zeros are dropped), so compare them as times, not as strings. `DATABASE_URL` is
required, because Postgres is the only store; see [Using Postgres](#using-postgres). A long or
failed wait for a database connection is logged at `warn`; `DB_SLOW_ACQUIRE_THRESHOLD` sets how long
is [too long](sentry.md#slow-and-failed-connection-acquires). For how a request flows through the code, see the
[request pipeline](request-pipeline.md).

[`openapi.yaml`](../internal/openapi/openapi.yaml) describes the routes, their bodies, and
their errors, and the running API serves it at `GET /openapi.yaml`, without a token. It is
written by hand, and the handler tests validate every task request they accept and every
response against it, so a change to a route, DTO, or status needs the matching spec edit. The
tests in `internal/openapi` check the document's own route. The mux's own 404 and 405 and the
503 for a cancelled request are not part of either check.

To call it by hand, sign in through [Bruno](#end-to-end-tests-with-bruno), or get a token for
a service account of the test realm (start the API with `OIDC_ISSUER` set to
`http://localhost:8081/realms/go-task-api-test`):

```sh
TOKEN=$(curl -s http://localhost:8081/realms/go-task-api-test/protocol/openid-connect/token \
  -d grant_type=client_credentials -d client_id=test-subscriber-a \
  -d client_secret="$KEYCLOAK_TEST_CLIENT_SECRET" | jq -r .access_token)
curl -i -X POST localhost:8080/tasks -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"title":"try it"}'
```

### Error monitoring

The API reports errors, logs, traces and metrics to Sentry when `SENTRY_DSN` is set, and sends nothing
without it. See [Sentry](sentry.md) for what is sent, the settings, and how to read an issue.

### Using Postgres

Set `DATABASE_URL` to a PostgreSQL connection string. It is required: the API stores tasks in
Postgres, so they survive a restart, and exits non-zero at startup without it. At startup it retries the first connection with backoff for about
30 seconds, applies each context's pending migrations (see
[`openStore`](../cmd/api/store.go)), and only then listens. If the database cannot be
reached in that window, or a migration fails, the process exits non-zero with the error; it never
falls back to another store.

```sh
DATABASE_URL='postgres://user:password@localhost:5432/tasks?sslmode=disable' go run ./cmd/api
```

[`compose.yaml`](../compose.yaml) starts a pinned Postgres for this. Copy
[`.env.example`](../.env.example) to `.env` (gitignored) once, then:

```sh
podman compose up -d
DATABASE_URL='postgres://tasks:change-me@127.0.0.1:5432/tasks?sslmode=disable' go run ./cmd/api
```

The URL must match your `.env` (user, password, database, and `POSTGRES_PORT`). `docker compose` works the same way. Credentials come only from the environment or `.env`; there
are no defaults, so the database will not start without a password. The database port is published on loopback only (set
`POSTGRES_PORT` if 5432 is taken), and data lives in the `pgdata` named volume, so it survives
`podman compose down`; add `-v` to wipe it. The credentials are applied only when the volume is first created, so after
changing them in `.env`, run `down -v` first. The `api` profile also builds the
[container image](#in-a-container) and runs it against that database once it is healthy, with
`LOG_LEVEL=info`:

```sh
podman compose --profile api up -d --build
```

To run Postgres, the API image, and pgAdmin together, pass both profiles:

```sh
podman compose --profile api --profile tools up -d --build
```

#### pgAdmin

The `tools` profile adds [pgAdmin](https://www.pgadmin.org/) for browsing the dev database. It is
off by default, so plain `compose up` and CI's `e2e` job are unaffected:

```sh
podman compose --profile tools up -d
```

Open `http://127.0.0.1:5050` (`PGADMIN_PORT` overrides it). There is no login screen: pgAdmin runs in
desktop mode, because server mode ignores the password file that lets the pre-registered `go-task-api`
server open without a prompt. That is acceptable only because the port is loopback only and pgAdmin accepts only the `127.0.0.1` and `localhost` host names (`PGADMIN_CONFIG_ALLOWED_HOSTS`), which blocks a DNS-rebinding site from reaching it. The
server entry and its password file are generated at container start from your `POSTGRES_*`
values (see [`compose.yaml`](../compose.yaml)); pgAdmin imports the entry only when its `pgadmin`
volume is first created, so after changing the credentials run `down -v` first. Your tables are
under `tasks` > `Schemas` > `task_management`.

### In a container

The [`Dockerfile`](../Dockerfile) builds a static binary into a distroless, non-root image:

```sh
podman build -t go-task-api .
podman run --rm -p 127.0.0.1:8080:8080 -e DATABASE_URL=... -e OIDC_ISSUER=... -e OIDC_KEYS_URL=... go-task-api
```

The image exits at startup without `DATABASE_URL`. The [compose `api` profile](#using-postgres) sets it
for you.

The image sets `BIND_HOST=0.0.0.0`, because a published port cannot reach a loopback
listener inside the container. It also sets `REQUIRE_LOOPBACK_HOST=true`, which keeps the
`Host` check described above, so call the API as `localhost` or a loopback IP. There is no
TLS, and a client on the network can send any `Host`, so keep the `127.0.0.1:`
prefix on `-p`. Without it, the port is published on all of the Podman host's interfaces. To
use another port, change only the host side of `-p` (`127.0.0.1:9000:8080`); `-e PORT=...`
moves the listener away from the published container port. Pass other settings with `-e`,
for example `-e LOG_LEVEL=debug`. CI's [`e2e` job](#continuous-integration) builds the image through
the [compose profile](#using-postgres), checks that a foreign `Host` gets 421, and runs the Bruno
collection against it; the git hooks do not build it.

### In Kubernetes

[Running the API in kind](running-in-kind.md) sets up a local cluster with Postgres and
deploys the API against it, from the released image or your own build.

## Running tests

Tests use the standard `testing` package; no test framework or runner to install. Run
from the repo root:

```sh
go test ./...                                   # every package in the module
go test ./internal/task_management/domain       # one package
go test ./internal/task_management/domain -run TestNewTitle   # tests whose names match a regex
go test ./internal/task_management/domain \
  -run 'TestNewTitle_InvalidInput_ReturnsError/whitespace_only' # one table subtest
go test -v ./...                                # list each test and subtest as it runs
go test -race ./...                             # race detector; needs a C compiler (see Prerequisites)
go test -cover ./...                            # coverage percentage per package
```

Notes:

- `./...` means "this directory and everything below it". It is the closest thing to
  `dotnet test` on a solution.
- `-run` matches test names by regex, and `/` separates a test from its subtests. Go
  replaces spaces in subtest names with `_`, so the table case `"whitespace only"` becomes
  `whitespace_only`.
- Go caches results of passing tests and prints `(cached)` when nothing they depend on
  changed. Add `-count=1` to force a rerun.
- For an HTML coverage report:
  `go test -coverprofile=coverage.txt ./... && go tool cover -html=coverage.txt`
  (`coverage.txt` is gitignored).
- Tests sit next to the code as `*_test.go` and mostly use an external test package
  (`package domain_test`), so they exercise only the exported API.
- `go vet ./...` runs the same static checks as the pre-commit hook.

The `pre-push` hook runs `go build ./...` and `go test ./...` for you; it does not run
`-race` (see [Race detector fails in Git Bash](#race-detector-fails-in-git-bash)).

### Container runtime for tests

Tests that need a database call [`internal/testsupport`](../internal/testsupport), which starts one pinned
Postgres container per test binary (via [testcontainers-go](https://golang.testcontainers.org/)) and gives
each test its own empty database, or a clone of a template database you prepared once (for example by running
migrations; see `Postgres.NewTemplate`). See [ADR 0002](adr/0002-real-postgres-in-tests.md). With no reachable
container runtime the tests fail with a message; they are never skipped. The tests in
[`internal/keycloaktest`](../internal/keycloaktest/) start a Keycloak container the same way.

On Windows with Podman, start the machine (`podman machine start`) and set one variable before `go test`:

```sh
export TESTCONTAINERS_RYUK_DISABLED=true
```

Podman's Windows machine exposes the Docker-compatible named pipe `npipe:////./pipe/docker_engine`, which
testcontainers usually finds on its own. When it has to guess it sometimes picks a rootless socket and fails with
`rootless Docker is not supported on Windows`; setting `DOCKER_HOST=npipe:////./pipe/docker_engine` avoids that.
The `pre-push` hook sets both variables for you when they are unset (Ryuk only if `podman` is on `PATH`). Ryuk, testcontainers' cleanup sidecar, cannot
start on Podman (`unable to find network with name or ID bridge`), so it is turned off; the test binary
removes its container itself when it exits. If the pipe is not found, set
`DOCKER_HOST=npipe:////./pipe/podman-machine-default`. On Linux with rootless Podman, run
`systemctl --user enable --now podman.socket`, then set
`DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock` and `TESTCONTAINERS_RYUK_DISABLED=true` (Ryuk needs
the socket mounted into a container, which rootless Podman often refuses). Docker needs no setup, and neither does the GitHub
Actions runner.

## End-to-end tests with Bruno

The collection in [`bruno/`](../bruno) calls a running API: it creates a task, lists, gets,
completes, reopens, and deletes it, reading it back after completing and reopening to prove
each change was saved. It creates a task under an `Idempotency-Key` and checks that a retry replays
the first response, also after the task is deleted, and that the key cannot be reused for another
request. It lists users, which a subscriber is refused. It also checks the 404, 401, and 400 errors, and fetches the
OpenAPI document. Each run creates its own task and deletes it, so you can run it again
without editing anything. Neither `go test` nor the git hooks run it;
[CI](#continuous-integration) does.

Start the API first ([Running the API](#running-the-api)). The collection signs in to the
`go-task-api` realm with your Google login (authorization code with PKCE), so you need
[a user there](keycloak.md#add-a-user). Then pick one:

- **App:** choose Open Collection, select the `bruno` folder, pick the `local`
  environment, and run the collection. To try requests one at a time, send
  `Create task` first: it stores the id that the task requests use. The idempotency requests run
  in order from `List before keyed requests` to `List after keyed requests`.
- **Command line:** it cannot open a browser to sign in, so pass it a token in
  `accessToken`, such as a service account's (see [Running the API](#running-the-api); the API
  must then accept the test realm, which `API_REALM=go-task-api-test` sets for compose):

  ```sh
  npm install -g @usebruno/cli   # once; needs Node.js
  cd bruno
  bru run --env local --env-var "accessToken=$TOKEN"
  ```

[`local.bru`](../bruno/environments/local.bru) holds the base URL and the Keycloak URL. The base URL
uses `127.0.0.1` rather than `localhost` because the Bruno CLI may try only `::1` for
`localhost`, where the API does not listen by default. For another port, add
`--env-var baseUrl=http://127.0.0.1:9000`.

[`kind.bru`](../bruno/environments/kind.bru) targets the API in a kind cluster; see
[Running the API in kind](running-in-kind.md). It sets `hostHeader`, which
[`collection.bru`](../bruno/collection.bru) sends as `Host`; `local` does not set it, so the
header is left alone.

## Adding an endpoint

Work test first, so the contract check covers the new route from the start:

1. Add the operation to [`openapi.yaml`](../internal/openapi/openapi.yaml): path, method, parameters, request
   body, and every status. Reuse the shared `components`.
2. Add it to the `want` table in
   `TestOpenAPI_Operations_DocumentExactlyTheRoutesAndStatuses`
   ([`openapi_contract_test.go`](../internal/task_management/infrastructure/http/openapi_contract_test.go)).
3. Write handler tests for the success case and each error status. Build the handler with
   `newTestHandler`, `newTestHandlerWithClock`, or `newRoutes`; a test that calls
   `h.Routes()` directly skips validation. Run the tests and see them fail.
4. Register the route, write the handler, and run the tests again.
5. Add a request to the [Bruno collection](#end-to-end-tests-with-bruno) and run it. When a
   route, DTO, or status changes later, update the matching request too: only CI runs the
   collection for you.

A route that is not a task route and needs no token, like `/readyz`, is not registered in
`Routes`: it wraps the handler the way `openapi.Mount` does (see `ReadinessHandler.Mount`) and is
wired in `newHandler`. Cover it with a test through `run`, as `TestRun_Readyz_...` does.

The check cannot see everything:

- **A new route with no tests and no spec entry goes unnoticed.** `ServeMux` cannot list its
  registered routes, so no test compares them with the spec.
- A documented status that no test produces is never compared with a real response.
- A response only has to fit the spec, so a looser spec still passes. The contract tests
  require every body, or each item of a list, to use the `Task` or `Problem` schema, except on
  `/openapi.yaml`, whose body is the document itself and is checked by `internal/openapi`.
  They require those two schemas to be closed, non-null objects with every property required,
  the `Location` header to be required, and the id parameter patterns to agree with the
  domain's parsing on sample ids. Other constraints, such as lengths, enums, formats, response
  id patterns, and required request parts, are not pinned.

The helper and the `want` table live in the `task_management` test package, and the table
covers the whole spec file. Before adding another context's endpoints, move the helper to a
shared test-support package and split or move the table.

## Git hooks

Hooks live in `.githooks/` and are version controlled.

| Hook | Runs | Does |
|------|------|------|
| `commit-msg` | on every commit | Rejects subjects that are not Conventional Commits, and messages that carry a default tool attribution (`Co-Authored-By`, `Claude-Session`, `Generated with ...`) |
| `pre-commit` | on every commit | Warns (never blocks) if the project's shape changes with no doc staged; if `.go` files are staged, `gofmt -w` on them (re-staged), then `go vet` on their packages |
| `pre-push` | on push | `go build ./...` then `go test ./...` at the tip of each pushed ref, run in a clean temporary worktree (intermediate commits are not tested individually); skipped when the push has no `.go`, `go.mod`, `go.sum`, `go.work`, `testdata/`, `internal/openapi/openapi.yaml`, `Dockerfile`, or `.dockerignore` changes |

Notes:

- `pre-push` runs the tests, so it needs a [container runtime](#container-runtime-for-tests) too.
- `gofmt` rewrites and re-stages files that have no unstaged changes. A partially staged file is
  only checked: if it is unformatted the commit fails, so run `gofmt -w` and re-stage the hunks you want.
- `go vet` reads the working tree, not the index.
- Tests that read non-Go inputs other than `testdata/` and `internal/openapi/openapi.yaml`
  (e.g. other `//go:embed` assets) are not detected by the pre-push skip check.
- Do not bypass with `--no-verify` unless there is a specific reason.
- If a hook reports `go not found`, put Go on your `PATH` for the shell git uses.

## Continuous integration

[`ci.yaml`](../.github/workflows/ci.yaml) runs on pull requests, pushes to `main`, and
manual dispatch. A new push to a pull request cancels its older run; runs on `main` queue, and a
newer pending run replaces an older pending one. A re-run is outside that grouping, so it cancels
and replaces no run. `analyze` jobs on one ref, re-runs included, take turns; only one can wait,
so overlapping re-runs can cancel a waiting `analyze` job (re-run it). A re-run's `analyze` job
fails if the branch or pull request has moved on since the run started; re-run the latest run
instead.

| Job | Does |
|-----|------|
| `changes` | On pull requests, detects whether anything that can affect the build changed |
| `build` | `gofmt -l`, `go vet`, `go build`, `go test` with the race detector and coverage; the runner's Docker runs the Postgres test container |
| `analyze` | After `build` passes, sends the sources and coverage to SonarQube Cloud on a separate runner and waits for the quality gate |
| `e2e` | With Podman, starts Postgres, Keycloak and the [container image](#in-a-container) from the [compose profile](#using-postgres), checks that a foreign `Host` gets 421, runs the [Bruno collection](#end-to-end-tests-with-bruno) against it with a test service account's token, then restarts the API and checks that a task is still there |
| `workflow-lint` | `actionlint` on the workflows and `shellcheck` on `.githooks/` |
| `docs-lint` | `markdownlint-cli2` (rules in `.markdownlint-cli2.yaml`, including link fragments), and a check that no doc still says a phrase listed in `.github/stale-doc-strings.txt` |
| `PR description` (its own workflow, so editing the description re-runs it) | Rejects a pull request description that carries a default tool attribution |
| `manifests` | Renders `deploy/k8s/base` with `kubectl kustomize` (from the `.env.example` files), validates it with `kubeconform` against the Kubernetes version of the kind nodes in `deploy/kind/cluster.yaml`, and checks that `DATABASE_URL` only expands variables defined before it; also renders and validates `deploy/k8s/tools` |

Notes:

- `build`, `e2e`, and `workflow-lint` are skipped for pull requests that touch none of the paths listed
  in the `changes` job, such as docs-only ones; `docs-lint` and `manifests` always run. Pushes to `main` and manual runs skip nothing,
  so a docs-only merge cannot hide an earlier failure. That list repeats `code_pattern` in
  [`pre-push`](../.githooks/pre-push) and adds `bruno/`, `compose.yaml`, `.env.example`, and the CI files, so change both
  together.
- `analyze` runs for pull requests from this repository and for runs on `main`. Pull requests
  from forks cannot read `SONAR_TOKEN`, and the SonarQube Cloud Free plan analyzes
  [no branch but `main`](https://docs.sonarsource.com/sonarqube-cloud/analyzing-source-code/branch-analysis/branch-analysis),
  so those and manual runs on other branches are tested only. When `analyze` runs and the
  token is missing, it fails.
- Analysis is a separate job so that no test or dependency code runs on the machine that
  holds the token.
- Results are in the
  [SonarQube Cloud project](https://sonarcloud.io/project/overview?id=farooq-teqniqly_go-task-api),
  configured by [`sonar-project.properties`](../sonar-project.properties). Analysis needs
  the `SONAR_TOKEN` repository secret, and Automatic Analysis turned off in the project.
  Dependabot pull requests read the Dependabot secrets instead, so add `SONAR_TOKEN` there
  too, or `analyze` fails on them.
- [`dependabot.yml`](../.github/dependabot.yml) opens a weekly pull request for Go modules and
  for the actions pinned in the workflows, grouping minor and patch updates. ArchUnitGo is
  pre-1.0, so it is left out of the group and gets its own PR. Commits are prefixed
  `build(deps)` and `ci(deps)` so that squash-merge subjects are already Conventional Commits
  (the local `commit-msg` hook does not run on Dependabot's commits). Each PR runs the same
  checks, including the architecture tests, so an update that breaks them shows up there.
  `release.yaml` runs only on tags, so an update to an action used only there gets
  `actionlint` alone and first runs during a release.
- Dependabot cannot see the tool versions pinned in the `env` blocks of `ci.yaml`
  (`ACTIONLINT_VERSION` with `ACTIONLINT_SHA256`, and `BRUNO_CLI_VERSION`). Bump those by hand.

## Releasing

Pushing a `vMAJOR.MINOR.PATCH` tag on a commit of `main` runs
[`release.yaml`](../.github/workflows/release.yaml). It builds and smoke-tests the
[container image](#in-a-container), pushes it to `ghcr.io/farooq-teqniqly/go-task-api`, then
creates the GitHub release. Do not create the release by hand, and do not push the image by
hand: GitHub may then refuse the workflow permission to push.

```bash
git switch main && git pull
git tag -a v0.1.0 -m v0.1.0
git push origin v0.1.0
```

The workflow does not run CI, so check that CI passed on that commit before tagging it.

The repository ruleset "Protect version tags" lets only repository admins create, move, or
delete `v*` tags. It matters because the check that a tag is on `main` is part of the tagged
commit, so a commit could remove it.

The image tags drop the `v`. The version itself is always published. `X.Y`, `X` (not for `v0`),
and `latest` move only when the version is the highest stable git tag on `main` in that line, and a
prerelease moves none of them; see the workflow's `Derive image tags and labels` step. The
GitHub release is marked "Latest" only when the `latest` image tag moves.

Release one version at a time and wait for the run to finish. GitHub keeps only one run
pending, so a third tag cancels the second.

A published version is never replaced: the run fails if the image tag already exists. When a
release fails:

- Before the push (tag check, build, smoke test): re-run it if the cause was transient.
  Otherwise fix it on `main`, delete the tag (`git push --delete origin v0.1.0` and
  `git tag -d v0.1.0`), and tag again. A leftover higher tag stops `latest` from moving.
- During the push: choose **Re-run failed jobs**. The version tag is pushed last, so it is
  normally still free. If the run says the image exists, release the next patch version.
- In `create-release`: choose **Re-run failed jobs**. **Re-run all jobs** fails because the
  image exists.

After the first release, check on the package page that the package is public, as intended.
Why, and what GitHub documents about visibility, is in the
[research note](research/ghcr-release-publishing.md).

### Running the released image in kind

A public image needs no `imagePullSecrets`. It is built for `linux/amd64` only. See
[Running the API in kind](running-in-kind.md).

## Commit messages

Conventional Commits: `<type>(<scope>)!: <description>`. Scope and `!` are optional; scope
matches `[a-z0-9._-]+`.

Types: `feat fix docs style refactor perf test build ci chore revert`.

```text
feat(task_management): add task creation
fix!: reject empty task titles
docs: explain hook setup
```

Wrap the body at 72 characters and explain why, not what.

## Pull requests

- Keep the description under 200 words: what changed, why, and a short test note.
- The `main` ruleset requires a pull request and these [CI](#continuous-integration) checks
  to pass before merging: `build`, `analyze`, `e2e`, and `workflow-lint`. A skipped job
  counts as passing, so docs-only and fork PRs are not blocked. A failed quality gate fails
  `analyze`. Do not require `SonarCloud Code Analysis`, which docs-only and fork PRs never
  report. Renaming one of these jobs means updating the ruleset too, or PRs wait forever.
  A workflow skipped by a
  [commit message](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/skip-workflow-runs)
  such as `[skip ci]` leaves the checks pending and blocks the merge. A first-time
  contributor's fork PR also waits until a maintainer approves its run.
- Squash merge only: `gh pr merge <n> --squash --subject "<conventional title> (#<n>)"`.
- Bot reviewers (Qodo, SonarCloud, GitGuardian) comment on every pull request. The
  repo-local [`pr-review-loop`](../.claude/skills/pr-review-loop/SKILL.md) skill describes the
  fix-reply-repeat loop; [`bot-findings.sh <n>`](../.claude/skills/pr-review-loop/bot-findings.sh)
  prints the open findings and check status as plain text, and works without the skill.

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

## Troubleshooting

### Race detector fails in Git Bash

Symptom: `go test -race` fails with only `runtime/cgo: ...cgo.exe: exit status 2`, and
`gcc` cannot compile even a trivial file, with no error message. The same command works in
PowerShell. It can also fail with `ThreadSanitizer failed to allocate ... (error code: 87)`
before any test runs; that has the same cause and the same fix.

Cause: Git Bash puts `C:\Program Files\Git\mingw64\bin` first on PATH. Its older
`libgmp-10.dll`, `libzstd.dll`, and `libwinpthread-1.dll` shadow MSYS2's copies, so GCC's
`cc1.exe` exits with `0xC0000139` (entry point not found).

Fix: put MSYS2 first in Git Bash by adding this to `~/.bashrc`, and make sure
`~/.bash_profile` sources `~/.bashrc` (Git Bash starts a login shell, which reads only
`~/.bash_profile`):

```sh
case "$PATH" in
/c/msys64/ucrt64/bin:*) ;;
*) export PATH="/c/msys64/ucrt64/bin:$PATH" ;;
esac
```

Checking for first position, not mere presence, matters: the Windows PATH usually already
lists `C:\msys64\ucrt64\bin`, just behind Git's directory.

Non-interactive shells, such as scripts and AI agents' shell tools, do not read
`~/.bashrc` either, so prefix the command there:
`PATH="/c/msys64/ucrt64/bin:$PATH" go test -race ./...`.

Git hooks are not covered by this fix: git puts its own `mingw64\bin` first when it runs a
hook, regardless of `~/.bashrc`. The hooks do not use `-race` today; adding it to a hook
would need the PATH fix inside the hook itself.

### CRLF warnings on every commit

Symptom: `git add` or `git commit` prints `CRLF will be replaced by LF` and buries the hook
output.

Cause: the working copy has CRLF endings, while [`.gitattributes`](../.gitattributes) says LF.
It happens when an editor or `core.autocrlf=true` writes CRLF on Windows.

Fix: [`.editorconfig`](../.editorconfig) sets `end_of_line = lf`, which most editors honor.
Set `git config core.autocrlf input` so Git never converts on checkout. Then fix files that
are already CRLF in the working tree; `git add --renormalize .` does not do that, it only
normalizes what is staged. With a clean working tree (commit or stash first), run
`git rm --cached -r . && git reset --hard` to recheck every file out with LF, or make a fresh
clone. `git ls-files --eol` lists any file whose working copy is still `w/crlf`.
