package http

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/problem"
)

const (
	readinessPath = "/readyz"
	// readinessTimeout bounds the ping so a hung database answers 503. The readiness probe's
	// timeoutSeconds in deploy/k8s must stay above it, or the kubelet gives up first.
	readinessTimeout = 2 * time.Second
)

// ErrPingerRequired is returned by NewReadinessHandler when the pinger is nil.
var ErrPingerRequired = errors.New("database pinger is required")

// Pinger reports whether the database answers. It is satisfied by the Postgres repository
// and by a connection pool.
type Pinger interface {
	Ping(ctx context.Context) error
}

// ReadinessHandler serves GET /readyz, which tells Kubernetes whether the API can reach its
// database.
type ReadinessHandler struct{ db Pinger }

// NewReadinessHandler returns a handler that checks db. It returns ErrPingerRequired if db
// is nil.
func NewReadinessHandler(db Pinger) (*ReadinessHandler, error) {
	if db == nil {
		return nil, ErrPingerRequired
	}

	return &ReadinessHandler{db: db}, nil
}

// Mount returns a handler that serves /readyz and passes every other request to next. It
// wraps next instead of registering a route in an outer ServeMux for the same reason
// openapi.Mount does: an outer mux would redirect non-canonical paths itself. GET and HEAD are
// answered, as for every GET route; any other method gets 405.
func (h *ReadinessHandler) Mount(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.URL.Path != readinessPath {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != nethttp.MethodGet && r.Method != nethttp.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			nethttp.Error(w, nethttp.StatusText(nethttp.StatusMethodNotAllowed), nethttp.StatusMethodNotAllowed)
			return
		}
		h.ready(w, r)
	})
}

// ready serves GET and HEAD /readyz. It returns 200 with no body when the database answers a ping
// and 503 as a problem response when it does not, including when the request context is
// done or the ping outlasts readinessTimeout. The cause is logged, never sent.
func (h *ReadinessHandler) ready(w nethttp.ResponseWriter, r *nethttp.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()

	// A ping that returns nil after the context ended is not proof the database answers in time.
	err := h.db.Ping(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		slog.WarnContext(r.Context(), "database is not ready", "error", err)
		problem.Write(w, r, nethttp.StatusServiceUnavailable, "the database is not reachable")
		return
	}

	w.WriteHeader(nethttp.StatusOK)
}
