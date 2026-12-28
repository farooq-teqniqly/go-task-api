package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/problem"
	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

const usersPath = "/users"

// UsersHandler serves GET /users.
type UsersHandler struct{ users domain.UserRepository }

// NewUsersHandler returns a handler that lists the users in users. It returns
// ErrUserRepositoryRequired if users is nil.
func NewUsersHandler(users domain.UserRepository) (*UsersHandler, error) {
	if users == nil {
		return nil, ErrUserRepositoryRequired
	}

	return &UsersHandler{users: users}, nil
}

// Mount returns a handler that serves /users and passes every other request to next. It acts
// for the User that SignIn.Require put in the request context, so serve it behind that. It
// wraps next instead of registering a route in an outer ServeMux, which would redirect
// non-canonical paths itself. GET and HEAD are answered, as for every GET route; any other
// method gets 405.
func (h *UsersHandler) Mount(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.URL.Path != usersPath {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != nethttp.MethodGet && r.Method != nethttp.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			nethttp.Error(w, nethttp.StatusText(nethttp.StatusMethodNotAllowed), nethttp.StatusMethodNotAllowed)
			return
		}
		h.list(w, r)
	})
}

type userResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// list serves GET and HEAD /users. It returns 200 with every user for an administrator, 401 or
// 403 if sign-in refuses the caller, 403 to a subscriber, 500 on an unexpected failure, and 503
// if the token cannot be checked or the request is cancelled.
func (h *UsersHandler) list(w nethttp.ResponseWriter, r *nethttp.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		slog.ErrorContext(r.Context(), "no signed-in user in the request context")
		problem.Write(w, r, nethttp.StatusInternalServerError, problem.InternalDetail)
		return
	}
	if !caller.Role.IsAdministrator() {
		problem.Write(w, r, nethttp.StatusForbidden, "only an administrator may list users")
		return
	}

	users, err := h.users.ListUsers(r.Context())
	if err != nil {
		listFailed(w, r, err)
		return
	}

	out := make([]userResponse, 0, len(users))
	for _, user := range users {
		out = append(out, userResponse{ID: user.ID().String(), Email: user.Email().String()})
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.WarnContext(r.Context(), "writing response body", "error", err)
	}
}

// listFailed answers a list that the store could not serve. A client that went away ends the
// query too, and that is not a fault of the server.
func listFailed(w nethttp.ResponseWriter, r *nethttp.Request, err error) {
	if errors.Is(err, context.Canceled) && errors.Is(r.Context().Err(), context.Canceled) {
		slog.InfoContext(r.Context(), "request cancelled", "method", r.Method, "path", r.URL.Path)
		problem.Write(w, r, nethttp.StatusServiceUnavailable, "the request was cancelled")
		return
	}
	slog.ErrorContext(r.Context(), "listing users failed", "error", err)
	problem.Write(w, r, nethttp.StatusInternalServerError, problem.InternalDetail)
}
