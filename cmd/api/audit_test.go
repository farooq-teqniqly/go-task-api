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

func TestNewHandler_Read_WritesAnAuditEntry(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	ada := tokenFor(t, issuer, "ada", "subscriber")
	admin := tokenFor(t, issuer, "root", "administrator")
	dsn := pg.NewDatabase(t)
	h := handlerOverPostgres(t, dsn, issuer, slog.Default())
	id, adaID := createTask(t, h, ada)
	createTask(t, h, ada)
	send(h, http.MethodGet, "/tasks", bearer(admin), "")
	adminID := userIDOf(t, dsn, "root@example.com")
	byAda := auditEntry{actorID: adaID, actorEmail: "ada@example.com", taskOwnerID: adaID, outcome: "success", at: testNow()}
	byAdmin := auditEntry{actorID: adminID, actorEmail: "root@example.com", outcome: "success", at: testNow()}
	tests := []struct {
		name, path, token string
		want              auditEntry
	}{
		{"get own task", "/tasks/" + id, ada, with(byAda, "get", id, adaID)},
		{"get another's task", "/tasks/" + id, admin, with(byAdmin, "get", id, adaID)},
		{"list own tasks", "/tasks", ada, with(byAda, "list", "", adaID)},
		{"list every task", "/tasks", admin, with(byAdmin, "list", "", "")},
		{"list one owner's tasks", "/tasks?owner=" + adaID, admin, with(byAdmin, "list", "", adaID)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := len(auditEntries(t, dsn))

			got := send(h, http.MethodGet, tt.path, bearer(tt.token), "")

			if got.status != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", got.status, got.body)
			}
			assertAdded(t, dsn, before, tt.want)
		})
	}
}

func TestNewHandler_TaskOutOfReach_IsAuditedAndReturns404(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	ada := tokenFor(t, issuer, "ada", "subscriber")
	bob := tokenFor(t, issuer, "bob", "subscriber")
	dsn := pg.NewDatabase(t)
	h := handlerOverPostgres(t, dsn, issuer, slog.Default())
	id, adaID := createTask(t, h, ada)
	send(h, http.MethodGet, "/tasks", bearer(bob), "")
	byBob := auditEntry{actorID: userIDOf(t, dsn, "bob@example.com"), actorEmail: "bob@example.com", at: testNow()}
	const missing = "TASK-7K2QXM9PZT"
	targets := []struct {
		name, taskID, ownerID, outcome string
	}{
		{"another user's task", id, adaID, "refused"},
		{"missing task", missing, "", "not_found"},
	}
	calls := []struct{ method, suffix, action string }{
		{http.MethodGet, "", "get"},
		{http.MethodPost, "/complete", "complete"},
		{http.MethodPost, "/reopen", "reopen"},
		{http.MethodDelete, "", "delete"},
	}

	for _, target := range targets {
		for _, call := range calls {
			t.Run(call.action+" "+target.name, func(t *testing.T) {
				before := len(auditEntries(t, dsn))

				got := send(h, call.method, "/tasks/"+target.taskID+call.suffix, bearer(bob), "")

				if got.status != http.StatusNotFound {
					t.Fatalf("status = %d, want 404; body = %s", got.status, got.body)
				}
				want := with(byBob, call.action, target.taskID, target.ownerID)
				want.outcome = target.outcome
				assertAdded(t, dsn, before, want)
			})
		}
	}
}

func TestNewHandler_NamingAnotherOwner_IsAuditedAsRefused(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	bob := tokenFor(t, issuer, "bob", "subscriber")
	dsn := pg.NewDatabase(t)
	h := handlerOverPostgres(t, dsn, issuer, slog.Default())
	_, adaID := createTask(t, h, tokenFor(t, issuer, "ada", "subscriber"))
	send(h, http.MethodGet, "/tasks", bearer(bob), "")
	byBob := auditEntry{actorID: userIDOf(t, dsn, "bob@example.com"), actorEmail: "bob@example.com", outcome: "refused", at: testNow()}
	const unknown = "USER-8M3RYN0QAV"
	tests := []struct {
		name, method, path, body, action, ownerID string
	}{
		{"create for a known user", http.MethodPost, "/tasks", `{"title":"x","owner_id":"` + adaID + `"}`, "create", adaID},
		{"create for an unknown user", http.MethodPost, "/tasks", `{"title":"x","owner_id":"` + unknown + `"}`, "create", unknown},
		{"list another's tasks", http.MethodGet, "/tasks?owner=" + adaID, "", "list", adaID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := len(auditEntries(t, dsn))

			got := send(h, tt.method, tt.path, bearer(bob), tt.body)

			if got.status != http.StatusForbidden {
				t.Fatalf("status = %d, want 403; body = %s", got.status, got.body)
			}
			assertAdded(t, dsn, before, with(byBob, tt.action, "", tt.ownerID))
		})
	}
}

// Not parallel, nor are its subtests: each replaces the default logger, which the task
// handler reports through.
func TestNewHandler_ReadEntryCannotBeWritten_Returns500WithoutTaskData(t *testing.T) {
	issuer := testsupport.NewIssuer(t)
	ada := tokenFor(t, issuer, "ada", "subscriber")
	bob := tokenFor(t, issuer, "bob", "subscriber")
	dsn := pg.NewDatabase(t)
	var logs bytes.Buffer
	logger := newLogger(&logs, slog.LevelInfo)
	h := handlerOverPostgres(t, dsn, issuer, logger)
	id, adaID := createTask(t, h, ada)
	exec(t, dsn, "ALTER TABLE task_management.audit_entries ADD CONSTRAINT refuse CHECK (false) NOT VALID")
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	slog.SetDefault(logger)
	tests := []struct {
		name, method, path, token, action, taskID string
	}{
		{"get", http.MethodGet, "/tasks/" + id, ada, "get", id},
		{"list", http.MethodGet, "/tasks", ada, "list", ""},
		{"refused get", http.MethodGet, "/tasks/" + id, bob, "get", id},
		{"missing get", http.MethodGet, "/tasks/TASK-7K2QXM9PZT", ada, "get", "TASK-7K2QXM9PZT"},
		{"refused list", http.MethodGet, "/tasks?owner=" + adaID, bob, "list", ""},
		{"missing delete", http.MethodDelete, "/tasks/TASK-7K2QXM9PZT", ada, "delete", "TASK-7K2QXM9PZT"},
		{"missing complete", http.MethodPost, "/tasks/TASK-7K2QXM9PZT/complete", ada, "complete", "TASK-7K2QXM9PZT"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs.Reset()

			got := send(h, tt.method, tt.path, bearer(tt.token), "")

			if got.status != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500; body = %s", got.status, got.body)
			}
			if strings.Contains(got.body, "Buy milk") || strings.Contains(got.body, adaID) {
				t.Errorf("body = %s, want no task data", got.body)
			}
			want := []string{"action=" + tt.action}
			if tt.taskID != "" {
				want = append(want, "task_id="+tt.taskID)
			}
			assertAuditFailureLogged(t, logs.String(), want...)
		})
	}
}

func TestNewHandler_RequestsOutsideTheAudit_WriteNoEntry(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	ada := tokenFor(t, issuer, "ada", "subscriber")
	admin := tokenFor(t, issuer, "root", "administrator")
	dsn := pg.NewDatabase(t)
	h := handlerOverPostgres(t, dsn, issuer, slog.Default())
	expired := issuer.Token(t, map[string]any{"exp": testNow().Add(-time.Hour).Unix()})
	bothRoles := issuer.Token(t, map[string]any{
		"email":        "both@example.com",
		"realm_access": map[string]any{"roles": []string{"subscriber", "administrator"}},
	})
	tests := []struct {
		name, method, path, token, body string
		status                          int
	}{
		{"malformed id", http.MethodGet, "/tasks/nope", ada, "", http.StatusBadRequest},
		{"malformed owner", http.MethodGet, "/tasks?owner=nope", ada, "", http.StatusBadRequest},
		{"unknown parameter", http.MethodGet, "/tasks?sort=title", ada, "", http.StatusBadRequest},
		{"invalid title", http.MethodPost, "/tasks", ada, `{"title":""}`, http.StatusBadRequest},
		{"unknown owner", http.MethodPost, "/tasks", admin, `{"title":"x","owner_id":"USER-8M3RYN0QAV"}`, http.StatusUnprocessableEntity},
		{"list users", http.MethodGet, "/users", admin, "", http.StatusOK},
		{"list users refused", http.MethodGet, "/users", ada, "", http.StatusForbidden},
		{"no token", http.MethodGet, "/tasks", "", "", http.StatusUnauthorized},
		{"expired token", http.MethodGet, "/tasks", expired, "", http.StatusUnauthorized},
		{"both roles", http.MethodGet, "/tasks", bothRoles, "", http.StatusForbidden},
		{"no role", http.MethodGet, "/tasks", tokenFor(t, issuer, "nobody", "other"), "", http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := send(h, tt.method, tt.path, bearer(tt.token), tt.body)

			if got.status != tt.status {
				t.Fatalf("status = %d, want %d; body = %s", got.status, tt.status, got.body)
			}
			assertAdded(t, dsn, 0)
		})
	}
}

// with returns entry for action on the task with taskID owned by ownerID, either of which may
// be empty where the entry has none.
func with(entry auditEntry, action, taskID, ownerID string) auditEntry {
	entry.action, entry.taskID, entry.taskOwnerID = action, taskID, ownerID

	return entry
}

// assertAdded checks that the entries after the first before are exactly want.
func assertAdded(t *testing.T, dsn string, before int, want ...auditEntry) {
	t.Helper()
	if got := auditEntries(t, dsn)[before:]; !slices.Equal(got, want) {
		t.Errorf("audit entries added = %+v, want %+v", got, want)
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
			exec(t, dsn, "ALTER TABLE task_management.audit_entries DROP CONSTRAINT refuse")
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
	rows, err := openSQL(t, dsn).Query("SELECT actor_id, actor_email, action, COALESCE(task_id, ''), COALESCE(task_owner_id, ''), outcome, occurred_at " +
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
