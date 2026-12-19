package requestid_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
)

var generatedID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func serve(t *testing.T, header string, set bool) (rec *httptest.ResponseRecorder, seen string) {
	t.Helper()

	h := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen, _ = requestid.FromContext(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	if set {
		req.Header.Set(requestid.Header, header)
	}
	rec = httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	return rec, seen
}

func TestMiddleware_NoHeader_GeneratesIDForHandlerAndResponse(t *testing.T) {
	t.Parallel()

	rec, seen := serve(t, "", false)

	got := rec.Header().Get(requestid.Header)
	if !generatedID.MatchString(got) {
		t.Errorf("response %s = %q, want a generated id", requestid.Header, got)
	}
	if seen != got {
		t.Errorf("id in handler context = %q, want %q (the response id)", seen, got)
	}
}

func TestMiddleware_TwoRequests_GetDifferentIDs(t *testing.T) {
	t.Parallel()

	first, _ := serve(t, "", false)
	second, _ := serve(t, "", false)

	if first.Header().Get(requestid.Header) == second.Header().Get(requestid.Header) {
		t.Error("two requests got the same generated id")
	}
}

func TestMiddleware_ValidInboundID_IsKept(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   string
	}{
		{"uuid", "3f2b8c1e-9d4a-4b7e-8a61-0c5d2e9f7a13"},
		{"every allowed punctuation", "a.b_c-D9"},
		{"single character", "x"},
		{"longest allowed", strings.Repeat("a", 128)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec, seen := serve(t, tt.id, true)

			if got := rec.Header().Get(requestid.Header); got != tt.id {
				t.Errorf("response id = %q, want %q", got, tt.id)
			}
			if seen != tt.id {
				t.Errorf("id in handler context = %q, want %q", seen, tt.id)
			}
		})
	}
}

func TestMiddleware_InvalidInboundID_IsReplaced(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   string
	}{
		{"empty", ""},
		{"too long", strings.Repeat("a", 129)},
		{"space", "has space"},
		{"slash", "a/b"},
		{"semicolon", "id;drop"},
		{"non-ASCII", "café"},
		{"control character", "id\x01"},
		{"log forging", "id\nlevel=ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec, seen := serve(t, tt.id, true)

			got := rec.Header().Get(requestid.Header)
			if !generatedID.MatchString(got) {
				t.Errorf("response id = %q, want a generated id", got)
			}
			if seen != got {
				t.Errorf("id in handler context = %q, want %q", seen, got)
			}
		})
	}
}

func TestFromContext_NoID_ReportsAbsent(t *testing.T) {
	t.Parallel()

	got, ok := requestid.FromContext(context.Background())

	if ok || got != "" {
		t.Errorf("FromContext() = %q, %v; want empty, false", got, ok)
	}
}

func TestNewContext_ID_RoundTrips(t *testing.T) {
	t.Parallel()

	got, ok := requestid.FromContext(requestid.NewContext(context.Background(), "abc"))

	if !ok || got != "abc" {
		t.Errorf("FromContext() = %q, %v; want abc, true", got, ok)
	}
}

func TestLogHandler_ContextWithID_AddsRequestID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"context with id", requestid.NewContext(context.Background(), "abc"), "request_id=abc"},
		{"context without id", context.Background(), ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			logger := slog.New(requestid.NewLogHandler(slog.NewTextHandler(&buf, nil)))

			logger.InfoContext(tt.ctx, "hello", "k", "v")

			out := buf.String()
			if tt.want == "" {
				if strings.Contains(out, "request_id") {
					t.Errorf("output %q has a request_id, want none", out)
				}
				return
			}
			if !strings.Contains(out, tt.want) || !strings.Contains(out, "k=v") {
				t.Errorf("output %q, want it to contain %q and k=v", out, tt.want)
			}
		})
	}
}

func TestLogHandler_WithAttrsAndGroup_StillAddsRequestID(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := slog.New(requestid.NewLogHandler(slog.NewTextHandler(&buf, nil))).With("svc", "api")
	ctx := requestid.NewContext(context.Background(), "abc")

	logger.InfoContext(ctx, "hello")

	out := buf.String()
	if !strings.Contains(out, "svc=api") || !strings.Contains(out, "request_id=abc") {
		t.Errorf("output %q, want svc=api and request_id=abc", out)
	}
}

func TestLogHandler_Enabled_DelegatesToInner(t *testing.T) {
	t.Parallel()
	inner := slog.NewTextHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelWarn})
	h := requestid.NewLogHandler(inner)

	if h.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("Enabled(Info) = true, want false for a Warn-level inner handler")
	}
}
