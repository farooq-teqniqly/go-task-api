# Sentry

How this API reports errors to Sentry, for someone who has not used Sentry before.

## What Sentry is

Sentry is a hosted service that collects what goes wrong in a running application. Logs on
stderr tell you what happened if you know where and when to look. Sentry groups repeated
failures, keeps the stack trace and request for each, and tells you which are new. The closest
.NET equivalent is Application Insights.

Our project is [`teqniqly/go-task-api`](https://teqniqly.sentry.io/projects/go-task-api/).

## Terms

| Term | Meaning | Rough .NET equivalent |
|---|---|---|
| Event | One thing the API sent: an error, a panic or a trace | One telemetry item |
| Issue | A group of similar events, treated as one bug | An Application Insights "problem" |
| Trace | The timing of one request, made of spans | A request operation and its dependencies |
| Log | A `slog` record, searchable next to the errors of the same request | `ILogger` entries |
| DSN | The address the API sends events to | A connection string |
| Environment | A label such as `development`, for filtering | `ASPNETCORE_ENVIRONMENT` |
| Release | The version of the code that sent an event | Assembly version |

A DSN only lets its holder send events, not read them. It still belongs in configuration and
not in the repository, so that nobody else can fill the project with noise.

## What the API sends

Nothing, unless `SENTRY_DSN` is set. With it:

| In the code | In Sentry |
|---|---|
| Anything logged with `slog` at `error` level | An issue |
| A panic while handling a request | An issue |
| A record at `info` or above (or `LOG_LEVEL`, if higher) | A log |
| A request, except `/readyz` and `/openapi.yaml` | A trace |
| A database query in a traced request | A [span](#spans) in that trace |
| Task operations, the connection pool and the Go runtime | [Metrics](#metrics) |

The first row is the one to remember. Go has no exceptions: a failure is an `error` value that
a handler receives, logs and turns into a 500. Nothing is thrown, so nothing would be caught
automatically. **Logging at `error` level is how you report a fault.** Use `warn` for things
that should not become issues, such as a rejected token.

Log with the `*Context` methods, so the event carries the request id and the trace:

```go
slog.ErrorContext(r.Context(), "listing tasks failed", "error", err)
```

An `error` value, or text under the key `error`, becomes the issue's title and type. The
attributes appear under **log** on the event.

### Spans

| Span | Operation | Description | Status |
|---|---|---|---|
| One for each Postgres query, including `begin`, `commit` and `rollback` | `db.sql.query` | The SQL text, with `$1` placeholders | `ok` or `internal_error` |

A span carries `db.system` as `postgresql`, and never the argument values or the database's
error text, which can hold titles and email addresses. The SQL text is sent as written, so
pass every value as an argument and do not build it into the statement. Time spent waiting for
a free connection has no span of its own; a long or failed wait is
[logged](#slow-and-failed-connection-acquires). Queries outside a request, such as the migrations at
startup, are not traced.

### Slow and failed connection acquires

The API warns when a caller waits at least `DB_SLOW_ACQUIRE_THRESHOLD` for a connection from the
pool, or gets none, so a pool running short shows up next to the requests it delayed. Being at
`warn`, it is a log and not an issue. It is written to stderr whether or not Sentry is on.

| Message | When |
|---|---|
| `slow connection pool acquire` | The connection arrived after the threshold |
| `connection pool acquire failed` | No connection arrived |

Each carries `wait_ms`, `acquired_conns` and `max_conns` (the pool's state when the wait ended),
and the `request_id` when a request was waiting. The error's text is left out, because it can
name the database host and user. A request that its client cancels before the threshold writes
nothing; canceled later, it warns as a failed acquire.

A slow acquire does not always mean the pool is full: the wait includes opening a new
connection when the pool needs one, and pinging one that has been idle for more than a second.
Compare `acquired_conns` with `max_conns`. While the database is unreachable, each attempt to
reach it also warns as a failed acquire. The first connection and the migrations at startup are
not logged this way.

`DB_SLOW_ACQUIRE_THRESHOLD` is a duration from `25ms` (the default) to `100ms`. Any other value
stops the API at startup. It applies with Sentry off too; the compose `api` profile reads it
from `.env`.

### Metrics

A metric is a number that Sentry aggregates, much like a `System.Diagnostics.Metrics`
instrument. A counter is summed, a gauge is a reading at a moment, and a distribution keeps
each value, for percentiles. Metrics are not sampled by `SENTRY_TRACES_SAMPLE_RATE`.

| Metric | Type | What it measures |
|---|---|---|
| `tasks.operations` | Counter | One for each task request that reaches the repository, with `action` and `outcome` |
| `db.pool.acquire_wait` | Distribution, ms | Each wait for a pool connection, failed ones included, but none from startup |
| `db.pool.acquired_connections` | Gauge | Pool connections in use |
| `runtime.memory_bytes` | Gauge, bytes | Memory the Go runtime holds and has not returned to the operating system. Compare it with the container's limit |
| `runtime.goroutines` | Gauge | Goroutines |
| `runtime.gc_pause` | Distribution, ms | The stop-the-world time of each garbage collection |

`action` is `create`, `get`, `list`, `complete`, `reopen` or `delete`. `outcome` is:

| Outcome | Meaning |
|---|---|
| `success` | Done, including completing a task that was already done |
| `not_found` | No such task, or one the caller may not reach. The audit table tells them apart |
| `refused` | The request named an owner the caller may not act for |
| `replayed` | A creation repeated under its `Idempotency-Key`, answered without creating a task |
| `error` | Anything else, such as the database failing |

A request rejected before the repository, such as one with a malformed id or title, is not
counted, and neither is one that its client cancels, unless that cut an audit write short. A
creation answered 409 or 422 because of its `Idempotency-Key` is not counted either, even
though it reaches the repository.

The gauges and GC pauses are read every 10 seconds, so a shorter spike can be missed, and they
stop if the process is killed or hangs. The runtime keeps the last 256 pauses. None of the
metrics cover the container, the node or Postgres. `db.pool.acquire_wait` includes the pings
from `/readyz`, so it has values when the API is idle.

These metrics are charted on the [dashboard](#dashboard).

### Dashboard

[go-task-api Health](https://teqniqly.sentry.io/dashboard/11277828/) charts the metrics, and from
traces the request rate and the time taken to create a task. Outside `development` the trace
charts are estimates from a [sample](#configuration). The environment filter is saved as `kind`.

Its definition is [`dashboard.json`](../deploy/sentry/dashboard.json), so change the two together.
[`dashboard.sh`](../deploy/sentry/dashboard.sh) moves it each way, and needs Bash, `jq` and a
signed-in [Sentry CLI](#set-up):

```sh
bash deploy/sentry/dashboard.sh diff     # how the file differs from Sentry
bash deploy/sentry/dashboard.sh export   # after editing in Sentry, then commit the file
bash deploy/sentry/dashboard.sh apply    # after editing the file
```

Nothing does this automatically. `apply` replaces every widget, so it shows the differences and
asks first: export any change made in Sentry before you apply. The script finds the dashboard by
the id in [`dashboard.id`](../deploy/sentry/dashboard.id), so renaming it is safe. It also offers to
recreate a deleted dashboard, which gets a new id and address: commit the id and update the link
above. A new or renamed metric needs a change to the dashboard too.

### Data that leaves the machine

Request bodies, query strings, cookies and credential headers are not sent. Everything you
log is, including error strings, and so are request paths, which contain task ids. Keep titles, email addresses,
tokens and connection strings out of log messages and errors.

The traces, events and metrics of a signed-in request also carry the caller's `USER-...` id, and no
email, username or IP address. It is the API's own id, so use it to filter by user or to count
the users an issue affects. A request rejected at sign-in, or one whose user could not be
recorded, has none. The same is true of the metrics sent while signing in, by `/readyz` and by
the 10-second readings.

## Set up

To send events from your machine you need the DSN in `.env`. Steps 1 and 3 are enough; the CLI
is optional.

1. Get access to the `teqniqly` organization on [sentry.io](https://sentry.io/). An existing
   member invites you.

2. Optionally, install the [Sentry CLI](https://cli.sentry.dev/) and sign in. Sign-in opens a
   browser.

   ```sh
   curl -fsSL https://cli.sentry.dev/install | bash
   ```

   ```powershell
   irm https://cli.sentry.dev/install.ps1 | iex
   ```

   Open a new terminal, so that `sentry` is on your `PATH`, then:

   ```sh
   sentry auth login
   sentry auth status
   ```

3. Copy the DSN from the project's **Settings** > **Client Keys (DSN)**, or print it with
   `sentry dsn list teqniqly/go-task-api`. Add it to `.env`, which Git ignores:

   ```sh
   SENTRY_DSN=<the DSN>
   SENTRY_ENVIRONMENT=development
   ```

Then [see your first issue](#see-your-first-issue) to check that events arrive.

### Recreate the project

The project exists already. To set it up again, or in another organization:

1. Create it: `sentry project create teqniqly/go-task-api:go --team teqniqly`. The output
   shows the new DSN.
2. Connect the repository, as in [Source lines in stack traces](#source-lines-in-stack-traces).

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `SENTRY_DSN` | empty (off) | Where to send events. In Sentry: the project's **Settings** > **Client Keys (DSN)** |
| `SENTRY_ENVIRONMENT` | `development` | Environment name on every event |
| `SENTRY_TRACES_SAMPLE_RATE` | 1 in `development`, otherwise 0.1 | Share of requests traced, from 0 to 1 |
| `SENTRY_RELEASE` | `git describe` of the checkout, when built from one | Release name on every event; set it for the image, which is built without Git data |

A sample rate that is not a number from 0 to 1 stops the API at startup. Sampling applies to
traces only: every error is sent.

The kind deployment sets these itself, apart from the DSN; see
[Send errors to Sentry](running-in-kind.md#send-errors-to-sentry).

The compose `api` profile reads these from `.env`. `go run` does not read `.env`, so set
them in your shell; [See your first issue](#see-your-first-issue) shows how.

## See your first issue

This makes a real fault without editing code, by taking the database away. It needs a `.env`
copied from `.env.example`, with `SENTRY_DSN` set.

Each step is shown for Bash (Git Bash on Windows) and for PowerShell 7. The API reads only real
environment variables, so each terminal loads `.env` first. In Bash, `set -a` exports every
variable that `. ./.env` assigns, and `set +a` turns that off again. PowerShell has no
equivalent, so the commands below read the file line by line, taking each value literally.

1. Start Postgres and Keycloak, in either shell:

   ```sh
   podman compose up -d
   ```

   Keycloak takes a little longer than the command does. It is ready when
   `http://localhost:8081/realms/go-task-api-test` answers in a browser.

2. Start the API with Sentry on, accepting test accounts:

   ```sh
   set -a; . ./.env; set +a
   export OIDC_ISSUER=http://localhost:8081/realms/go-task-api-test
   export DATABASE_URL="postgres://$POSTGRES_USER:$POSTGRES_PASSWORD@localhost:${POSTGRES_PORT:-5432}/$POSTGRES_DB?sslmode=disable"
   go run ./cmd/api
   ```

   ```powershell
   Get-Content .env | Where-Object { $_ -match '^\s*[^#\s][^=]*=' } | ForEach-Object {
       $name, $value = $_ -split '=', 2
       Set-Item "env:$($name.Trim())" $value
   }
   $env:OIDC_ISSUER = 'http://localhost:8081/realms/go-task-api-test'
   $port = $env:POSTGRES_PORT ?? '5432'
   $env:DATABASE_URL = "postgres://$($env:POSTGRES_USER):$($env:POSTGRES_PASSWORD)@localhost:$port/$($env:POSTGRES_DB)?sslmode=disable"
   go run ./cmd/api
   ```

3. In a second terminal, get a token and make one request that works:

   ```sh
   set -a; . ./.env; set +a
   TOKEN=$(curl -s http://localhost:8081/realms/go-task-api-test/protocol/openid-connect/token \
     -d grant_type=client_credentials -d client_id=test-subscriber-a \
     -d client_secret="$KEYCLOAK_TEST_CLIENT_SECRET" | jq -r .access_token)
   curl -i -H "Authorization: Bearer $TOKEN" localhost:8080/tasks
   ```

   ```powershell
   Get-Content .env | Where-Object { $_ -match '^\s*[^#\s][^=]*=' } | ForEach-Object {
       $name, $value = $_ -split '=', 2
       Set-Item "env:$($name.Trim())" $value
   }
   $TOKEN = (Invoke-RestMethod -Method Post `
       -Uri http://localhost:8081/realms/go-task-api-test/protocol/openid-connect/token `
       -Body @{ grant_type = 'client_credentials'; client_id = 'test-subscriber-a'; client_secret = $env:KEYCLOAK_TEST_CLIENT_SECRET }).access_token
   curl.exe -i -H "Authorization: Bearer $TOKEN" localhost:8080/tasks
   ```

4. Stop the database, repeat the request, and start the database again:

   ```sh
   podman compose stop db
   curl -i -H "Authorization: Bearer $TOKEN" localhost:8080/tasks
   podman compose start db
   ```

   ```powershell
   podman compose stop db
   curl.exe -i -H "Authorization: Bearer $TOKEN" localhost:8080/tasks
   podman compose start db
   ```

The second request answers 500. Within a minute, the project's **Issues** page shows
"recording user: failed to connect ...".

If the first request is a 403 and the API logs `invalid email`, your Keycloak volume holds an
older copy of the test realm; see [Change a realm](keycloak.md#change-a-realm).

## Reading an issue

Open the project's [Issues](https://teqniqly.sentry.io/issues/) page and select one.

- **Title** is the error's Go type and message. `*fmt.wrapError` is what
  `fmt.Errorf("...: %w", err)` returns, so the message is the useful part.
- **Stack trace** ends at the line that logged the error, or that panicked. Go errors carry no
  stack of their own, so this is where the error was reported, not where it was created. Wrap
  errors with context as they travel up, and the message tells you the rest.
- **log** holds the message and attributes, including `request_id`. Search the logs for that id
  to see everything the request did.
- **Trace** shows the request's duration and status.

When you have dealt with an issue, **Resolve** it. If it happens again, Sentry reopens it as a
regression. **Archive** one that you have decided to ignore.

## Source lines in stack traces

Sentry reads the code from GitHub. This is set up once per project:

1. In **Settings** > **Integrations** > **GitHub**, install the integration and grant it this
   repository.
2. In the project's **General Settings**, find **Connected Repositories**, click **Connect
   repository**, and enter:

| Field | Value |
|---|---|
| Repository | `farooq-teqniqly/go-task-api` |
| Branch | `main` |
| Stack trace prefix | `C:/src/my/go-task-api/` |
| Repository prefix | empty |

A frame's file path comes from the machine that built the API, so this mapping covers runs
from that directory. A clone elsewhere needs its own path.

The image is built with `-trimpath`, so its frames start with the module path instead. Add a
second mapping for the same repository and branch, with the stack trace prefix
`github.com/farooq-teqniqly/go-task-api/` and an empty repository prefix.

The code shown is what is on GitHub. If you run changes that are not pushed, line numbers can
be off.

## From the command line

The [Sentry CLI](https://cli.sentry.dev/) reads the same data. Sign in once with
`sentry auth login`.

```sh
sentry issue list teqniqly/go-task-api
sentry issue view GO-TASK-API-5
sentry log list teqniqly/go-task-api --period 1h
```

## How it is wired

All of it is in [`cmd/api`](../cmd/api/sentry.go), the composition root, so neither bounded
context imports Sentry.

- `serve` starts the SDK when there is a DSN and adds two `slog` handlers to the logger: the
  SDK's, which sends logs, and `sentryEventHandler`, ours, which raises issues. The SDK's
  handler does not raise them.
- `run` adds `sentryMiddleware` to the [request pipeline](request-pipeline.md). It traces the
  request and reports a panic.
- `openStore` gives the connection pool [`queryTracer`](../cmd/api/query_tracer.go), which adds
  the query spans and [measures and logs acquires](../cmd/api/acquire_tracer.go). A new query
  needs nothing.
- `newHandler` wraps the store in [`meteredStore`](../cmd/api/task_metrics.go), which counts
  task operations.
- `serve` starts the [sampler](../cmd/api/metrics_sampler.go) for the pool and runtime gauges.
- `newHandler` puts `sentryUser` just inside sign-in, to set the user id on the request's
  trace and events.
- `main` waits up to two seconds for queued events before the process exits.
- Trace names have the task id replaced with `{id}`, and logging frames are cut from stack
  traces.

Tests do not reach Sentry: they use the SDK's in-memory transport.

## When nothing shows up

1. Is `SENTRY_DSN` exported in the shell that runs the API?
2. Was the record logged at `error` level? A 4xx is not a fault and raises no issue.
3. Is the Issues page filtered to another environment or time range?
4. Allow a minute. The SDK sends in the background.

## Not set up yet

- [#99](https://github.com/farooq-teqniqly/go-task-api/issues/99): alerts have not been set up
  or checked.
