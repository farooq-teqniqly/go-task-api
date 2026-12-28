package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"

	taskhttp "github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/http"
)

const (
	ownerA = "USER-7K2QXM9PZT"
	ownerB = "USER-3F8WGH5NCD"
)

var fixedNow = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

var taskIDPattern = regexp.MustCompile(`^TASK-[0-9A-HJKMNP-TV-Z]{10}$`)

type taskResponse struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	OwnerID   string `json:"owner_id"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()

	return newTestHandlerWithClock(t, func() time.Time { return fixedNow })
}

// newRoutes returns the routes of a handler over repo, with every response checked
// against the OpenAPI document.
func newRoutes(t *testing.T, repo domain.TaskRepository, now func() time.Time) http.Handler {
	t.Helper()

	h, err := taskhttp.NewTaskHandler(repo, knownUsers{}, now)
	if err != nil {
		t.Fatalf("NewTaskHandler() error = %v", err)
	}

	return contractChecked(t, h.Routes())
}

func do(t *testing.T, h http.Handler, method, target, owner, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if owner != "" {
		req = asCaller(t, req, owner)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

// asCaller returns req as the sign-in in front of the routes passes it on for the subscriber
// owner.
func asCaller(t *testing.T, req *http.Request, owner string) *http.Request {
	t.Helper()

	return asRole(t, req, owner, "subscriber")
}

func asAdministrator(t *testing.T, req *http.Request, owner string) *http.Request {
	t.Helper()

	return asRole(t, req, owner, "administrator")
}

func asRole(t *testing.T, req *http.Request, owner, roleName string) *http.Request {
	t.Helper()

	id, err := domain.ParseOwnerID(owner)
	if err != nil {
		t.Fatalf("ParseOwnerID(%q): %v", owner, err)
	}
	role, err := domain.ParseRole(roleName)
	if err != nil {
		t.Fatalf("ParseRole: %v", err)
	}
	email, err := domain.NewEmail("ada@example.com")
	if err != nil {
		t.Fatalf("NewEmail: %v", err)
	}
	caller, err := domain.NewCaller(id, email, role)
	if err != nil {
		t.Fatalf("NewCaller: %v", err)
	}

	return req.WithContext(taskhttp.NewContext(req.Context(), caller))
}

func decodeTask(t *testing.T, rec *httptest.ResponseRecorder) taskResponse {
	t.Helper()

	var got taskResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding body %q: %v", rec.Body.String(), err)
	}

	return got
}

func TestTaskHandler_Create_ValidRequest_ReturnsCreatedTask(t *testing.T) {
	t.Parallel()
	// A clock outside UTC with a fraction of a second shows that the response converts
	// timestamps to UTC without cutting them to whole seconds.
	now := fixedNow.Add(123456789 * time.Nanosecond).In(time.FixedZone("UTC-5", -5*60*60))
	h := newTestHandlerWithClock(t, func() time.Time { return now })

	rec := do(t, h, http.MethodPost, "/tasks", ownerA, `{"title":"  Write the handler  "}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	got := decodeTask(t, rec)
	if !taskIDPattern.MatchString(got.ID) {
		t.Errorf("id = %q, want TASK-<10 base32 chars>", got.ID)
	}
	if loc := rec.Header().Get("Location"); loc != "/tasks/"+got.ID {
		t.Errorf("Location = %q, want %q", loc, "/tasks/"+got.ID)
	}
	want := taskResponse{
		ID:        got.ID,
		Title:     "Write the handler",
		Status:    "open",
		OwnerID:   ownerA,
		CreatedAt: "2026-01-02T03:04:05.123456Z",
		UpdatedAt: "2026-01-02T03:04:05.123456Z",
	}
	if got != want {
		t.Errorf("body = %+v, want %+v", got, want)
	}
}

type problemResponse struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail"`
	Instance string `json:"instance"`
}

func assertProblem(t *testing.T, rec *httptest.ResponseRecorder, want problemResponse) {
	t.Helper()

	if rec.Code != want.Status {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, want.Status, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}
	var got problemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding body %q: %v", rec.Body.String(), err)
	}
	if got != want {
		t.Errorf("problem = %+v, want %+v", got, want)
	}
}

func TestTaskHandler_Create_InvalidRequest_ReturnsProblem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		owner string
		body  string
		want  problemResponse
	}{
		{
			name:  "body is not json",
			owner: ownerA,
			body:  `{"title":`,
			want: problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
				Detail: "request body must be a JSON object with a title", Instance: "/tasks"},
		},
		{
			name:  "unknown field",
			owner: ownerA,
			body:  `{"title":"x","status":"done"}`,
			want: problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
				Detail: "request body must be a JSON object with a title", Instance: "/tasks"},
		},
		{
			name:  "blank title",
			owner: ownerA,
			body:  `{"title":"   "}`,
			want: problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
				Detail: "title is required", Instance: "/tasks"},
		},
		{
			name:  "title too long",
			owner: ownerA,
			body:  `{"title":"` + strings.Repeat("a", 151) + `"}`,
			want: problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
				Detail: "title is too long", Instance: "/tasks"},
		},
		{
			name:  "title with control character",
			owner: ownerA,
			body:  `{"title":"a\u0007b"}`,
			want: problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
				Detail: "title contains invalid characters", Instance: "/tasks"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)

			rec := do(t, h, http.MethodPost, "/tasks", tt.owner, tt.body)

			assertProblem(t, rec, tt.want)
		})
	}
}

const missingTaskID = "TASK-0000000000"

func createTask(t *testing.T, h http.Handler, owner, title string) taskResponse {
	t.Helper()

	rec := do(t, h, http.MethodPost, "/tasks", owner, `{"title":"`+title+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("creating task: status = %d, body = %s", rec.Code, rec.Body)
	}

	return decodeTask(t, rec)
}

func TestTaskHandler_Get_ExistingTask_ReturnsTask(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	created := createTask(t, h, ownerA, "Find me")

	rec := do(t, h, http.MethodGet, "/tasks/"+created.ID, ownerA, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := decodeTask(t, rec); got != created {
		t.Errorf("body = %+v, want %+v", got, created)
	}
}

func TestTaskHandler_Get_Failure_ReturnsProblem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		owner  string
		target func(created taskResponse) string
		want   func(target string) problemResponse
	}{
		{
			name:   "missing task",
			owner:  ownerA,
			target: func(taskResponse) string { return "/tasks/" + missingTaskID },
			want: func(target string) problemResponse {
				return problemResponse{Type: "about:blank", Title: "Not Found", Status: 404,
					Detail: "task not found", Instance: target}
			},
		},
		{
			name:   "another owner's task",
			owner:  ownerB,
			target: func(c taskResponse) string { return "/tasks/" + c.ID },
			want: func(target string) problemResponse {
				return problemResponse{Type: "about:blank", Title: "Not Found", Status: 404,
					Detail: "task not found", Instance: target}
			},
		},
		{
			name:   "malformed id",
			owner:  ownerA,
			target: func(taskResponse) string { return "/tasks/not-an-id" },
			want: func(target string) problemResponse {
				return problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
					Detail: "invalid task id", Instance: target}
			},
		},
		{
			name:   "escaped characters stay escaped in instance",
			owner:  ownerA,
			target: func(taskResponse) string { return "/tasks/a%20b%3Fc%23d" },
			want: func(target string) problemResponse {
				return problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
					Detail: "invalid task id", Instance: target}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			created := createTask(t, h, ownerA, "Mine")
			target := tt.target(created)

			rec := do(t, h, http.MethodGet, target, tt.owner, "")

			assertProblem(t, rec, tt.want(target))
		})
	}
}

func TestTaskHandler_List_Scenarios_ReturnsOwnersTasksInOrder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(t *testing.T, h http.Handler) []taskResponse
		owner string
	}{
		{
			name:  "no tasks",
			setup: func(*testing.T, http.Handler) []taskResponse { return []taskResponse{} },
			owner: ownerA,
		},
		{
			name: "several tasks in creation order",
			setup: func(t *testing.T, h http.Handler) []taskResponse {
				return []taskResponse{
					createTask(t, h, ownerA, "first"),
					createTask(t, h, ownerA, "second"),
				}
			},
			owner: ownerA,
		},
		{
			name: "another owner's tasks are excluded",
			setup: func(t *testing.T, h http.Handler) []taskResponse {
				createTask(t, h, ownerB, "not yours")
				return []taskResponse{createTask(t, h, ownerA, "yours")}
			},
			owner: ownerA,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			want := tt.setup(t, h)

			rec := do(t, h, http.MethodGet, "/tasks", tt.owner, "")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body)
			}
			var got []taskResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decoding body %q: %v", rec.Body.String(), err)
			}
			if got == nil || !slices.Equal(got, want) {
				t.Errorf("body = %s, want %+v", rec.Body, want)
			}
		})
	}
}

// Only a wiring fault can get a request here without a caller.
func TestTaskHandler_Routes_NoCaller_Return500(t *testing.T) {
	t.Parallel()
	const path = "/tasks/TASK-7K2QXM9PZT"
	tests := []struct{ method, target, body string }{
		{http.MethodPost, "/tasks", `{"title":"x"}`},
		{http.MethodGet, "/tasks", ""},
		{http.MethodGet, path, ""},
		{http.MethodDelete, path, ""},
		{http.MethodPost, path + "/complete", ""},
		{http.MethodPost, path + "/reopen", ""},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)

			rec := do(t, h, tt.method, tt.target, "", tt.body)

			assertProblem(t, rec, problemResponse{
				Type: "about:blank", Title: "Internal Server Error", Status: 500,
				Detail: "an unexpected error occurred", Instance: tt.target,
			})
		})
	}
}

func newTestHandlerWithClock(t *testing.T, now func() time.Time) http.Handler {
	t.Helper()

	return newRoutes(t, newPostgresRepo(t), now)
}

func TestTaskHandler_Transition_Scenarios_ReturnsUpdatedTask(t *testing.T) {
	t.Parallel()
	later := fixedNow.Add(time.Hour)

	tests := []struct {
		name          string
		completeFirst bool
		action        string
		wantStatus    string
		wantUpdatedAt string
	}{
		{"complete an open task", false, "complete", "done", "2026-01-02T04:04:05Z"},
		{"complete a done task again", true, "complete", "done", "2026-01-02T03:04:05Z"},
		{"reopen a done task", true, "reopen", "open", "2026-01-02T04:04:05Z"},
		{"reopen an open task", false, "reopen", "open", "2026-01-02T03:04:05Z"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			now := fixedNow
			h := newTestHandlerWithClock(t, func() time.Time { return now })
			created := createTask(t, h, ownerA, "Move me")
			if tt.completeFirst {
				do(t, h, http.MethodPost, "/tasks/"+created.ID+"/complete", ownerA, "")
			}
			now = later

			rec := do(t, h, http.MethodPost, "/tasks/"+created.ID+"/"+tt.action, ownerA, "")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body)
			}
			want := created
			want.Status = tt.wantStatus
			want.UpdatedAt = tt.wantUpdatedAt
			if got := decodeTask(t, rec); got != want {
				t.Errorf("body = %+v, want %+v", got, want)
			}
			if stored := decodeTask(t, do(t, h, http.MethodGet, "/tasks/"+created.ID, ownerA, "")); stored != want {
				t.Errorf("stored task = %+v, want %+v", stored, want)
			}
		})
	}
}

func TestTaskHandler_Transition_Failure_ReturnsProblem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		owner      string
		idOverride string
		wantStatus int
		wantDetail string
	}{
		{"missing task", ownerA, missingTaskID, 404, "task not found"},
		{"another owner's task", ownerB, "", 404, "task not found"},
		{"malformed id", ownerA, "not-an-id", 400, "invalid task id"},
	}

	for _, action := range []string{"complete", "reopen"} {
		for _, tt := range tests {
			t.Run(action+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				h := newTestHandler(t)
				id := createTask(t, h, ownerA, "Mine").ID
				if tt.idOverride != "" {
					id = tt.idOverride
				}
				target := "/tasks/" + id + "/" + action

				rec := do(t, h, http.MethodPost, target, tt.owner, "")

				assertProblem(t, rec, problemResponse{
					Type: "about:blank", Title: http.StatusText(tt.wantStatus), Status: tt.wantStatus,
					Detail: tt.wantDetail, Instance: target,
				})
			})
		}
	}
}

func TestTaskHandler_Delete_ExistingTask_ReturnsNoContentAndRemovesTask(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	created := createTask(t, h, ownerA, "Delete me")

	rec := do(t, h, http.MethodDelete, "/tasks/"+created.ID, ownerA, "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "" {
		t.Errorf("Content-Type = %q, want none", got)
	}
	if after := do(t, h, http.MethodGet, "/tasks/"+created.ID, ownerA, ""); after.Code != http.StatusNotFound {
		t.Errorf("GET after delete: status = %d, want 404", after.Code)
	}
}

func TestTaskHandler_Delete_Failure_ReturnsProblem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		owner      string
		idOverride string
		wantStatus int
		wantDetail string
	}{
		{"missing task", ownerA, missingTaskID, 404, "task not found"},
		{"another owner's task", ownerB, "", 404, "task not found"},
		{"malformed id", ownerA, "not-an-id", 400, "invalid task id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			id := createTask(t, h, ownerA, "Mine").ID
			if tt.idOverride != "" {
				id = tt.idOverride
			}
			target := "/tasks/" + id

			rec := do(t, h, http.MethodDelete, target, tt.owner, "")

			assertProblem(t, rec, problemResponse{
				Type: "about:blank", Title: http.StatusText(tt.wantStatus), Status: tt.wantStatus,
				Detail: tt.wantDetail, Instance: target,
			})
		})
	}
}

// overlappingRepository runs afterGet once, between a request's load and its next step, so
// a test can interleave a second request at that point.
type overlappingRepository struct {
	domain.TaskRepository
	afterGet func()
}

func (r *overlappingRepository) GetForChange(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	task, err := r.TaskRepository.GetForChange(ctx, scope, id, attempt)
	if hook := r.afterGet; hook != nil {
		r.afterGet = nil
		hook()
	}

	return task, err
}

func TestTaskHandler_Transition_NoOpOverlappingChange_KeepsTheChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		completeFirst bool
		noOp          string
		change        string
		wantStatus    string
	}{
		{"reopen overlapping a complete", false, "reopen", "complete", "done"},
		{"complete overlapping a reopen", true, "complete", "reopen", "open"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			now := fixedNow
			repo := &overlappingRepository{TaskRepository: newPostgresRepo(t)}
			h := newRoutes(t, repo, func() time.Time { return now })
			target := "/tasks/" + createTask(t, h, ownerA, "Race me").ID
			if tt.completeFirst {
				do(t, h, http.MethodPost, target+"/complete", ownerA, "")
			}
			repo.afterGet = func() {
				now = fixedNow.Add(time.Hour)
				do(t, h, http.MethodPost, target+"/"+tt.change, ownerA, "")
			}

			do(t, h, http.MethodPost, target+"/"+tt.noOp, ownerA, "")

			stored := decodeTask(t, do(t, h, http.MethodGet, target, ownerA, ""))
			if stored.Status != tt.wantStatus || stored.UpdatedAt != "2026-01-02T04:04:05Z" {
				t.Errorf("stored status, updated_at = %q, %q; want %q, 2026-01-02T04:04:05Z",
					stored.Status, stored.UpdatedAt, tt.wantStatus)
			}
		})
	}
}

// failingRepository returns the configured error from a method and otherwise behaves like
// the repository it wraps.
type failingRepository struct {
	domain.TaskRepository
	addErr, getErr, listErr, saveErr, deleteErr, recordErr error
}

func (r *failingRepository) Add(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if r.addErr != nil {
		return r.addErr
	}
	return r.TaskRepository.Add(ctx, task, attempt)
}

func (r *failingRepository) GetByID(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	if r.getErr != nil {
		return nil, r.getErr
	}
	return r.TaskRepository.GetByID(ctx, scope, id, attempt)
}

func (r *failingRepository) GetForChange(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	if r.getErr != nil {
		return nil, r.getErr
	}
	return r.TaskRepository.GetForChange(ctx, scope, id, attempt)
}

func (r *failingRepository) Delete(ctx context.Context, scope domain.Scope, id domain.TaskID, attempt domain.Attempt) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	return r.TaskRepository.Delete(ctx, scope, id, attempt)
}

func (r *failingRepository) List(ctx context.Context, scope domain.Scope, attempt domain.Attempt) ([]*domain.Task, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.TaskRepository.List(ctx, scope, attempt)
}

func (r *failingRepository) Save(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	return r.TaskRepository.Save(ctx, task, attempt)
}

func (r *failingRepository) RecordAttempt(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if r.recordErr != nil {
		return r.recordErr
	}
	return r.TaskRepository.RecordAttempt(ctx, task, attempt)
}

func TestTaskHandler_UnexpectedFailure_ReturnsGeneric500WithoutLeaking(t *testing.T) {
	t.Parallel()

	const secret = "secret connection string"
	failure := errors.New(secret)
	working := func() time.Time { return fixedNow }

	tests := []struct {
		name   string
		repo   failingRepository
		clock  func() time.Time
		method string
		// suffix follows /tasks; {id} is replaced by the id of a stored task.
		suffix        string
		completeFirst bool
		leaked        string
	}{
		{name: "add fails", repo: failingRepository{addErr: failure},
			method: http.MethodPost, leaked: secret},
		{name: "duplicate id", repo: failingRepository{addErr: domain.ErrDuplicateTask},
			method: http.MethodPost, leaked: domain.ErrDuplicateTask.Error()},
		{name: "clock returns the zero time", clock: func() time.Time { return time.Time{} },
			method: http.MethodPost, leaked: domain.ErrCreatedAtRequired.Error()},
		{name: "list fails", repo: failingRepository{listErr: failure},
			method: http.MethodGet, leaked: secret},
		{name: "get fails", repo: failingRepository{getErr: failure},
			method: http.MethodGet, suffix: "/{id}", leaked: secret},
		{name: "delete fails", repo: failingRepository{deleteErr: failure},
			method: http.MethodDelete, suffix: "/{id}", leaked: secret},
		{name: "save fails on complete", repo: failingRepository{saveErr: failure},
			method: http.MethodPost, suffix: "/{id}/complete", leaked: secret},
		{name: "record fails on an unchanged task", repo: failingRepository{recordErr: failure},
			method: http.MethodPost, suffix: "/{id}/reopen", leaked: secret},
		{name: "save fails on reopen", repo: failingRepository{saveErr: failure},
			method: http.MethodPost, suffix: "/{id}/reopen", completeFirst: true, leaked: secret},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stored := newPostgresRepo(t)
			id := seedTask(t, stored, tt.completeFirst)
			clock := working
			if tt.clock != nil {
				clock = tt.clock
			}
			repo := tt.repo
			repo.TaskRepository = stored
			h := newRoutes(t, &repo, clock)
			target := "/tasks" + strings.Replace(tt.suffix, "{id}", id, 1)

			rec := do(t, h, tt.method, target, ownerA, `{"title":"x"}`)

			assertProblem(t, rec, problemResponse{
				Type: "about:blank", Title: "Internal Server Error", Status: 500,
				Detail: "an unexpected error occurred", Instance: target,
			})
			if strings.Contains(rec.Body.String(), tt.leaked) {
				t.Errorf("body %q leaks the underlying error", rec.Body)
			}
		})
	}
}

// seedTask stores a task for ownerA through the handler and returns its id.
func seedTask(t *testing.T, repo domain.TaskRepository, completed bool) string {
	t.Helper()

	routes := newRoutes(t, repo, func() time.Time { return fixedNow })
	id := createTask(t, routes, ownerA, "Seeded").ID
	if completed {
		do(t, routes, http.MethodPost, "/tasks/"+id+"/complete", ownerA, "")
	}

	return id
}

// Not parallel: it swaps the process-wide default logger.
func TestTaskHandler_CancelledRequest_ReturnsServiceUnavailableWithoutErrorLog(t *testing.T) {
	tests := []struct {
		name   string
		method string
		body   io.Reader
	}{
		{"before the repository call", http.MethodGet, nil},
		// The server cancels the request context when a read from the connection fails.
		{"connection lost during the upload", http.MethodPost, iotest.ErrReader(io.ErrUnexpectedEOF)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			// Unchecked: the client that would read this 503 is gone, so the spec omits it.
			taskHandler, err := taskhttp.NewTaskHandler(newPostgresRepo(t), knownUsers{}, func() time.Time { return fixedNow })
			if err != nil {
				t.Fatalf("NewTaskHandler() error = %v", err)
			}
			h := taskHandler.Routes()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			req := httptest.NewRequestWithContext(ctx, tt.method, "/tasks", tt.body)
			req = asCaller(t, req, ownerA)
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			assertProblem(t, rec, problemResponse{
				Type: "about:blank", Title: "Service Unavailable", Status: 503,
				Detail: "the request was cancelled", Instance: "/tasks",
			})
			if got := logs.String(); !strings.Contains(got, "level=INFO") || strings.Contains(got, "level=ERROR") {
				t.Errorf("logs = %q, want an INFO entry and no ERROR entry", got)
			}
		})
	}
}

func TestNewTaskHandler_MissingDependency_ReturnsError(t *testing.T) {
	t.Parallel()
	clock := func() time.Time { return fixedNow }

	tests := []struct {
		name  string
		repo  domain.TaskRepository
		users domain.UserDirectory
		clock func() time.Time
		want  error
	}{
		{"nil repository", nil, knownUsers{}, clock, taskhttp.ErrRepositoryRequired},
		{"nil user directory", newPostgresRepo(t), nil, clock, taskhttp.ErrUserDirectoryRequired},
		{"nil clock", newPostgresRepo(t), knownUsers{}, nil, taskhttp.ErrClockRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := taskhttp.NewTaskHandler(tt.repo, tt.users, tt.clock)

			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

// knownUsers is a UserDirectory that knows everyone, or fails with err.
type knownUsers struct{ err error }

func (u knownUsers) IsKnown(context.Context, domain.OwnerID) (bool, error) {
	return u.err == nil, u.err
}

type timingOutBody struct{}

func (timingOutBody) Read([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

var _ io.Reader = timingOutBody{}

func TestTaskHandler_Create_UnusualButValidText_KeepsTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want string
	}{
		{"surrogate pair escape", `{"title":"\ud83d\ude00"}`, "\U0001F600"},
		{"literal replacement character", "{\"title\":\"a\uFFFDb\"}", "a\uFFFDb"},
		{"escaped backslash before u", `{"title":"a\\ud800"}`, `a\ud800`},
		{"ordinary escape", `{"title":"caf\u00e9"}`, "caf\u00e9"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)

			rec := do(t, h, http.MethodPost, "/tasks", ownerA, tt.body)

			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body)
			}
			if got := decodeTask(t, rec).Title; got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTaskHandler_Create_RejectedBody_ReturnsProblemAndStoresNothing(t *testing.T) {
	t.Parallel()

	const valid = `{"title":"a"}`
	badBody := problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
		Detail: "request body must be a JSON object with a title", Instance: "/tasks"}
	tooLarge := problemResponse{Type: "about:blank", Title: "Request Entity Too Large", Status: 413,
		Detail: "request body is too large", Instance: "/tasks"}
	timedOut := problemResponse{Type: "about:blank", Title: "Request Timeout", Status: 408,
		Detail: "timed out reading the request body", Instance: "/tasks"}
	badText := problemResponse{Type: "about:blank", Title: "Bad Request", Status: 400,
		Detail: "request body must be valid UTF-8 text", Instance: "/tasks"}
	text := func(s string) func() io.Reader {
		return func() io.Reader { return strings.NewReader(s) }
	}

	tests := []struct {
		name string
		body func() io.Reader
		want problemResponse
	}{
		{"second value", text(valid + `{"title":"b"}`), badBody},
		{"trailing garbage", text(valid + "garbage"), badBody},
		{"stray closing brace", text(valid + "}"), badBody},
		{"value over the limit", text(`{"title":"` + strings.Repeat("a", 5000) + `"}`), tooLarge},
		{"padding over the limit after the value", text(valid + strings.Repeat(" ", 5000)), tooLarge},
		{"invalid utf-8 byte", text("{\"title\":\"a\xffb\"}"), badText},
		{"lone high surrogate escape", text(`{"title":"a\ud800b"}`), badText},
		{"lone low surrogate escape", text(`{"title":"a\udc00b"}`), badText},
		{"reversed surrogate pair", text(`{"title":"\udc00\ud800"}`), badText},
		{"high surrogate at the end", text(`{"title":"a\ud800"}`), badText},
		{"connection cut mid-body",
			func() io.Reader { return iotest.ErrReader(io.ErrUnexpectedEOF) }, badBody},
		{"read times out", func() io.Reader { return timingOutBody{} }, timedOut},
		{"read times out after the value",
			func() io.Reader { return io.MultiReader(strings.NewReader(valid), timingOutBody{}) }, timedOut},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			req := httptest.NewRequest(http.MethodPost, "/tasks", tt.body())
			req = asCaller(t, req, ownerA)
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			assertProblem(t, rec, tt.want)
			if list := do(t, h, http.MethodGet, "/tasks", ownerA, ""); strings.TrimSpace(list.Body.String()) != "[]" {
				t.Errorf("tasks after rejected create = %s, want []", list.Body)
			}
		})
	}
}

func TestTaskHandler_Create_UserDirectoryFails_Returns500AndStoresNothing(t *testing.T) {
	t.Parallel()
	repo := newPostgresRepo(t)
	failing := knownUsers{err: errors.New("directory is down")}
	h, err := taskhttp.NewTaskHandler(repo, failing, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("NewTaskHandler() error = %v", err)
	}
	checked := contractChecked(t, h.Routes())
	req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"a","owner_id":"`+ownerB+`"}`))
	req = asAdministrator(t, req, ownerA)
	rec := httptest.NewRecorder()

	checked.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "directory") {
		t.Errorf("response = %d %s, want a generic 500", rec.Code, rec.Body)
	}
	if list := do(t, checked, http.MethodGet, "/tasks", ownerB, ""); strings.TrimSpace(list.Body.String()) != "[]" {
		t.Errorf("tasks after the failed create = %s, want []", list.Body)
	}
}

// Not parallel: it swaps the process-wide default logger.
func TestTaskHandler_UnexpectedFailure_LogsTheRequestID(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(requestid.NewLogHandler(slog.NewTextHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	repo := &failingRepository{TaskRepository: newPostgresRepo(t), listErr: errors.New("store down")}
	h := newRoutes(t, repo, func() time.Time { return fixedNow })
	req := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	req.Header.Set(requestid.Header, "req-123")
	req = asCaller(t, req, ownerA)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if got := logs.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "request_id=req-123") {
		t.Errorf("logs = %q, want an ERROR entry with request_id=req-123", got)
	}
}

// The caller here is a subscriber. These requests go through the contract check, which holds
// the owner parameter and its error responses to the OpenAPI document.
func TestTaskHandler_List_OwnerQuery_ReturnsStatus(t *testing.T) {
	t.Parallel()
	h := newRoutes(t, newPostgresRepo(t), func() time.Time { return fixedNow })
	tests := []struct {
		name, query string
		status      int
	}{
		{"own id", "?owner=" + ownerA, http.StatusOK},
		{"another owner", "?owner=" + ownerB, http.StatusForbidden},
		{"malformed owner", "?owner=nobody", http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := do(t, h, http.MethodGet, "/tasks"+tt.query, ownerA, "")

			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d; body = %s", rec.Code, tt.status, rec.Body)
			}
		})
	}
}

// Not parallel: it swaps the process-wide default logger.
func TestTaskHandler_AuditFailureOnCancelledRequest_LogsActionAndTaskAtError(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	id := domain.NewTaskID()
	repo := &failingRepository{TaskRepository: newPostgresRepo(t), deleteErr: &domain.AuditError{
		Action: domain.DeleteAction, TaskID: id, Err: context.Canceled,
	}}
	taskHandler, err := taskhttp.NewTaskHandler(repo, knownUsers{}, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("NewTaskHandler() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := asCaller(t, httptest.NewRequestWithContext(ctx, http.MethodDelete, "/tasks/"+id.String(), nil), ownerA)

	taskHandler.Routes().ServeHTTP(httptest.NewRecorder(), req)

	for _, want := range []string{"level=ERROR", "action=delete", "task_id=" + id.String()} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs = %q, want them to contain %q", logs.String(), want)
		}
	}
}
