package http_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

func TestNewUsersHandler_NilRepository_ReturnsError(t *testing.T) {
	t.Parallel()

	handler, err := userhttp.NewUsersHandler(nil)

	if !errors.Is(err, userhttp.ErrUserRepositoryRequired) || handler != nil {
		t.Errorf("NewUsersHandler(nil) = %v, %v; want ErrUserRepositoryRequired", handler, err)
	}
}

// Requests here have not been through SignIn, so there is no user in their context.
func TestUsersHandler_Mount_UnsignedRequest_AnswersByRoute(t *testing.T) {
	t.Parallel()
	// None of these requests reaches the repository.
	handler, err := userhttp.NewUsersHandler(struct{ domain.UserRepository }{})
	if err != nil {
		t.Fatalf("NewUsersHandler: %v", err)
	}
	mounted := handler.Mount(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	tests := []struct {
		name, method, target string
		status               int
		allow                string
	}{
		{"another path", http.MethodGet, "/tasks", http.StatusTeapot, ""},
		{"longer path", http.MethodGet, "/users/x", http.StatusTeapot, ""},
		{"another method", http.MethodPost, "/users", http.StatusMethodNotAllowed, "GET, HEAD"},
		{"no user in context", http.MethodGet, "/users", http.StatusInternalServerError, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(context.Background(), tt.method, tt.target, nil)
			rec := httptest.NewRecorder()

			mounted.ServeHTTP(rec, req)

			if rec.Code != tt.status || rec.Header().Get("Allow") != tt.allow {
				t.Errorf("response = %d, Allow %q; want %d, %q", rec.Code, rec.Header().Get("Allow"), tt.status, tt.allow)
			}
		})
	}
}
