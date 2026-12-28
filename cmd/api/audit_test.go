package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

type auditEntry struct {
	actorID, actorEmail, action, taskID, taskOwnerID, outcome string
	at                                                        time.Time
}

func TestNewHandler_TaskChange_WritesAnAuditEntry(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	owner := tokenFor(t, issuer, "ada", "subscriber")
	admin := tokenFor(t, issuer, "root", "administrator")
	tests := []struct {
		name, method, suffix string
		completed            bool
		status               int
		action               string
	}{
		{"complete", http.MethodPost, "/complete", false, http.StatusOK, "complete"},
		{"complete a done task", http.MethodPost, "/complete", true, http.StatusOK, "complete"},
		{"reopen", http.MethodPost, "/reopen", true, http.StatusOK, "reopen"},
		{"reopen an open task", http.MethodPost, "/reopen", false, http.StatusOK, "reopen"},
		{"delete", http.MethodDelete, "", false, http.StatusNoContent, "delete"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dsn := pg.NewDatabase(t)
			h := handlerOverPostgres(t, dsn, issuer, slog.Default())
			id, ownerID := createTask(t, h, owner)
			if tt.completed {
				send(h, http.MethodPost, "/tasks/"+id+"/complete", bearer(owner), "")
			}
			before := len(auditEntries(t, dsn))

			got := send(h, tt.method, "/tasks/"+id+tt.suffix, bearer(admin), "")

			if got.status != tt.status {
				t.Fatalf("status = %d, want %d; body = %s", got.status, tt.status, got.body)
			}
			entries := auditEntries(t, dsn)[before:]
			want := auditEntry{
				actorID: userIDOf(t, dsn, "root@example.com"), actorEmail: "root@example.com",
				action: tt.action, taskID: id, taskOwnerID: ownerID, outcome: "success", at: testNow(),
			}
			if !slices.Equal(entries, []auditEntry{want}) {
				t.Errorf("audit entries = %+v, want %+v", entries, want)
			}
		})
	}
}

func TestNewHandler_CreateTask_WritesAnAuditEntry(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	dsn := pg.NewDatabase(t)
	h := handlerOverPostgres(t, dsn, issuer, slog.Default())
	_, adaID := createTask(t, h, tokenFor(t, issuer, "ada", "subscriber"))
	admin := tokenFor(t, issuer, "root", "administrator")

	got := send(h, http.MethodPost, "/tasks", bearer(admin), `{"title":"for ada","owner_id":"`+adaID+`"}`)

	if got.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", got.status, got.body)
	}
	entries := auditEntries(t, dsn)
	want := auditEntry{
		actorID: userIDOf(t, dsn, "root@example.com"), actorEmail: "root@example.com",
		action: "create", taskID: createdID(t, got.body),
		taskOwnerID: adaID, outcome: "success", at: testNow(),
	}
	if len(entries) != 2 || entries[1] != want {
		t.Errorf("audit entries = %+v, want ada's create then %+v", entries, want)
	}
}

// Not parallel, nor are its subtests: each replaces the default logger, which the task
// handler reports through.
func TestNewHandler_AuditEntryCannotBeWritten_Returns500AndChangesNothing(t *testing.T) {
	issuer := testsupport.NewIssuer(t)
	token := tokenFor(t, issuer, "ada", "subscriber")
	tests := []struct {
		name, method, suffix, body string
		completed                  bool
		action                     string
		onTask                     bool
	}{
		{"create", http.MethodPost, "", `{"title":"another"}`, false, "create", false},
		{"complete", http.MethodPost, "/complete", "", false, "complete", true},
		{"complete a done task", http.MethodPost, "/complete", "", true, "complete", true},
		{"reopen", http.MethodPost, "/reopen", "", true, "reopen", true},
		{"delete", http.MethodDelete, "", "", false, "delete", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn := pg.NewDatabase(t)
			var logs bytes.Buffer
			logger := newLogger(&logs, slog.LevelInfo)
			h := handlerOverPostgres(t, dsn, issuer, logger)
			id := createTaskInState(t, h, token, tt.completed)
			before := send(h, http.MethodGet, "/tasks", bearer(token), "").body
			exec(t, dsn, "ALTER TABLE task_management.audit_entries ADD CONSTRAINT refuse CHECK (false) NOT VALID")
			// A new task's id is not known in advance, so only its prefix is looked for.
			path, wantTask := "/tasks", "task_id=TASK-"
			if tt.onTask {
				path, wantTask = "/tasks/"+id+tt.suffix, "task_id="+id
			}
			previous := slog.Default()
			t.Cleanup(func() { slog.SetDefault(previous) })
			slog.SetDefault(logger)

			got := send(h, tt.method, path, bearer(token), tt.body)

			if got.status != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500; body = %s", got.status, got.body)
			}
			if after := send(h, http.MethodGet, "/tasks", bearer(token), "").body; after != before {
				t.Errorf("tasks = %s, want them unchanged: %s", after, before)
			}
			assertAuditFailureLogged(t, logs.String(), "action="+tt.action, wantTask)
		})
	}
}

// createTaskInState creates a task and returns its id, having completed it if asked.
func createTaskInState(t *testing.T, h http.Handler, token string, completed bool) string {
	t.Helper()
	id, _ := createTask(t, h, token)
	if completed {
		send(h, http.MethodPost, "/tasks/"+id+"/complete", bearer(token), "")
	}

	return id
}

func assertAuditFailureLogged(t *testing.T, logs string, attributes ...string) {
	t.Helper()
	for _, want := range append(attributes, "level=ERROR") {
		if !strings.Contains(logs, want) {
			t.Errorf("logs = %s, want them to contain %q", logs, want)
		}
	}
	if strings.Contains(logs, "@example.com") {
		t.Errorf("logs = %s, want no email address", logs)
	}
}

func createdID(t *testing.T, body string) string {
	t.Helper()
	var task struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &task); err != nil {
		t.Fatalf("decoding %q: %v", body, err)
	}

	return task.ID
}

func openSQL(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return db
}

func exec(t *testing.T, dsn, statement string) {
	t.Helper()
	if _, err := openSQL(t, dsn).Exec(statement); err != nil {
		t.Fatalf("executing %q: %v", statement, err)
	}
}

// auditEntries reads the audit table directly, as there is no audit API.
func auditEntries(t *testing.T, dsn string) []auditEntry {
	t.Helper()
	rows, err := openSQL(t, dsn).Query("SELECT actor_id, actor_email, action, task_id, task_owner_id, outcome, occurred_at " +
		"FROM task_management.audit_entries ORDER BY id")
	if err != nil {
		t.Fatalf("reading audit entries: %v", err)
	}
	defer rows.Close()

	var entries []auditEntry
	for rows.Next() {
		var e auditEntry
		if err := rows.Scan(&e.actorID, &e.actorEmail, &e.action, &e.taskID, &e.taskOwnerID, &e.outcome, &e.at); err != nil {
			t.Fatalf("scanning audit entry: %v", err)
		}
		e.at = e.at.UTC()
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading audit entries: %v", err)
	}

	return entries
}

func userIDOf(t *testing.T, dsn, email string) string {
	t.Helper()
	var id string
	if err := openSQL(t, dsn).QueryRow("SELECT id FROM user_management.users WHERE email = $1", email).Scan(&id); err != nil {
		t.Fatalf("reading the user id of %s: %v", email, err)
	}

	return id
}
