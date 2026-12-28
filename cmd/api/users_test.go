package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	userdomain "github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

type listedUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

func TestNewHandler_ListUsers_AnswersByRole(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default())
	grace := tokenFor(t, issuer, "grace", "subscriber")
	admin := tokenFor(t, issuer, "root", "administrator")
	_, graceID := createTask(t, h, grace)
	_, adminID := createTask(t, h, admin)
	tests := []struct {
		name, token string
		status      int
		users       []listedUser
	}{
		{"subscriber", grace, http.StatusForbidden, nil},
		{"administrator", admin, http.StatusOK,
			[]listedUser{{graceID, "grace@example.com"}, {adminID, "root@example.com"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := sendDocumented(t, h, http.MethodGet, "/users", bearer(tt.token), "")

			if got.status != tt.status {
				t.Fatalf("status = %d, want %d; body = %s", got.status, tt.status, got.body)
			}
			if tt.status != http.StatusOK {
				return
			}
			var users []listedUser
			if err := json.Unmarshal([]byte(got.body), &users); err != nil {
				t.Fatalf("decoding %q: %v", got.body, err)
			}
			if !slices.Equal(users, tt.users) {
				t.Errorf("users = %v, want %v", users, tt.users)
			}
		})
	}
}

func TestNewHandler_CreateTaskForAnOwner_AnswersByRole(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default())
	ada := tokenFor(t, issuer, "ada", "subscriber")
	grace := tokenFor(t, issuer, "grace", "subscriber")
	admin := tokenFor(t, issuer, "root", "administrator")
	_, adaID := createTask(t, h, ada)
	_, graceID := createTask(t, h, grace)
	_, adminID := createTask(t, h, admin)
	const unknown = "USER-7K2QXM9PZT"
	tests := []struct {
		name, token, owner string
		status             int
		wantOwner          string
	}{
		{"administrator names another user", admin, `,"owner_id":"` + graceID + `"`, http.StatusCreated, graceID},
		{"administrator names a user in lowercase", admin, `,"owner_id":"` + strings.ToLower(graceID) + `"`, http.StatusCreated, graceID},
		{"administrator names themself", admin, `,"owner_id":"` + adminID + `"`, http.StatusCreated, adminID},
		{"administrator names no one", admin, "", http.StatusCreated, adminID},
		{"administrator sends a null owner", admin, `,"owner_id":null`, http.StatusCreated, adminID},
		{"administrator names an unknown user", admin, `,"owner_id":"` + unknown + `"`, http.StatusUnprocessableEntity, ""},
		{"administrator sends a malformed owner", admin, `,"owner_id":"grace"`, http.StatusBadRequest, ""},
		{"administrator sends an empty owner", admin, `,"owner_id":""`, http.StatusBadRequest, ""},
		{"subscriber names themself", ada, `,"owner_id":"` + adaID + `"`, http.StatusCreated, adaID},
		{"subscriber names another user", ada, `,"owner_id":"` + graceID + `"`, http.StatusForbidden, ""},
		{"subscriber names an unknown user", ada, `,"owner_id":"` + unknown + `"`, http.StatusForbidden, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := sendDocumented(t, h, http.MethodPost, "/tasks", bearer(tt.token), `{"title":"theirs"`+tt.owner+`}`)

			if got.status != tt.status {
				t.Fatalf("status = %d, want %d; body = %s", got.status, tt.status, got.body)
			}
			if tt.status != http.StatusCreated {
				return
			}
			var task struct {
				OwnerID string `json:"owner_id"`
			}
			if err := json.Unmarshal([]byte(got.body), &task); err != nil {
				t.Fatalf("decoding %q: %v", got.body, err)
			}
			if task.OwnerID != tt.wantOwner {
				t.Errorf("owner_id = %q, want %q", task.OwnerID, tt.wantOwner)
			}
		})
	}
}

// sendDocumented is send, and also checks the response against the OpenAPI document that h
// serves.
func sendDocumented(t *testing.T, h http.Handler, method, path string, headers map[string]string, body string) apiResponse {
	t.Helper()

	served := send(h, http.MethodGet, "/openapi.yaml", nil, "")
	doc, err := openapi3.NewLoader().LoadFromData([]byte(served.body))
	if err != nil {
		t.Fatalf("loading the served document: %v", err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("building a router: %v", err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("%s %s is not documented: %v", method, path, err)
	}
	rec := httptest.NewRecorder()
	requestid.Middleware(h).ServeHTTP(rec, req)

	// kin-openapi's IncludeResponseStatus makes an undocumented status a failure.
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Result().Header,
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	response.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		t.Errorf("%s %s: %d response does not match the document: %v", method, path, rec.Code, err)
	}

	return apiResponse{status: rec.Code, body: rec.Body.String()}
}

// Sign-in records the caller before the list is read, so only a failure of the read itself
// reaches the handler's own error path.
func TestNewHandler_ListUsers_StoreFails_Returns500WithoutDetail(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	db, closeStore, err := openStore(context.Background(), envWith(pg.NewDatabase(t)), 5*time.Second, slog.Default())
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t.Cleanup(closeStore)
	cfg := userhttp.Config{Issuer: issuer.URL, Audience: audience, KeysURL: issuer.KeysURL}
	h, err := newHandler(testNow, failingUserList{db}, cfg, slog.Default())
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	admin := tokenFor(t, issuer, "root", "administrator")

	got := sendDocumented(t, h, http.MethodGet, "/users", bearer(admin), "")

	if got.status != http.StatusInternalServerError || strings.Contains(got.body, "broken") {
		t.Errorf("response = %d %s, want a generic 500", got.status, got.body)
	}
}

type failingUserList struct{ store }

func (failingUserList) ListUsers(context.Context) ([]userdomain.User, error) {
	return nil, errors.New("broken")
}
