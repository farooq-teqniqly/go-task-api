package http

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"time"
)

const (
	readinessPath = "/readyz"
	// readinessTimeout bounds the ping so a hung database answers 503 instead of leaving the
	// probe to time out; it is longer than Kubernetes' default probe timeout of one second
	// only so a slow but live database is not reported down on a hiccup.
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
// openapi.Mount does: an outer mux would redirect non-canonical paths itself. Any method but
// GET gets 405.
func (h *ReadinessHandler) Mount(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.URL.Path != readinessPath {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != nethttp.MethodGet {
			w.Header().Set("Allow", nethttp.MethodGet)
			nethttp.Error(w, nethttp.StatusText(nethttp.StatusMethodNotAllowed), nethttp.StatusMethodNotAllowed)
			return
		}
		h.ready(w, r)
	})
}

// ready serves GET /readyz. It returns 200 with no body when the database answers a ping
// and 503 as a problem response when it does not, including when the request context is
// done or the ping outlasts readinessTimeout. The cause is logged, never sent.
func (h *ReadinessHandler) ready(w nethttp.ResponseWriter, r *nethttp.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()

	if err := h.db.Ping(ctx); err != nil {
		slog.WarnContext(r.Context(), "database is not ready", "error", err)
		writeProblem(w, r, nethttp.StatusServiceUnavailable, "the database is not reachable")
		return
	}

	w.WriteHeader(nethttp.StatusOK)
}
