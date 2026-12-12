// Command api serves the task-management HTTP API. It is the composition root: the only
// place that wires concrete types together.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	taskhttp "github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/http"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/in_memory"
)

const (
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
	if err := serve(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// serve does the process-level setup that depends on the environment, then hands over to
// run: it arranges for Ctrl+C or SIGTERM to cancel a context, reads the port from the PORT
// environment variable (default 8080) and opens the listener. It returns when run does.
// This part is not unit-tested because it touches the real environment; run is the tested
// seam.
func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return fmt.Errorf("listening on port %s: %w", port, err)
	}
	slog.Info("listening", "addr", ln.Addr().String())

	return run(ctx, ln, time.Now)
}

// newHandler is the composition root, like service registration in Program.cs. It creates
// the in-memory repository, passes it and the clock to the task handler, and returns the
// handler's routes. It does the wiring and nothing else, so a test can build the same
// object graph that production uses.
func newHandler(now func() time.Time) (http.Handler, error) {
	tasks, err := taskhttp.NewTaskHandler(in_memory.NewTaskRepository(), now)
	if err != nil {
		return nil, fmt.Errorf("creating task handler: %w", err)
	}

	return tasks.Routes(), nil
}

// run builds the handler and serves requests on ln until ctx is cancelled, then shuts
// down gracefully: the server stops accepting connections and lets in-flight requests
// finish for up to shutdownTimeout. It returns nil after a clean shutdown and an error if
// serving or shutting down fails. ctx plays the role of a CancellationToken, and now is
// the clock handed to the handler, so tests can fix the time.
func run(ctx context.Context, ln net.Listener, now func() time.Time) error {
	handler, err := newHandler(now)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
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
