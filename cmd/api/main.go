// Command api serves the task-management HTTP API. It is the composition root: the only
// place that wires concrete types together.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/farooq-teqniqly/go-task-api/internal/openapi"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/accesslog"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/logcontext"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/safeheaders"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	taskhttp "github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/http"
	userdomain "github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

const (
	defaultHost       = "127.0.0.1"
	defaultPort       = "8080"
	readHeaderTimeout = 2 * time.Second
	readTimeout       = 5 * time.Second
	writeTimeout      = 10 * time.Second
	idleTimeout       = 30 * time.Second
	shutdownTimeout   = 10 * time.Second
)

// main is the program's entry point, like Program.Main in .NET. It stays tiny on purpose:
// it only turns an error from serve into a log line and a non-zero exit code. Go has no
// exceptions, so an error that reaches here is the only way a failure ends the process.
func main() {
	err := serve()
	if err != nil {
		slog.Error("server stopped", "error", err)
	}
	// Deliver what Sentry has queued; os.Exit would skip a deferred call. Without a DSN
	// there is nothing to send.
	sentry.Flush(sentryFlushTimeout)
	if err != nil {
		os.Exit(1)
	}
}

// serve does the process-level setup that depends on the environment, then hands over to
// run: it arranges for Ctrl+C or SIGTERM to cancel a context, picks the repository with
// openStore (Postgres; DATABASE_URL is required) before it listens,
// and opens the listener on the address from listenAddr. It returns when run does.
// It touches the real environment, so only its rejection of a bad setting is unit-tested; run
// and openStore are the tested seams.
func serve() error {
	level, levelErr := logLevel(os.Getenv)
	slog.SetDefault(newLogger(os.Stderr, level))
	if levelErr != nil {
		slog.Warn("using the default log level", "level", level.String(), "error", levelErr)
	}

	options, _, sentryEnabled, err := sentryOptions(os.Getenv)
	if err != nil {
		return err
	}
	if sentryEnabled {
		if err := sentry.Init(options); err != nil {
			return fmt.Errorf("starting Sentry: %w", err)
		}
		slog.SetDefault(newLogger(os.Stderr, level, sentryHandlers(level)...))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	requireHost, err := requireLoopbackHost(os.Getenv)
	if err != nil {
		return err
	}

	db, closeStore, err := openStore(ctx, os.Getenv, databaseConnectWindow, slog.Default())
	if err != nil {
		return err
	}
	defer closeStore()
	// Deferred after closeStore, as the sampler is, so it stops before the pool closes.
	defer startKeySweeper(ctx, sweepInterval, time.Now, db, slog.Default())()
	if sentryEnabled {
		// Deferred after closeStore, so it stops before the pool closes.
		defer startSampler(ctx, sampleInterval, db.AcquiredConns)()
	}
	handler, err := newHandler(time.Now, db, authConfig(os.Getenv), slog.Default())
	if err != nil {
		return err
	}

	addr := listenAddr(os.Getenv)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}
	slog.Info("listening", "addr", ln.Addr().String())

	return run(ctx, ln, handler, slog.Default(), requireHost)
}

// listenAddr builds the listen address from the BIND_HOST (default 127.0.0.1) and PORT
// (default 8080) environment variables. The default is loopback because there is no TLS:
// whoever can watch the network can take a token and use it, so wider binding has to be asked
// for.
func listenAddr(getenv func(string) string) string {
	host := getenv("BIND_HOST")
	if host == "" {
		host = defaultHost
	}
	port := getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	return net.JoinHostPort(host, port)
}

// requireLoopbackHost reads the REQUIRE_LOOPBACK_HOST environment variable, which keeps
// the Host check of guardHost on when the listener is not on a loopback address. A container
// needs that: it has to listen beyond loopback even when its port is published only on the
// host's loopback. It defaults to false. A value that is not a boolean is an error, so a
// typo cannot silently turn the check off.
func requireLoopbackHost(getenv func(string) string) (bool, error) {
	value := getenv("REQUIRE_LOOPBACK_HOST")
	if value == "" {
		return false, nil
	}
	required, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("reading REQUIRE_LOOPBACK_HOST: %w", err)
	}

	return required, nil
}

// logLevel reads the LOG_LEVEL environment variable (debug, info, warn or error, in any
// case). It defaults to info, also for a value it does not recognize, so a typo cannot
// silence the logs; in that case it also returns an error so the caller can say so. At
// debug, every request is logged.
func logLevel(getenv func(string) string) (slog.Level, error) {
	value := getenv("LOG_LEVEL")
	if value == "" {
		return slog.LevelInfo, nil
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(value)); err != nil {
		return slog.LevelInfo, fmt.Errorf("reading LOG_LEVEL: %w", err)
	}

	return level, nil
}

// store is what the API needs from its database: each context's repository, a way to ask
// whether the database still answers, for /readyz, a way to drop expired idempotency keys, and
// how busy its pool is, for the metrics.
type store interface {
	domain.TaskRepository
	userdomain.UserRepository
	taskhttp.Pinger
	keyDeleter
	AcquiredConns() int32
}

// newHandler is the composition root, like service registration in Program.cs. It passes the
// store and the clock to the task handler, puts sign-in in front of its routes and the user
// list, has sentryUser name the signed-in user to Sentry, and returns them plus the OpenAPI
// document and the /readyz check, which need no token. cfg says which tokens to accept and
// logger receives what sign-in reports. It does the wiring and nothing else, so a test can build the same object graph that production uses.
func newHandler(now func() time.Time, db store, cfg userhttp.Config, logger *slog.Logger) (http.Handler, error) {
	db = meteredStore{db}

	tasks, err := taskhttp.NewTaskHandler(db, userDirectory{users: db}, now)
	if err != nil {
		return nil, fmt.Errorf("creating task handler: %w", err)
	}
	ready, err := taskhttp.NewReadinessHandler(db)
	if err != nil {
		return nil, fmt.Errorf("creating readiness handler: %w", err)
	}
	signIn, err := newSignIn(db, cfg, logger, now)
	if err != nil {
		return nil, err
	}

	users, err := userhttp.NewUsersHandler(db)
	if err != nil {
		return nil, fmt.Errorf("creating users handler: %w", err)
	}

	return openapi.Mount(ready.Mount(signIn.Require(sentryUser(users.Mount(taskCaller(logger, tasks.Routes())))))), nil
}

// newServer returns the HTTP server for handler. A zero http.Server has no timeouts, unlike
// Kestrel, so a slow client could hold a connection open indefinitely without these.
func newServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// guardHost protects the API from DNS rebinding, where a web page points its own
// domain name at 127.0.0.1 so that the browser lets it call this API as its own origin. Such
// a request still names that domain in its Host header, so on a loopback address, or when
// requireLoopbackHost is set, anything but localhost or a loopback IP gets 421. Otherwise a
// wider binding was asked for explicitly and may be reached by any name, so next is returned
// unwrapped.
func guardHost(addr net.Addr, requireLoopbackHost bool, next http.Handler) http.Handler {
	tcp, ok := addr.(*net.TCPAddr)
	if !requireLoopbackHost && (!ok || !tcp.IP.IsLoopback()) {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			http.Error(w, "this server only answers to localhost or a loopback address", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLoopbackHost reports whether a Host header value, with or without a port, names this
// machine.
func isLoopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

// run wraps handler in the safe headers, request id, log context, access log, Sentry and host
// guard, outermost first, and serves requests on ln until ctx is cancelled, then shuts down gracefully: the server
// stops accepting connections and lets in-flight requests finish for up to
// shutdownTimeout. It returns nil after a clean shutdown and an error if serving or
// shutting down fails. ctx plays the role of a CancellationToken, logger receives the access log, and
// requireLoopbackHost is passed to guardHost.
func run(ctx context.Context, ln net.Listener, handler http.Handler, logger *slog.Logger, requireLoopbackHost bool) error {
	// The safe headers are outermost so no response, even a host-guard rejection, lacks them.
	// The request id comes next so a rejection still has an id, and the access log sits
	// inside it so its entries carry that id. The log context is outside the access log too, so
	// that its entries carry what the handlers add.
	srv := newServer(safeheaders.Middleware(requestid.Middleware(logcontext.Middleware(
		accesslog.Middleware(logger, sentryMiddleware(guardHost(ln.Addr(), requireLoopbackHost, handler)))))))
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}

	return nil
}

// newLogger returns the API's logger, which writes text to w and also passes each record to
// the extra handlers.
func newLogger(w io.Writer, level slog.Level, extra ...slog.Handler) *slog.Logger {
	handlers := append([]slog.Handler{slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})}, extra...)

	return slog.New(requestid.NewLogHandler(logcontext.NewLogHandler(slog.NewMultiHandler(handlers...))))
}
