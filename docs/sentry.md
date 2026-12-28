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

### Data that leaves the machine

Request bodies, query strings, cookies and credential headers are not sent. Everything you
log is, including error strings, and so are request paths, which contain task ids. Keep titles, email addresses,
tokens and connection strings out of log messages and errors.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `SENTRY_DSN` | empty (off) | Where to send events. In Sentry: the project's **Settings** > **Client Keys (DSN)** |
| `SENTRY_ENVIRONMENT` | `development` | Environment name on every event |
| `SENTRY_TRACES_SAMPLE_RATE` | 1 in `development`, otherwise 0.1 | Share of requests traced, from 0 to 1 |
| `SENTRY_RELEASE` | the Git commit, when built from a checkout | Release name on every event; set it for the image, which is built without Git data |

A sample rate that is not a number from 0 to 1 stops the API at startup. Sampling applies to
traces only: every error is sent.

The compose `api` profile reads these from `.env`. `go run` does not read `.env`, so export
them in your shell.

## See your first issue

This makes a real fault without editing code, by taking the database away. It needs
`podman compose up -d` and `.env`, as in [Running the API](developer-onboarding.md#running-the-api).

1. Start the API with Sentry on, accepting test accounts:

   ```sh
   set -a; . ./.env; set +a
   export OIDC_ISSUER=http://localhost:8081/realms/go-task-api-test
   export DATABASE_URL="postgres://$POSTGRES_USER:$POSTGRES_PASSWORD@localhost:${POSTGRES_PORT:-5432}/$POSTGRES_DB?sslmode=disable"
   go run ./cmd/api
   ```

2. In a second terminal, get a token and make one request that works:

   ```sh
   set -a; . ./.env; set +a
   TOKEN=$(curl -s http://localhost:8081/realms/go-task-api-test/protocol/openid-connect/token \
     -d grant_type=client_credentials -d client_id=test-subscriber-a \
     -d client_secret="$KEYCLOAK_TEST_CLIENT_SECRET" | jq -r .access_token)
   curl -i -H "Authorization: Bearer $TOKEN" localhost:8080/tasks
   ```

3. Stop the database, repeat the request, and start the database again:

   ```sh
   podman compose stop db
   curl -i -H "Authorization: Bearer $TOKEN" localhost:8080/tasks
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

- [#96](https://github.com/farooq-teqniqly/go-task-api/issues/96): the kind deployment does
  not send to Sentry.
- [#97](https://github.com/farooq-teqniqly/go-task-api/issues/97): stack traces show no source
  lines.
- [#98](https://github.com/farooq-teqniqly/go-task-api/issues/98): database queries are not
  traced.
- [#99](https://github.com/farooq-teqniqly/go-task-api/issues/99): alerts have not been set up
  or checked.
