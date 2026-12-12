package http_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

const specPath = "../../../../docs/openapi.yaml"

type contract struct {
	doc    *openapi3.T
	router routers.Router
}

var loadContract = sync.OnceValues(func() (contract, error) {
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		return contract{}, err
	}
	if err := doc.Validate(context.Background()); err != nil {
		return contract{}, err
	}
	// The router would match the server's host too, which test requests do not carry.
	doc.Servers = nil
	router, err := gorillamux.NewRouter(doc)

	return contract{doc: doc, router: router}, err
})

func mustLoadContract(t testing.TB) contract {
	t.Helper()

	c, err := loadContract()
	if err != nil {
		t.Fatalf("loading %s: %v", specPath, err)
	}

	return c
}

// contractChecked returns next wrapped so that every response it writes is validated
// against the OpenAPI document. A successful request is validated too, which holds the
// documented request schema and parameters to what the handlers accept.
func contractChecked(t testing.TB, next http.Handler) http.Handler {
	t.Helper()
	c := mustLoadContract(t)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent bytes.Buffer
		if r.Body != nil {
			r.Body = io.NopCloser(io.TeeReader(r.Body, &sent))
		}
		rec := httptest.NewRecorder()

		next.ServeHTTP(rec, r)

		c.check(t, r, sent.Bytes(), rec)
		// Result holds the headers as sent. Header also shows ones set too late to reach a
		// client.
		maps.Copy(w.Header(), rec.Result().Header)
		w.WriteHeader(rec.Code)
		if _, err := w.Write(rec.Body.Bytes()); err != nil && rec.Body.Len() > 0 {
			t.Errorf("copying response body: %v", err)
		}
	})
}

func (c contract) check(t testing.TB, r *http.Request, sent []byte, rec *httptest.ResponseRecorder) {
	t.Helper()
	name := r.Method + " " + r.URL.Path

	route, pathParams, err := c.router.FindRoute(r)
	if err != nil {
		if !isMuxRejection(rec) {
			t.Errorf("%s: %d response for a route the spec does not describe: %v", name, rec.Code, err)
		}
		return
	}

	request := &openapi3filter.RequestValidationInput{Request: r, PathParams: pathParams, Route: route}
	if rec.Code < http.StatusMultipleChoices {
		accepted := r.Clone(r.Context())
		accepted.Body = io.NopCloser(bytes.NewReader(sent))
		request.Request = accepted
		if err := openapi3filter.ValidateRequest(r.Context(), request); err != nil {
			t.Errorf("%s: accepted request does not match the spec: %v", name, err)
		}
	}

	// Checked here because kin-openapi accepts 301, 304, 307 and 308 whether or not they
	// are documented.
	documented := route.Operation.Responses.Status(rec.Code)
	if documented == nil {
		t.Errorf("%s: %d response is not documented", name, rec.Code)
		return
	}

	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: request,
		Status:                 rec.Code,
		Header:                 rec.Result().Header,
	}
	response.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		t.Errorf("%s: %d response does not match the spec: %v", name, rec.Code, err)
	}

	// kin-openapi accepts any body for a response that documents no content.
	if len(documented.Value.Content) == 0 && rec.Body.Len() > 0 {
		t.Errorf("%s: %d response has body %q, the spec documents none", name, rec.Code, rec.Body)
	}
}

// isMuxRejection reports whether rec is the mux's own 404 or 405, which are plain text and
// outside the contract.
func isMuxRejection(rec *httptest.ResponseRecorder) bool {
	mediaType, _, err := mime.ParseMediaType(rec.Result().Header.Get("Content-Type"))

	return err == nil && mediaType == "text/plain" &&
		(rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed)
}

// The responses are validated as the other tests run, which cannot notice a route or status
// the spec documents and the API does not have. This pins the documented set.
func TestOpenAPI_Operations_DocumentExactlyTheRoutesAndStatuses(t *testing.T) {
	t.Parallel()
	want := map[string][]string{
		"POST /tasks":               {"201", "400", "401", "408", "413", "500"},
		"GET /tasks":                {"200", "401", "500"},
		"GET /tasks/{id}":           {"200", "400", "401", "404", "500"},
		"DELETE /tasks/{id}":        {"204", "400", "401", "404", "500"},
		"POST /tasks/{id}/complete": {"200", "400", "401", "404", "500"},
		"POST /tasks/{id}/reopen":   {"200", "400", "401", "404", "500"},
	}

	got := map[string][]string{}
	for path, item := range mustLoadContract(t).doc.Paths.Map() {
		for method, operation := range item.Operations() {
			got[method+" "+path] = slices.Sorted(maps.Keys(operation.Responses.Map()))
		}
	}

	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("documented responses = %v, want %v", got, want)
	}
}

// recordingTB keeps the failures the contract check reports instead of failing the test,
// so that a test can assert the check rejects a response.
type recordingTB struct {
	testing.TB
	failures []string
}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestContractChecked_ResponseOutsideTheSpec_ReportsFailure(t *testing.T) {
	t.Parallel()

	const task = `{"id":"TASK-7K2QXM9PZT","title":"x","status":"open","owner_id":"USER-7K2QXM9PZT",` +
		`"created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:04:05Z"}`

	tests := []struct {
		name    string
		method  string
		body    string
		respond func(w http.ResponseWriter)
		want    string
	}{
		{
			name:   "location set after the status",
			method: http.MethodPost,
			body:   `{"title":"x"}`,
			respond: func(w http.ResponseWriter) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				w.Header().Set("Location", "/tasks/TASK-7K2QXM9PZT")
				_, _ = io.WriteString(w, task) // a recorder write does not fail
			},
			want: `"Location" missing`,
		},
		{
			name:   "content type set after the status",
			method: http.MethodGet,
			respond: func(w http.ResponseWriter) {
				w.WriteHeader(http.StatusOK)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, "[]") // a recorder write does not fail
			},
			want: "Content-Type",
		},
		{
			name:   "redirect the spec does not document",
			method: http.MethodGet,
			respond: func(w http.ResponseWriter) {
				w.Header().Set("Location", "/tasks")
				w.WriteHeader(http.StatusTemporaryRedirect)
			},
			want: "307 response is not documented",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			reported := &recordingTB{TB: t}
			h := contractChecked(reported, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// The check validates the request body from what the handler read.
				_, _ = io.Copy(io.Discard, r.Body)
				tt.respond(w)
			}))

			do(t, h, tt.method, "/tasks", ownerA, tt.body)

			if len(reported.failures) != 1 || !strings.Contains(reported.failures[0], tt.want) {
				t.Errorf("failures = %q, want one containing %q", reported.failures, tt.want)
			}
		})
	}
}
