package accesslog_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/accesslog"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
)

func newLogger(buf *bytes.Buffer, level slog.Level) *slog.Logger {
	return slog.New(requestid.NewLogHandler(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: level})))
}

func TestMiddleware_Handler_LogsMethodPathStatusAtDebug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus string
	}{
		{"explicit status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) }, "status=201"},
		{"body without WriteHeader is 200", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "x") }, "status=200"},
		{"nothing written is 200", func(http.ResponseWriter, *http.Request) {}, "status=200"},
		{"body then WriteHeader keeps the implicit 200", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "x")
			w.WriteHeader(http.StatusTeapot)
		}, "status=200"},
		{"repeated WriteHeader keeps the first", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			w.WriteHeader(http.StatusTeapot)
		}, "status=201"},
		{"informational status is not final", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusNoContent)
		}, "status=204"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			h := accesslog.Middleware(newLogger(&buf, slog.LevelDebug), tt.handler)
			req := httptest.NewRequest(http.MethodPost, "/tasks?x=1", nil)

			h.ServeHTTP(httptest.NewRecorder(), req)

			out := buf.String()
			for _, want := range []string{"level=DEBUG", "msg=\"request completed\"", "method=POST", "path=/tasks", tt.wantStatus, "duration="} {
				if !strings.Contains(out, want) {
					t.Errorf("log %q does not contain %q", out, want)
				}
			}
			if strings.Contains(out, "x=1") {
				t.Errorf("log %q includes the query string", out)
			}
		})
	}
}

func TestMiddleware_ContextWithRequestID_LogIncludesIt(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	h := requestid.Middleware(accesslog.Middleware(newLogger(&buf, slog.LevelDebug), http.NotFoundHandler()))
	req := httptest.NewRequest(http.MethodGet, "/nope", nil)
	req.Header.Set(requestid.Header, "abc-1")

	h.ServeHTTP(httptest.NewRecorder(), req)

	if out := buf.String(); !strings.Contains(out, "request_id=abc-1") || !strings.Contains(out, "status=404") {
		t.Errorf("log %q, want request_id=abc-1 and status=404", out)
	}
}

func TestMiddleware_InfoLevel_LogsNothing(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	h := accesslog.Middleware(newLogger(&buf, slog.LevelInfo), http.NotFoundHandler())

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if buf.Len() != 0 {
		t.Errorf("log = %q, want nothing at Info level", buf.String())
	}
}

func TestMiddleware_Response_PassesThroughUnchanged(t *testing.T) {
	t.Parallel()
	h := accesslog.Middleware(newLogger(&bytes.Buffer{}, slog.LevelDebug), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Test", "1")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "body")
	}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusAccepted || rec.Body.String() != "body" || rec.Header().Get("X-Test") != "1" {
		t.Errorf("got %d %q %q, want 202, body, X-Test=1", rec.Code, rec.Body, rec.Header().Get("X-Test"))
	}
}

func TestMiddleware_Wrapper_StillSupportsFlush(t *testing.T) {
	t.Parallel()
	var flushErr error
	h := accesslog.Middleware(newLogger(&bytes.Buffer{}, slog.LevelDebug), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flushErr = http.NewResponseController(w).Flush()
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if flushErr != nil {
		t.Errorf("Flush() error = %v, want nil", flushErr)
	}
}

func TestMiddleware_HandlerPanics_StillLogsRequest(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	h := accesslog.Middleware(newLogger(&buf, slog.LevelDebug), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	func() {
		defer func() { _ = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}()

	if out := buf.String(); !strings.Contains(out, "path=/x") || !strings.Contains(out, "status=500") {
		t.Errorf("log %q, want an entry for /x with status=500", out)
	}
}
