package openapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/openapi"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"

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

	rec := httptest.NewRecorder()
	requestid.Middleware(openapi.Mount(http.NotFoundHandler())).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != string(file) {
		t.Error("body differs from openapi.yaml")
	}
	headers := map[string]string{
		"Content-Type":           "application/yaml",
		"Content-Length":         strconv.Itoa(len(file)),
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
	// ValidateRequest accepts an omitted optional parameter or body, so assert the only one
	// declared is the request id, which the wrapping middleware reads.
	if !onlyRequestID(route.PathItem.Parameters) || len(route.Operation.Parameters) != 0 || route.Operation.RequestBody != nil {
		t.Error("the document declares a parameter or body the handler ignores")
	}
	request := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route}
	if err := openapi3filter.ValidateRequest(context.Background(), request); err != nil {
		t.Errorf("a plain GET does not match the document: %v", err)
	}
	// ValidateResponse accepts any body for a response that documents no content.
	ok := route.Operation.Responses.Status(http.StatusOK)
	if ok == nil || ok.Value.Content["application/yaml"] == nil || ok.Value.Content["application/yaml"].Schema == nil {
		t.Error("the document's 200 declares no application/yaml schema")
	}
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: request,
		Status:                 rec.Code,
		Header:                 rec.Result().Header,
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	response.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		t.Errorf("response does not match the document: %v", err)
	}
}

func TestMount_MethodAndPath_ReturnsStatusAndHeaders(t *testing.T) {
	t.Parallel()

	file, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatalf("reading the document: %v", err)
	}
	served := map[string]string{
		"Content-Type":           "application/yaml",
		"Content-Length":         strconv.Itoa(len(file)),
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	}
	refused := map[string]string{
		"Allow":                  "GET, HEAD",
		"Content-Type":           "text/plain; charset=utf-8",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	}
	tests := []struct {
		name    string
		method  string
		target  string
		want    int
		headers map[string]string // a header not listed must be absent
	}{
		{"head", http.MethodHead, "/openapi.yaml", http.StatusOK, served},
		{"post", http.MethodPost, "/openapi.yaml", http.StatusMethodNotAllowed, refused},
		{"delete", http.MethodDelete, "/openapi.yaml", http.StatusMethodNotAllowed, refused},
		{"another path", http.MethodGet, "/tasks", http.StatusTeapot, nil},
		{"longer path", http.MethodGet, "/openapi.yaml/x", http.StatusTeapot, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := serve(tt.method, tt.target)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			for _, name := range []string{"Allow", "Content-Type", "Content-Length", "Cache-Control", "X-Content-Type-Options"} {
				if got := rec.Result().Header.Get(name); got != tt.headers[name] {
					t.Errorf("%s = %q, want %q", name, got, tt.headers[name])
				}
			}
		})
	}
}

func onlyRequestID(params openapi3.Parameters) bool {
	return len(params) == 1 && params[0].Value.Name == requestid.Header && params[0].Value.In == openapi3.ParameterInHeader
}
