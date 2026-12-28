package problem_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/problem"
)

func TestWrite_StatusAndDetail_WritesProblemResponse(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()

	problem.Write(rec, httptest.NewRequest(http.MethodGet, "/tasks/a%20b", nil), http.StatusNotFound, "no such task")

	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"no such task","instance":"/tasks/a%20b"}` + "\n"
	if rec.Body.String() != want {
		t.Errorf("body = %s, want %s", rec.Body.String(), want)
	}
}
