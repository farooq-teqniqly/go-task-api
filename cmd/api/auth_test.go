package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var userIDPattern = regexp.MustCompile(`^USER-[0-9A-HJKMNP-TV-Z]{10}$`)

type apiResponse struct {
	status int
	body   string
}

func send(t *testing.T, h http.Handler, method, target string, headers map[string]string, body string) apiResponse {
	t.Helper()

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return apiResponse{status: rec.Code, body: rec.Body.String()}
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func createTask(t *testing.T, h http.Handler, token string) (id, ownerID string) {
	t.Helper()

	got := send(t, h, http.MethodPost, "/tasks", bearer(token), `{"title":"mine"}`)
	if got.status != http.StatusCreated {
		t.Fatalf("POST /tasks = %d, want 201; body = %s", got.status, got.body)
	}
	var task struct {
		ID      string `json:"id"`
		OwnerID string `json:"owner_id"`
	}
	if err := json.Unmarshal([]byte(got.body), &task); err != nil {
		t.Fatalf("decoding %q: %v", got.body, err)
	}

	return task.ID, task.OwnerID
}

func TestNewHandler_TaskRoutesWithoutAToken_Return401(t *testing.T) {
	t.Parallel()
	h := postgresHandler(t)
	const path = "/tasks/TASK-7K2QXM9PZT"
	tests := []struct{ method, target string }{
		{http.MethodPost, "/tasks"},
		{http.MethodGet, "/tasks"},
		{http.MethodGet, path},
		{http.MethodDelete, path},
		{http.MethodPost, path + "/complete"},
		{http.MethodPost, path + "/reopen"},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			t.Parallel()

			got := send(t, h, tt.method, tt.target,
				map[string]string{"X-Owner-ID": "USER-7K2QXM9PZT"}, `{"title":"spoofed"}`)

			if got.status != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401; body = %s", got.status, got.body)
			}
		})
	}
}

func TestNewHandler_SignedInUser_OwnsTheTasksTheyCreate(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default())
	ada := tokenFor(t, issuer, "ada", "subscriber")

	_, first := createTask(t, h, ada)
	_, second := createTask(t, h, ada)

	if !userIDPattern.MatchString(first) || first != second {
		t.Errorf("owner ids = %q then %q, want one stable USER- id", first, second)
	}
}

func TestNewHandler_AnotherUsersTask_LooksMissing(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default())
	id, owner := createTask(t, h, tokenFor(t, issuer, "ada", "subscriber"))

	for _, role := range []string{"subscriber", "administrator"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			other := bearer(tokenFor(t, issuer, "other-"+role, role))
			other["X-Owner-ID"] = owner

			got := send(t, h, http.MethodGet, "/tasks/"+id, other, "")
			list := send(t, h, http.MethodGet, "/tasks", other, "")

			if got.status != http.StatusNotFound {
				t.Errorf("GET another's task = %d, want 404", got.status)
			}
			if list.status != http.StatusOK || strings.TrimSpace(list.body) != "[]" {
				t.Errorf("GET /tasks = %d %s, want an empty list", list.status, list.body)
			}
		})
	}
}

func TestRun_AuthenticatedRequests_LogTheUserIDAndNoEmail(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	logs := &syncBuffer{}
	logger := newLogger(logs, slog.LevelDebug)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, logger)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, ln, h, logger, false) }()
	token := tokenFor(t, issuer, "ada", "subscriber")
	client := &http.Client{Timeout: 10 * time.Second}

	var owner string
	for range 2 {
		resp, body := postTask(t, "http://"+ln.Addr().String(), token, "logged")
		var task struct {
			OwnerID string `json:"owner_id"`
		}
		if err := json.Unmarshal(body, &task); err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /tasks = %d %s", resp.StatusCode, body)
		}
		owner = task.OwnerID
	}
	client.CloseIdleConnections()
	cancel()
	if err := <-done; err != nil && err != io.EOF {
		t.Fatalf("run() error = %v", err)
	}

	out := logs.String()
	var created, completed int
	for line := range strings.Lines(out) {
		hasID := strings.Contains(line, "user_id="+owner)
		if strings.Contains(line, `msg="new user recorded"`) && strings.Contains(line, "level=INFO") && hasID {
			created++
		}
		if strings.Contains(line, `msg="request completed"`) && hasID {
			completed++
		}
	}
	if created != 1 || completed != 2 {
		t.Errorf("new-user lines = %d, want 1; access lines with the id = %d, want 2; log:\n%s", created, completed, out)
	}
	if strings.Contains(out, "ada@example.com") {
		t.Errorf("log carries the email:\n%s", out)
	}
}

func TestAuthConfig_Environment_ReturnsIssuerAndKeysURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		env          map[string]string
		issuer, keys string
	}{
		{"defaults to the compose realm", nil, "http://localhost:8081/realms/go-task-api",
			"http://localhost:8081/realms/go-task-api/protocol/openid-connect/certs"},
		{"keys follow the issuer", map[string]string{"OIDC_ISSUER": "https://id.example/realms/r"},
			"https://id.example/realms/r", "https://id.example/realms/r/protocol/openid-connect/certs"},
		{"keys at another address", map[string]string{
			"OIDC_ISSUER": "http://localhost:8081/realms/r", "OIDC_KEYS_URL": "http://keycloak:8080/certs",
		}, "http://localhost:8081/realms/r", "http://keycloak:8080/certs"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := authConfig(func(key string) string { return tt.env[key] })

			if got.Issuer != tt.issuer || got.KeysURL != tt.keys || got.Audience != "go-task-api" {
				t.Errorf("authConfig() = %+v, want issuer %q and keys %q", got, tt.issuer, tt.keys)
			}
		})
	}
}

func TestNewHandler_UserCannotBeRecorded_Returns500AndLogsAnError(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	logs := &syncBuffer{}
	dsn := pg.NewDatabase(t)
	h := handlerOverPostgres(t, dsn, issuer, newLogger(logs, slog.LevelInfo))
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(context.Background(), "DROP TABLE user_management.users"); err != nil {
		t.Fatalf("dropping the users table: %v", err)
	}

	got := send(t, h, http.MethodGet, "/tasks", bearer(tokenFor(t, issuer, "ada", "subscriber")), "")

	if got.status != http.StatusInternalServerError || !strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("status = %d, log = %q; want 500 and an error entry", got.status, logs.String())
	}
}
