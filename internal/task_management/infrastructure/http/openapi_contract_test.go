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
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

const specPath = "../../../openapi/openapi.yaml"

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
// against the OpenAPI document. It is served behind requestid.Middleware, as in production,
// because the document promises the X-Request-ID header on every response. A successful request is validated too, which holds the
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

		requestid.Middleware(next).ServeHTTP(rec, r)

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

	// The routes sit behind the sign-in, which is not part of this package, so the
	// document's bearer token requirement is not checked here.
	request := &openapi3filter.RequestValidationInput{
		Request: r, PathParams: pathParams, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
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
		"GET /openapi.yaml":         {"200"},
		"GET /readyz":               {"200", "503"},
		"GET /users":                {"200", "401", "403", "500", "503"},
		"POST /tasks":               {"201", "400", "401", "403", "408", "409", "413", "422", "500", "503"},
		"GET /tasks":                {"200", "400", "401", "403", "500", "503"},
		"GET /tasks/{id}":           {"200", "400", "401", "403", "404", "500", "503"},
		"DELETE /tasks/{id}":        {"204", "400", "401", "403", "404", "500", "503"},
		"POST /tasks/{id}/complete": {"200", "400", "401", "403", "404", "500", "503"},
		"POST /tasks/{id}/reopen":   {"200", "400", "401", "403", "404", "500", "503"},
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

// sharedResponseSchemas are the components that every response body must use. A response
// only has to fit what the document says, so a document that says less always passes; the
// contract tests that read the document directly pin what the responses cannot.
var sharedResponseSchemas = []string{"Task", "User", "Problem"}

func TestOpenAPI_ResponseBodies_UseSharedSchemas(t *testing.T) {
	t.Parallel()
	doc := mustLoadContract(t).doc

	for path, item := range doc.Paths.Map() {
		// The document itself is not task data; internal/openapi checks that response.
		if path == "/openapi.yaml" {
			continue
		}
		for method, operation := range item.Operations() {
			assertBodiesUseSharedSchemas(t, method+" "+path, operation.Responses)
		}
	}
}

// assertBodiesUseSharedSchemas reports every response body of operation that is not one of
// sharedResponseSchemas, or a list of one.
func assertBodiesUseSharedSchemas(t *testing.T, operation string, responses *openapi3.Responses) {
	t.Helper()
	for status, response := range responses.Map() {
		for mediaType, content := range response.Value.Content {
			if !usesComponent(content.Schema, sharedResponseSchemas) {
				t.Errorf("%s: %s %s body is not described by one of %v",
					operation, status, mediaType, sharedResponseSchemas)
			}
		}
	}
}

func TestOpenAPI_ResponseSchemas_AreClosedWithEveryPropertyRequired(t *testing.T) {
	t.Parallel()
	doc := mustLoadContract(t).doc

	for _, name := range sharedResponseSchemas {
		component := doc.Components.Schemas[name]
		if component == nil {
			t.Fatalf("schema %s is not defined", name)
		}
		schema := component.Value
		if !schema.Type.Is("object") || schema.Nullable {
			t.Errorf("%s is not a non-nullable object", name)
		}
		if extra := schema.AdditionalProperties.Has; extra == nil || *extra {
			t.Errorf("%s allows additional properties", name)
		}
		properties := slices.Sorted(maps.Keys(schema.Properties))
		if required := slices.Sorted(slices.Values(schema.Required)); !slices.Equal(required, properties) {
			t.Errorf("%s required = %v, want every property %v", name, required, properties)
		}
	}
}

func TestOpenAPI_CreateTaskResponse_RequiresLocation(t *testing.T) {
	t.Parallel()
	doc := mustLoadContract(t).doc

	tasks := doc.Paths.Value("/tasks")
	if tasks == nil || tasks.Post == nil {
		t.Fatal("POST /tasks is not documented")
	}
	created := tasks.Post.Responses.Status(http.StatusCreated)
	if created == nil {
		t.Fatal("POST /tasks: 201 is not documented")
	}
	location := created.Value.Headers["Location"]
	if location == nil || !location.Value.Required {
		t.Error("POST /tasks: 201 does not require a Location header")
	}
}

// usesComponent reports whether schema, or its item schema for a non-nullable array, is a
// reference to one of the named components. An inline schema could say less than the
// component and the responses would still fit it.
func usesComponent(schema *openapi3.SchemaRef, names []string) bool {
	if schema != nil && schema.Ref == "" && schema.Value.Type.Is("array") &&
		!schema.Value.Nullable && schema.Value.Items != nil {
		schema = schema.Value.Items
	}
	if schema == nil {
		return false
	}
	name, found := strings.CutPrefix(schema.Ref, "#/components/schemas/")

	return found && slices.Contains(names, name)
}

// alternateCase lowercases every other letter of s, starting with the first.
func alternateCase(s string) string {
	mixed := []byte(s)
	for i := 0; i < len(mixed); i += 2 {
		mixed[i] = byte(unicode.ToLower(rune(mixed[i])))
	}

	return string(mixed)
}

func TestOpenAPI_CreateTaskOwnerPattern_MatchesTheOwnerParameter(t *testing.T) {
	t.Parallel()
	components := mustLoadContract(t).doc.Components

	body := components.Schemas["CreateTaskRequest"].Value.Properties["owner_id"].Value.Pattern
	query := components.Parameters["Owner"].Value.Schema.Value.Pattern

	if body != query {
		t.Errorf("owner_id pattern = %q, want the owner parameter's %q", body, query)
	}
}

// Only accepted requests are validated, and the handler tests send canonical ids, so they
// cannot show that the id pattern matches what the domain parses.
func TestOpenAPI_IDPatterns_AnyForm_AcceptWhatTheDomainParses(t *testing.T) {
	t.Parallel()
	parameters := mustLoadContract(t).doc.Components.Parameters

	ids := []struct {
		parameter string
		prefix    string
		parse     func(string) error
	}{
		{"TaskID", "TASK", func(s string) error { _, err := domain.ParseTaskID(s); return err }},
		{"Owner", "USER", func(s string) error { _, err := domain.ParseOwnerID(s); return err }},
	}
	forms := []struct {
		name  string
		form  func(prefix string) string
		valid bool
	}{
		{"canonical", func(p string) string { return p + "-7K2QXM9PZT" }, true},
		{"lowercase", func(p string) string { return strings.ToLower(p + "-7K2QXM9PZT") }, true},
		{"mixed case", func(p string) string { return alternateCase(p + "-7K2QXM9PZT") }, true},
		{"letters read as digits", func(p string) string { return p + "-OoIiLl9PZT" }, true},
		{"letter U", func(p string) string { return p + "-7K2QXM9PZU" }, false},
		{"body too short", func(p string) string { return p + "-7K2QXM9PZ" }, false},
		{"body too long", func(p string) string { return p + "-7K2QXM9PZTT" }, false},
		{"leading junk", func(p string) string { return "X" + p + "-7K2QXM9PZT" }, false},
		{"no dash", func(p string) string { return p + "7K2QXM9PZT" }, false},
		{"another prefix", func(string) string { return "NOPE-7K2QXM9PZT" }, false},
	}

	for _, id := range ids {
		parameter := parameters[id.parameter]
		if parameter == nil || parameter.Value.Schema == nil {
			t.Fatalf("parameter %s is not defined with a schema", id.parameter)
		}
		pattern := regexp.MustCompile(parameter.Value.Schema.Value.Pattern)

		for _, f := range forms {
			t.Run(id.parameter+"/"+f.name, func(t *testing.T) {
				t.Parallel()
				value := f.form(id.prefix)

				documented, parsed := pattern.MatchString(value), id.parse(value) == nil

				if documented != f.valid || parsed != f.valid {
					t.Errorf("%q: pattern matches = %t, domain parses = %t, want both %t",
						value, documented, parsed, f.valid)
				}
			})
		}
	}
}
