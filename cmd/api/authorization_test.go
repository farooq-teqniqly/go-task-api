package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

func TestNewHandler_AnotherUsersTask_AnswersByRole(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default())
	ada := tokenFor(t, issuer, "ada", "subscriber")
	tests := []struct {
		role, method, suffix string
		status               int
	}{
		{"subscriber", http.MethodGet, "", http.StatusNotFound},
		{"subscriber", http.MethodPost, "/complete", http.StatusNotFound},
		{"subscriber", http.MethodPost, "/reopen", http.StatusNotFound},
		{"subscriber", http.MethodDelete, "", http.StatusNotFound},
		{"administrator", http.MethodGet, "", http.StatusOK},
		{"administrator", http.MethodPost, "/complete", http.StatusOK},
		{"administrator", http.MethodPost, "/reopen", http.StatusOK},
		{"administrator", http.MethodDelete, "", http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.role+" "+tt.method+" "+tt.suffix, func(t *testing.T) {
			t.Parallel()
			id, _ := createTask(t, h, ada)
			other := tokenFor(t, issuer, "other-"+tt.role, tt.role)

			got := send(h, tt.method, "/tasks/"+id+tt.suffix, bearer(other), "")

			if got.status != tt.status {
				t.Errorf("status = %d, want %d; body = %s", got.status, tt.status, got.body)
			}
		})
	}
}

func TestNewHandler_ListTasks_AnswersByRole(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	h := handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default())
	ada := tokenFor(t, issuer, "ada", "subscriber")
	grace := tokenFor(t, issuer, "grace", "subscriber")
	admin := tokenFor(t, issuer, "root", "administrator")
	adaTask, adaID := createTask(t, h, ada)
	graceTask, graceID := createTask(t, h, grace)
	tests := []struct {
		name, token, query string
		status             int
		tasks              []string
	}{
		{"subscriber lists their own", ada, "", http.StatusOK, []string{adaTask}},
		{"subscriber names themself", ada, "?owner=" + adaID, http.StatusOK, []string{adaTask}},
		{"subscriber names another", ada, "?owner=" + graceID, http.StatusForbidden, nil},
		{"subscriber names an unknown owner", ada, "?owner=USER-7K2QXM9PZT", http.StatusForbidden, nil},
		{"administrator lists all", admin, "", http.StatusOK, []string{adaTask, graceTask}},
		{"administrator filters by owner", admin, "?owner=" + graceID, http.StatusOK, []string{graceTask}},
		{"administrator filters in lowercase", admin, "?owner=" + strings.ToLower(graceID), http.StatusOK, []string{graceTask}},
		{"administrator filters by an unknown owner", admin, "?owner=USER-7K2QXM9PZT", http.StatusOK, []string{}},
		{"malformed owner", admin, "?owner=grace", http.StatusBadRequest, nil},
		{"empty owner", admin, "?owner=", http.StatusBadRequest, nil},
		{"owner named twice", ada, "?owner=" + adaID + "&owner=" + graceID, http.StatusBadRequest, nil},
		{"filter name in another case", admin, "?Owner=" + graceID, http.StatusBadRequest, nil},
		{"filter name misspelled", admin, "?owner_id=" + graceID, http.StatusBadRequest, nil},
		{"unknown parameter beside owner", admin, "?owner=" + graceID + "&limit=1", http.StatusBadRequest, nil},
		{"malformed query string", admin, "?owner=%zz", http.StatusBadRequest, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := send(h, http.MethodGet, "/tasks"+tt.query, bearer(tt.token), "")

			if got.status != tt.status {
				t.Fatalf("status = %d, want %d; body = %s", got.status, tt.status, got.body)
			}
			if tt.status == http.StatusOK {
				if ids := taskIDs(t, got.body); !slices.Equal(ids, tt.tasks) {
					t.Errorf("tasks = %v, want %v", ids, tt.tasks)
				}
			}
		})
	}
}

func taskIDs(t *testing.T, body string) []string {
	t.Helper()

	var tasks []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &tasks); err != nil {
		t.Fatalf("decoding %q: %v", body, err)
	}
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}

	return ids
}
