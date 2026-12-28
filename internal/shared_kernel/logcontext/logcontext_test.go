package logcontext_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/logcontext"
)

func newLogger(logs *bytes.Buffer) *slog.Logger {
	return slog.New(logcontext.NewLogHandler(slog.NewTextHandler(logs, nil)))
}

// An outer middleware, such as the access log, must see what an inner one adds.
func TestAdd_InAnInnerHandler_ShowsInTheOuterHandlersLog(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logger := newLogger(&logs)
	inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		logcontext.Add(context.WithoutCancel(r.Context()), slog.String("user_id", "USER-1"))
	})
	outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r)
		logger.InfoContext(r.Context(), "done")
	})

	logcontext.Middleware(outer).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if !strings.Contains(logs.String(), "user_id=USER-1") {
		t.Errorf("log = %q, want the added attribute", logs.String())
	}
}

func TestNewLogHandler_DerivedLoggers_KeepAddingAttributes(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		derive func(*slog.Logger) *slog.Logger
		want   string
	}{
		"with":  {func(l *slog.Logger) *slog.Logger { return l.With("a", "b") }, "a=b user_id=USER-1"},
		"group": {func(l *slog.Logger) *slog.Logger { return l.WithGroup("g") }, "g.user_id=USER-1"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			ctx := logcontext.NewContext(context.Background())
			logcontext.Add(ctx, slog.String("user_id", "USER-1"))

			tt.derive(newLogger(&logs)).InfoContext(ctx, "done")

			if !strings.Contains(logs.String(), tt.want) {
				t.Errorf("log = %q, want %q", logs.String(), tt.want)
			}
		})
	}
}

func TestAdd_ContextWithoutASlot_DoesNothing(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := context.Background()

	logcontext.Add(ctx, slog.String("user_id", "USER-1"))
	newLogger(&logs).InfoContext(ctx, "done")

	if strings.Contains(logs.String(), "user_id") {
		t.Errorf("log = %q, want no attribute", logs.String())
	}
}
