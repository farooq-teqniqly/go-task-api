package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	taskhttp "github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/http"
)

type pingerFunc func(ctx context.Context) error

func (f pingerFunc) Ping(ctx context.Context) error { return f(ctx) }

var passedThrough = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusTeapot)
})

func newReadiness(t *testing.T, db taskhttp.Pinger) http.Handler {
	t.Helper()

	h, err := taskhttp.NewReadinessHandler(db)
	if err != nil {
		t.Fatalf("NewReadinessHandler() error = %v", err)
	}

	return contractChecked(t, h.Mount(passedThrough))
}

func TestNewReadinessHandler_NilPinger_ReturnsError(t *testing.T) {
	t.Parallel()

	_, err := taskhttp.NewReadinessHandler(nil)

	if !errors.Is(err, taskhttp.ErrPingerRequired) {
		t.Errorf("NewReadinessHandler(nil) error = %v, want ErrPingerRequired", err)
	}
}

func TestReadinessHandler_DatabaseAnswers_Returns200WithNoBody(t *testing.T) {
	t.Parallel()
	h := newReadiness(t, newPostgresRepo(t))

	rec := do(t, h, http.MethodGet, "/readyz", "", "")

	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("GET /readyz = %d with body %q, want 200 with no body", rec.Code, rec.Body)
	}
}

func TestReadinessHandler_PingFails_Returns503Problem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ping pingerFunc
		ctx  func(t *testing.T) context.Context
	}{
		{
			name: "database unreachable",
			ping: func(context.Context) error { return errors.New("connection refused") },
			ctx:  func(*testing.T) context.Context { return context.Background() },
		},
		{
			name: "request context already done",
			ping: func(ctx context.Context) error { return ctx.Err() },
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				t.Cleanup(cancel)
				cancel()

				return ctx
			},
		},
		{
			name: "database hangs",
			ping: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
			ctx:  func(*testing.T) context.Context { return context.Background() },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newReadiness(t, tt.ping)
			req := httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(tt.ctx(t))
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			var body struct {
				Status   int    `json:"status"`
				Instance string `json:"instance"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q is not JSON: %v", rec.Body, err)
			}
			if rec.Code != http.StatusServiceUnavailable || body.Status != 503 || body.Instance != "/readyz" ||
				rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Errorf("GET /readyz = %d %q %+v, want a 503 problem for /readyz", rec.Code,
					rec.Header().Get("Content-Type"), body)
			}
		})
	}
}

func TestReadinessHandler_OtherPaths_PassToNext(t *testing.T) {
	t.Parallel()
	ready, err := taskhttp.NewReadinessHandler(pingerFunc(func(context.Context) error { return nil }))
	if err != nil {
		t.Fatalf("NewReadinessHandler() error = %v", err)
	}

	rec := do(t, ready.Mount(passedThrough), http.MethodGet, "/tasks", ownerA, "")

	if rec.Code != http.StatusTeapot {
		t.Errorf("GET /tasks = %d, want the next handler's %d", rec.Code, http.StatusTeapot)
	}
}

func TestReadinessHandler_PingSucceedsAfterContextDone_Returns503(t *testing.T) {
	t.Parallel()
	h := newReadiness(t, pingerFunc(func(context.Context) error { return nil }))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("GET /readyz = %d, want 503", rec.Code)
	}
}

func TestReadinessHandler_Head_AnswersLikeGet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ping error
		want int
	}{
		{"database answers", nil, http.StatusOK},
		{"database down", errors.New("connection refused"), http.StatusServiceUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ready, err := taskhttp.NewReadinessHandler(pingerFunc(func(context.Context) error { return tt.ping }))
			if err != nil {
				t.Fatalf("NewReadinessHandler() error = %v", err)
			}

			rec := do(t, ready.Mount(passedThrough), http.MethodHead, "/readyz", "", "")

			if rec.Code != tt.want {
				t.Errorf("HEAD /readyz = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestReadinessHandler_UnsupportedMethod_Returns405(t *testing.T) {
	t.Parallel()
	h := newReadiness(t, pingerFunc(func(context.Context) error { return nil }))

	rec := do(t, h, http.MethodPost, "/readyz", "", "")

	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST /readyz = %d with Allow %q, want 405 with Allow GET, HEAD", rec.Code, rec.Header().Get("Allow"))
	}
}
