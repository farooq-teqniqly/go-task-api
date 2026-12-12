package http_test

import (
	"bytes"
	"context"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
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

func mustLoadContract(t *testing.T) contract {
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
func contractChecked(t *testing.T, next http.Handler) http.Handler {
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
		maps.Copy(w.Header(), rec.Header())
		w.WriteHeader(rec.Code)
		if _, err := w.Write(rec.Body.Bytes()); err != nil && rec.Body.Len() > 0 {
			t.Errorf("copying response body: %v", err)
		}
	})
}

func (c contract) check(t *testing.T, r *http.Request, sent []byte, rec *httptest.ResponseRecorder) {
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

	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: request,
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	response.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		t.Errorf("%s: %d response does not match the spec: %v", name, rec.Code, err)
	}

	// kin-openapi accepts any body for a response that documents no content.
	documented := route.Operation.Responses.Status(rec.Code)
	if documented != nil && len(documented.Value.Content) == 0 && rec.Body.Len() > 0 {
		t.Errorf("%s: %d response has body %q, the spec documents none", name, rec.Code, rec.Body)
	}
}

// isMuxRejection reports whether rec is the mux's own 404 or 405, which are plain text and
// outside the contract.
func isMuxRejection(rec *httptest.ResponseRecorder) bool {
	mediaType, _, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))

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
