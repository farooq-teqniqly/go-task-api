package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"

	taskhttp "github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/http"
)

const keyHeader = "Idempotency-Key"

// doKeyed is do for a create that carries the given Idempotency-Key header values.
func doKeyed(t *testing.T, h http.Handler, req *http.Request, keys ...string) *httptest.ResponseRecorder {
	t.Helper()
	req.Header.Set("Content-Type", "application/json")
	for _, key := range keys {
		req.Header.Add(keyHeader, key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func createKeyed(t *testing.T, h http.Handler, owner, body string, keys ...string) *httptest.ResponseRecorder {
	t.Helper()

	return doKeyed(t, h, asCaller(t, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body)), owner), keys...)
}

func listBody(t *testing.T, h http.Handler, owner string) string {
	t.Helper()

	return strings.TrimSpace(do(t, h, http.MethodGet, "/tasks", owner, "").Body.String())
}

func TestTaskHandler_Create_RepeatedKey_ReplaysTheFirstResponse(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	first := createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`)

	retry := createKeyed(t, h, ownerA, ` { "title" : "a" } `, `"k1"`)

	if first.Code != http.StatusCreated || retry.Code != http.StatusCreated {
		t.Fatalf("status = %d then %d, want 201 twice; bodies = %s %s", first.Code, retry.Code, first.Body, retry.Body)
	}
	if retry.Body.String() != first.Body.String() {
		t.Errorf("replayed body = %s, want %s", retry.Body, first.Body)
	}
	if got, want := retry.Header().Get("Location"), first.Header().Get("Location"); got != want {
		t.Errorf("replayed Location = %q, want %q", got, want)
	}
	if first.Header().Get("Idempotent-Replayed") != "" || retry.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("Idempotent-Replayed = %q then %q, want none then true",
			first.Header().Get("Idempotent-Replayed"), retry.Header().Get("Idempotent-Replayed"))
	}
	if got := listBody(t, h, ownerA); strings.Count(got, `"id"`) != 1 {
		t.Errorf("tasks = %s, want one", got)
	}
}

func createKeyedAsAdministrator(t *testing.T, h http.Handler, owner, body, key string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body))

	return doKeyed(t, h, asAdministrator(t, req, owner), key)
}

func assertStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, want, rec.Body)
	}
}

func assertReplayOf(t *testing.T, retry, first *httptest.ResponseRecorder) {
	t.Helper()
	assertStatus(t, retry, http.StatusCreated)
	if retry.Header().Get("Idempotent-Replayed") != "true" || retry.Body.String() != first.Body.String() ||
		retry.Header().Get("Location") != first.Header().Get("Location") {
		t.Errorf("retry = %v %s, want a replay of %v %s", retry.Header(), retry.Body, first.Header(), first.Body)
	}
}

func TestTaskHandler_Create_RetryAfterTheTaskChanged_ReplaysTheFirstResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, method, suffix string
	}{
		{"completed", http.MethodPost, "/complete"},
		{"deleted", http.MethodDelete, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			first := createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`)
			do(t, h, tt.method, first.Header().Get("Location")+tt.suffix, ownerA, "")

			retry := createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`)

			assertReplayOf(t, retry, first)
		})
	}
}

func TestTaskHandler_Create_SameKeyFromTwoCallers_CreatesATaskForEach(t *testing.T) {
	t.Parallel()
	h := newTestHandler(t)
	first := createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`)

	second := createKeyed(t, h, ownerB, `{"title":"a"}`, `"k1"`)

	assertStatus(t, second, http.StatusCreated)
	if second.Header().Get("Idempotent-Replayed") != "" || second.Header().Get("Location") == first.Header().Get("Location") {
		t.Errorf("second caller got %v, want a task of their own", second.Header())
	}
}

func TestTaskHandler_Create_KeyUsedForAnotherRequest_Returns422(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, body string }{
		{"another title", `{"title":"b"}`},
		{"owner named where it was left out", `{"title":"a","owner_id":"` + ownerA + `"}`},
		{"new body is also invalid", `{"title":" "}`},
		{"new owner is also forbidden", `{"title":"a","owner_id":"` + ownerB + `"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`)

			rec := createKeyed(t, h, ownerA, tt.body, `"k1"`)

			assertProblem(t, rec, problemResponse{Type: "about:blank", Title: "Unprocessable Entity", Status: 422,
				Detail: "Idempotency-Key was used for a different request", Instance: "/tasks"})
		})
	}
}

func TestTaskHandler_Create_BadKeyHeader_Returns400AndStoresNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		keys []string
	}{
		{"unquoted", []string{"k1"}},
		{"empty", []string{""}},
		{"empty string", []string{`""`}},
		{"too long", []string{`"` + strings.Repeat("a", 256) + `"`}},
		{"unterminated", []string{`"k1`}},
		{"unescaped quote", []string{`"a"b"`}},
		{"needless escape", []string{`"a\b"`}},
		{"escaped closing quote", []string{`"a\"`}},
		{"with a parameter", []string{`"k1";a=1`}},
		{"not ascii", []string{`"café"`}},
		{"repeated", []string{`"k1"`, `"k1"`}},
		{"two in one value", []string{`"k1", "k2"`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := newPostgresRepo(t)
			// Unchecked: the spec rightly rejects some of these requests too.
			handler, err := taskhttp.NewTaskHandler(repo, knownUsers{}, func() time.Time { return fixedNow })
			if err != nil {
				t.Fatalf("NewTaskHandler() error = %v", err)
			}
			h := handler.Routes()

			rec := createKeyed(t, h, ownerA, `{"title":"a"}`, tt.keys...)

			assertStatus(t, rec, http.StatusBadRequest)
			if got := listBody(t, h, ownerA); got != "[]" {
				t.Errorf("tasks = %s, want none", got)
			}
		})
	}
}

func TestTaskHandler_Create_LongestAndEscapedKeys_AreAccepted(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, key string }{
		{"longest", `"` + strings.Repeat("a", 255) + `"`},
		{"escapes", `"a\"b\\c"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHandler(t)
			first := createKeyed(t, h, ownerA, `{"title":"a"}`, tt.key)

			retry := createKeyed(t, h, ownerA, `{"title":"a"}`, tt.key)

			assertReplayOf(t, retry, first)
		})
	}
}

func TestTaskHandler_Create_FailedRequest_LeavesTheKeyUsable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, body string
		status     int
	}{
		{"invalid title", `{"title":" "}`, http.StatusBadRequest},
		{"invalid body", `{`, http.StatusBadRequest},
		{"forbidden owner", `{"title":"a","owner_id":"` + ownerB + `"}`, http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newRoutes(t, newPostgresRepo(t), func() time.Time { return fixedNow })
			assertStatus(t, createKeyed(t, h, ownerA, tt.body, `"k1"`), tt.status)

			rec := createKeyed(t, h, ownerA, `{"title":"another"}`, `"k1"`)

			assertStatus(t, rec, http.StatusCreated)
		})
	}
}

// directory is a UserDirectory whose answer each test chooses.
type directory struct {
	isKnown func(context.Context) (bool, error)
}

func (d directory) IsKnown(ctx context.Context, _ domain.OwnerID) (bool, error) {
	return d.isKnown(ctx)
}

func newRoutesWithDirectory(t *testing.T, users domain.UserDirectory) http.Handler {
	t.Helper()
	h, err := taskhttp.NewTaskHandler(newPostgresRepo(t), users, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("NewTaskHandler() error = %v", err)
	}

	return contractChecked(t, h.Routes())
}

func TestTaskHandler_Create_ReplayForAnotherOwner_SkipsTheOwnerAndRoleChecks(t *testing.T) {
	t.Parallel()
	const body = `{"title":"a","owner_id":"` + ownerB + `"}`
	known := true
	h := newRoutesWithDirectory(t, directory{isKnown: func(context.Context) (bool, error) { return known, nil }})
	first := createKeyedAsAdministrator(t, h, ownerA, body, `"k1"`)
	known = false

	// The caller is a subscriber now.
	retry := createKeyed(t, h, ownerA, body, `"k1"`)

	assertReplayOf(t, retry, first)
}

func TestTaskHandler_Create_WhileTheKeyIsInProgress_Returns409(t *testing.T) {
	t.Parallel()
	const body = `{"title":"a","owner_id":"` + ownerB + `"}`
	entered, release := make(chan struct{}), make(chan struct{})
	h := newRoutesWithDirectory(t, directory{isKnown: func(context.Context) (bool, error) {
		close(entered)
		<-release
		return true, nil
	}})
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- createKeyedAsAdministrator(t, h, ownerA, body, `"k1"`) }()
	<-entered

	rec := createKeyedAsAdministrator(t, h, ownerA, body, `"k1"`)

	close(release)
	assertProblem(t, rec, problemResponse{Type: "about:blank", Title: "Conflict", Status: 409,
		Detail: "a request with this Idempotency-Key is still in progress", Instance: "/tasks"})
	assertStatus(t, <-first, http.StatusCreated)
}

func TestTaskHandler_Create_ExpiredKey_CreatesANewTask(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		swept bool
	}{
		{"before the sweep", false},
		{"after the sweep", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			now := fixedNow
			repo := newPostgresRepo(t)
			h := newRoutes(t, repo, func() time.Time { return now })
			first := createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`)
			now = fixedNow.Add(24*time.Hour - time.Microsecond)
			assertReplayOf(t, createKeyed(t, h, ownerA, `{"title":"a"}`, `"k1"`), first)
			now = fixedNow.Add(24 * time.Hour)
			if tt.swept {
				if err := repo.DeleteExpiredKeys(context.Background(), now); err != nil {
					t.Fatalf("DeleteExpiredKeys() error = %v", err)
				}
			}

			second := createKeyed(t, h, ownerA, `{"title":"b"}`, `"k1"`)

			assertStatus(t, second, http.StatusCreated)
			if second.Header().Get("Idempotent-Replayed") != "" || second.Header().Get("Location") == first.Header().Get("Location") {
				t.Errorf("response = %v, want a new task", second.Header())
			}
			assertReplayOf(t, createKeyed(t, h, ownerA, `{"title":"b"}`, `"k1"`), second)
		})
	}
}
