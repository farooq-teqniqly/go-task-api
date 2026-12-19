package safeheaders_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/safeheaders"
)

func TestMiddleware_AnyResponse_SetsCacheAndSniffingHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler http.Handler
	}{
		{"handler writes a body", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) })},
		{"handler sets a status", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })},
		{"handler writes nothing", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})},
		{"router 404", http.NotFoundHandler()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()

			safeheaders.Middleware(tt.handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

			got := rec.Result().Header
			if v := got.Get("Cache-Control"); v != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", v)
			}
			if v := got.Get("X-Content-Type-Options"); v != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", v)
			}
		})
	}
}

func TestMiddleware_HandlerSetsOtherHeader_KeepsItAndSafeHeaders(t *testing.T) {
	t.Parallel()
	h := safeheaders.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
	}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	got := rec.Header()
	if v := got.Get("Content-Type"); v != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", v)
	}
	if v := got.Get("Cache-Control"); v != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", v)
	}
	if v := got.Get("X-Content-Type-Options"); v != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", v)
	}
}

func TestMiddleware_HandlerSetsSafeHeader_ReplacesDefault(t *testing.T) {
	t.Parallel()
	h := safeheaders.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
	}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("Cache-Control"); got != "max-age=60" {
		t.Errorf("Cache-Control = %q, want the handler's max-age=60", got)
	}
}
