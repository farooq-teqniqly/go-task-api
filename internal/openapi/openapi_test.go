package openapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/openapi"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func serve(method, target string) *httptest.ResponseRecorder {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	rec := httptest.NewRecorder()
	openapi.Mount(next).ServeHTTP(rec, httptest.NewRequest(method, target, nil))

	return rec
}

func TestMount_Get_ServesTheDocumentAsItDescribesItself(t *testing.T) {
	t.Parallel()
	file, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatalf("reading the document: %v", err)
	}

	rec := serve(http.MethodGet, "/openapi.yaml")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != string(file) {
		t.Error("body differs from openapi.yaml")
	}
	headers := map[string]string{
		"Content-Type":           "application/yaml",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	}
	for name, want := range headers {
		if got := rec.Result().Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	doc, err := openapi3.NewLoader().LoadFromData(rec.Body.Bytes())
	if err != nil {
		t.Fatalf("loading the served document: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("validating the served document: %v", err)
	}
	// A relative server URL holds on whatever host and port serve the document.
	if len(doc.Servers) != 1 || doc.Servers[0].URL != "/" {
		t.Errorf("servers = %v, want only /", doc.Servers)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("building a router: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil)
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("the document does not describe its own route: %v", err)
	}
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Result().Header,
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	response.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		t.Errorf("response does not match the document: %v", err)
	}
}

func TestMount_MethodAndPath_ReturnsStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		method string
		target string
		want   int
		allow  string
	}{
		{"head", http.MethodHead, "/openapi.yaml", http.StatusOK, ""},
		{"post", http.MethodPost, "/openapi.yaml", http.StatusMethodNotAllowed, "GET, HEAD"},
		{"delete", http.MethodDelete, "/openapi.yaml", http.StatusMethodNotAllowed, "GET, HEAD"},
		{"another path", http.MethodGet, "/tasks", http.StatusTeapot, ""},
		{"longer path", http.MethodGet, "/openapi.yaml/x", http.StatusTeapot, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := serve(tt.method, tt.target)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if got := rec.Result().Header.Get("Allow"); got != tt.allow {
				t.Errorf("Allow = %q, want %q", got, tt.allow)
			}
		})
	}
}
