# Request pipeline

How the API starts, serves a request, and shuts down. Read this next to
[`cmd/api/main.go`](../cmd/api/main.go) and
[`task_handler.go`](../internal/task_management/infrastructure/http/task_handler.go).

Go has no framework that wires these pieces for you. Each arrow below is an ordinary
function call that you can find in the source, which is why the code can feel disjointed
until you see the whole path.

## Startup and shutdown

`main.go` is split into small functions so the parts that can be tested are tested:

| Function | Job | Tested by |
|---|---|---|
| `main` | Calls `serve`, logs and exits non-zero on error | Not unit-tested; checked by hand |
| `logLevel` | Reads `LOG_LEVEL` (default `info`; an unknown value is reported so `serve` can warn) | `TestLogLevel_...` |
| `serve` | Installs the logger that adds the request id and user id, starts [Sentry](sentry.md) when `SENTRY_DSN` is set, arranges for Ctrl+C to cancel a context, picks the repository, starts the hourly [sweep of expired idempotency keys](../cmd/api/key_sweeper.go) and, when Sentry is on, the [metrics sampler](sentry.md#metrics), and opens the listener | `TestServe_...` covers a bad setting; the rest is checked by hand |
| `requireLoopbackHost` | Reads `REQUIRE_LOOPBACK_HOST`, which keeps the host check on for a wider binding | `TestRequireLoopbackHost_...` |
| `listenAddr` | Builds the listen address from `BIND_HOST` and `PORT` | `TestListenAddr_...` |
| `openStore` | Returns the Postgres repositories and fails if `DATABASE_URL` is unset: retries the first connection for about 30 seconds with backoff, applies migrations, and returns an error (there is no fallback store) if either fails | `TestOpenStore_...`, `TestRetryWithBackoff_...` |
| `run` | Wraps the handler it is given in `safeheaders.Middleware` (outermost), `requestid.Middleware`, `logcontext.Middleware`, `accesslog.Middleware`, `sentryMiddleware` and `guardHost`, serves until the context is cancelled, then shuts down | `TestRun_...`, including access-log wiring |
| `guardHost` | On a loopback listener, or with `REQUIRE_LOOPBACK_HOST`, rejects a foreign `Host` header | `TestGuardHost_...`, `TestRun_...` |
| `newServer` | Sets the server's timeouts | `TestNewServer_...` |
| `authConfig` | Reads `OIDC_ISSUER` and `OIDC_KEYS_URL` | `TestAuthConfig_...` |
| `newHandler` | Wires the store (wrapped to [count task operations](sentry.md#metrics)), sign-in, `sentryUser`, handler, routes, `/readyz` check and OpenAPI document (the composition root) | `TestNewHandler_...` |

```mermaid
sequenceDiagram
    participant OS
    participant main
    participant serve
    participant run
    participant newHandler
    participant Server as http.Server

    main->>serve: serve()
    serve->>serve: signal.NotifyContext (Ctrl+C or SIGTERM cancels ctx)
    serve->>serve: requireLoopbackHost, openStore (DATABASE_URL is required)
    serve->>newHandler: newHandler(time.Now, store, authConfig, logger)
    Note over newHandler: NewTaskHandler(repo, now)<br/>Routes(): the ServeMux, behind SignIn.Require, sentryUser and taskCaller<br/>ReadinessHandler.Mount and openapi.Mount wrap the routes
    newHandler-->>serve: http.Handler
    serve->>serve: listenAddr (BIND_HOST, PORT), net.Listen
    serve->>run: run(ctx, listener, handler, logger, requireHost)
    Note over run: wraps it, innermost first, in guardHost (loopback listener or REQUIRE_LOOPBACK_HOST),<br/>sentryMiddleware,<br/>accesslog, logcontext, requestid and safeheaders
    run->>Server: go Serve(listener)
    Note over run: blocks in select until ctx is done or Serve fails
    OS-->>run: Ctrl+C cancels ctx
    run->>Server: Shutdown (waits up to 10s for in-flight requests)
    Server-->>run: Serve returns ErrServerClosed
    run-->>main: nil
```

## One request

The example is `POST /tasks` without an `Idempotency-Key`. With one, the handler calls `AddOnce` instead, which replays the first response to a retry. A named owner is looked up before that call, but the title check and the answer about the owner count only when the key is new ([ADR 0006](adr/0006-idempotency-keys-commit-with-the-task.md)). `openapi.Mount` and `ReadinessHandler.Mount` sit between `guardHost`
and sign-in: they answer `/openapi.yaml` and `/readyz` themselves and pass everything else
on, so they are left out of the diagram. `/readyz` pings the database with a 2-second bound and
answers 200 with no body, or a 503 problem through `problem.Write`; it needs no token.
Everything else goes through `SignIn.Require`, which verifies the token and records the user.
`sentryUser` then gives [Sentry](sentry.md) the user id, and
`UsersHandler.Mount` answers `/users`, and passes the rest to
`taskCaller` in `cmd/api`, which hands the user to `task_management` as its own `Caller`. Every
task route then has the same shape: read the caller, parse the input, call the domain, call the
repository, write a response.

```mermaid
sequenceDiagram
    participant Client
    participant Server as http.Server
    participant Headers as safeheaders.Middleware
    participant ReqID as requestid.Middleware
    participant Log as accesslog.Middleware
    participant SignIn as SignIn.Require
    participant Mux as ServeMux
    participant Handler as TaskHandler.create
    participant Domain as domain
    participant Repo as postgres repository
    participant Fail as fail and problem.Write

    Client->>Server: POST /tasks with bearer token and JSON body
    Note over Server: each request runs on its own goroutine
    Server->>Headers: ServeHTTP(w, r)
    Headers->>Headers: set Cache-Control and X-Content-Type-Options
    Headers->>ReqID: ServeHTTP(w, r)
    ReqID->>ReqID: keep a valid X-Request-ID or generate one, set it on the response and in ctx
    ReqID->>Log: ServeHTTP(w, r), through logcontext.Middleware
    Note over Log,Mux: guardHost (loopback listener or REQUIRE_LOOPBACK_HOST) answers a foreign Host with 421
    Log->>SignIn: ServeHTTP(w, r)
    SignIn->>SignIn: verify the token (401, 403 or 503 end here), record the user, add user_id to the logs
    SignIn->>Mux: sentryUser and taskCaller, then ServeHTTP(w, r)
    alt no route matches
        Mux-->>Client: 404 or 405 as text/plain (handler never runs)
    else route matches
        Mux->>Handler: create(w, r)
        Handler->>Handler: read the Caller from the context
        Handler->>Handler: decodeJSON(body)
        Handler->>Domain: NewAttempt(caller, create, now), ownerFor, NewTitle, then NewTask(title, owner, now)
        Handler->>Repo: Add(ctx, task, attempt)
        Note over Repo: the task and its audit entry are written in one transaction
        alt any step returned an error
            Handler->>Fail: fail(w, r, err)
            Fail->>Fail: errors.Is over problemRules
            Fail-->>Client: Content-Type application/problem+json, status, JSON body
        else success
            Handler-->>Client: Location header, 201, JSON body (writeJSON)
        end
    end
```

Things to notice:

- **Headers before body.** `safeheaders.Middleware` is the outermost wrapper and sets its headers before the mux runs. The
  response writers (`writeJSON`, `problem.Write` in `shared_kernel/problem`) set `Content-Type`, then call
  `WriteHeader`, then write the body. Headers set after `WriteHeader` are ignored.
- **The request id is set before anything can fail.** `requestid.Middleware` sits
  just inside `safeheaders`, outside everything that can answer, so every response has an `X-Request-ID`, even a 421 or a router 404.
  The id travels in `r.Context()`. Log with the `*Context` methods (`slog.ErrorContext(ctx,
  ...)`); a plain `slog.Error` has no context, so it logs without the id.
- **Errors are values, not exceptions.** Each step returns an `error` and the handler
  passes it to `fail`. Nothing unwinds the stack. A handler that forgets to `return` after
  `fail` would keep running and write a second response.
- **`fail` is the only place that maps errors to statuses.** Expected errors match a rule
  in `problemRules`. A request the client cancelled is logged at Info, not treated as a
  fault. Anything else is logged and returned as a generic 500.
- **The mux's own 404 and 405 skip the problem format.** They are plain text, because the
  mux answers them without calling a handler. Only a signed-in caller gets that far: without a
  token, an unknown path is a 401 too.

## Where this differs from ASP.NET

| Here | ASP.NET equivalent |
|---|---|
| `newHandler` and `Routes` | `Program.cs`: service registration and `app.MapGet(...)` |
| `ServeMux` | Endpoint routing |
| `SignIn.Require` | `UseAuthentication` with JWT bearer and a fallback authorization policy |
| `logcontext` | `HttpContext.Items` plus a logging scope; a `context.Context` only flows inward, so it needs a mutable slot |
| `guardHost` | Host Filtering middleware (`AllowedHosts`), limited here to loopback listeners and `REQUIRE_LOOPBACK_HOST` |
| `openapi.Mount` | `app.MapOpenApi()`, except the document is written by hand and embedded in the binary |
| `ReadinessHandler` | `MapHealthChecks("/readyz")` with a database check (`AddDbContextCheck`) |
| `accesslog.Middleware` | `UseHttpLogging` or Serilog's `UseSerilogRequestLogging`, logging at Debug instead of Information |
| `requestid.Middleware` and `requestid.NewLogHandler` | Middleware that sets `HttpContext.TraceIdentifier`, plus a logging scope that adds it to every `ILogger` entry |
| `safeheaders.Middleware` | A middleware registered with `app.Use(...)`, written by hand as a function that wraps a handler |
| `TaskHandler.create` and friends | Minimal API endpoint or controller action |
| `fail` and `problemRules` | `UseExceptionHandler` plus `ProblemDetails`, except nothing throws, so every handler calls it explicitly |
| `run` | `host.RunAsync(token)` with graceful shutdown |
| `ctx` from `signal.NotifyContext` | `CancellationToken` tied to `IHostApplicationLifetime` |
| Goroutine per request | Thread-pool work item per request |
