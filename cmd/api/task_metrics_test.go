package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

// meteredAPI is the API over an empty database, sending to an in-memory Sentry.
type meteredAPI struct {
	handler http.Handler
	issuer  *testsupport.Issuer
	ctx     context.Context
	sentry  *sentry.Client
	events  *sentry.MockTransport
}

func newMeteredAPI(t *testing.T, db store) meteredAPI {
	t.Helper()
	issuer := testsupport.NewIssuer(t)
	cfg := userhttp.Config{Issuer: issuer.URL, Audience: audience, KeysURL: issuer.KeysURL}
	handler, err := newHandler(testNow, db, cfg, slog.Default())
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	ctx, client, transport := contextWithProductionSentry(t)

	return meteredAPI{handler: sentryMiddleware(handler), issuer: issuer, ctx: ctx, sentry: client, events: transport}
}

func (a meteredAPI) send(t *testing.T, subject, role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(a.ctx, method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tokenFor(t, a.issuer, subject, role))
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)

	return w
}

// metricsNamed returns every metric sent so far with the given name.
func metricsNamed(client *sentry.Client, transport *sentry.MockTransport, name string) []sentry.Metric {
	client.Flush(sentryFlushTimeout)
	var found []sentry.Metric
	for _, event := range transport.Events() {
		for _, metric := range event.Metrics {
			if metric.Name == name {
				found = append(found, metric)
			}
		}
	}

	return found
}

// operations returns the "action/outcome" of each tasks.operations count sent so far.
func (a meteredAPI) operations(t *testing.T) []string {
	t.Helper()
	var got []string
	for _, m := range metricsNamed(a.sentry, a.events, "tasks.operations") {
		if n, _ := m.Value.Int64(); m.Type != sentry.MetricTypeCounter || n != 1 {
			t.Errorf("metric = %s %v, want a count of 1", m.Type, m.Value.AsInterface())
		}
		got = append(got, m.Attributes["action"].AsString()+"/"+m.Attributes["outcome"].AsString())
	}

	return got
}

func openTestStore(t *testing.T) store {
	t.Helper()
	db, closeStore, err := openStore(context.Background(), envWith(pg.NewDatabase(t)), databaseConnectWindow, slog.Default())
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t.Cleanup(closeStore)

	return db
}

func TestNewHandler_DeleteTask_CountsASuccessfulDelete(t *testing.T) {
	t.Parallel()
	api := newMeteredAPI(t, openTestStore(t))
	id, _ := createTask(t, api.handler, tokenFor(t, api.issuer, "ada", "subscriber"))

	response := api.send(t, "ada", "subscriber", http.MethodDelete, "/tasks/"+id, "")

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", response.Code)
	}
	if got := api.operations(t); len(got) != 1 || got[0] != "delete/success" {
		t.Errorf("operations = %v, want [delete/success]", got)
	}
}

func TestNewHandler_TaskRequest_IsCountedOnce(t *testing.T) {
	t.Parallel()
	const missing = "/tasks/TASK-0000000000"
	const stranger = "USER-0000000000"

	// {task} in a path is replaced with the id of a task the caller owns.
	tests := []struct {
		name   string
		before string
		method string
		path   string
		body   string
		want   string
	}{
		{name: "create", method: http.MethodPost, path: "/tasks", body: `{"title":"write tests"}`, want: "create/success"},
		{name: "get", method: http.MethodGet, path: "{task}", want: "get/success"},
		{name: "list", method: http.MethodGet, path: "/tasks", want: "list/success"},
		{name: "complete", method: http.MethodPost, path: "{task}/complete", want: "complete/success"},
		{name: "complete a done task", before: "{task}/complete", method: http.MethodPost, path: "{task}/complete", want: "complete/success"},
		{name: "reopen", before: "{task}/complete", method: http.MethodPost, path: "{task}/reopen", want: "reopen/success"},
		{name: "get a missing task", method: http.MethodGet, path: missing, want: "get/not_found"},
		{name: "complete a missing task", method: http.MethodPost, path: missing + "/complete", want: "complete/not_found"},
		{name: "delete a missing task", method: http.MethodDelete, path: missing, want: "delete/not_found"},
		{name: "list another owner's tasks", method: http.MethodGet, path: "/tasks?owner=" + stranger, want: "list/refused"},
		{name: "create for another owner", method: http.MethodPost, path: "/tasks",
			body: `{"title":"write tests","owner_id":"` + stranger + `"}`, want: "create/refused"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			api := newMeteredAPI(t, openTestStore(t))
			token := tokenFor(t, api.issuer, "ada", "subscriber")
			id, _ := createTask(t, api.handler, token)
			path := func(p string) string { return strings.Replace(p, "{task}", "/tasks/"+id, 1) }
			if tt.before != "" {
				send(api.handler, http.MethodPost, path(tt.before), bearer(token), "")
			}

			api.send(t, "ada", "subscriber", tt.method, path(tt.path), tt.body)

			if got := api.operations(t); len(got) != 1 || got[0] != tt.want {
				t.Errorf("operations = %v, want [%s]", got, tt.want)
			}
		})
	}
}

// brokenStore is a store whose task reads and refusals fail.
type brokenStore struct{ store }

func (brokenStore) List(context.Context, domain.Scope, domain.Attempt) ([]*domain.Task, error) {
	return nil, errors.New("broken")
}

func (brokenStore) RecordRefusal(context.Context, domain.OwnerID, domain.Attempt) error {
	return errors.New("broken")
}

func TestNewHandler_FailingRepository_CountsAnError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
	}{
		{name: "list", path: "/tasks"},
		{name: "refusal that cannot be recorded", path: "/tasks?owner=USER-0000000000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			api := newMeteredAPI(t, brokenStore{openTestStore(t)})

			api.send(t, "ada", "subscriber", http.MethodGet, tt.path, "")

			if got := api.operations(t); len(got) != 1 || got[0] != "list/error" {
				t.Errorf("operations = %v, want [list/error]", got)
			}
		})
	}
}

func TestNewHandler_SignedInRequest_MetricsCarryTheUserIDAndNothingElseAboutThem(t *testing.T) {
	t.Parallel()
	db := openTestStore(t)
	api := newMeteredAPI(t, db)

	api.send(t, "ada", "subscriber", http.MethodPost, "/tasks", `{"title":"a secret title"}`)

	users, err := db.ListUsers(t.Context())
	if err != nil || len(users) != 1 {
		t.Fatalf("ListUsers = %v, %v, want the caller", users, err)
	}
	found := metricsNamed(api.sentry, api.events, "tasks.operations")
	if len(found) != 1 {
		t.Fatalf("got %d metrics, want 1", len(found))
	}
	attrs := found[0].Attributes
	if got := attrs["user.id"].AsString(); got != users[0].ID().String() {
		t.Errorf("user.id = %q, want %q", got, users[0].ID())
	}
	for key, value := range attrs {
		text := value.String()
		if key == "user.email" || key == "user.name" || strings.Contains(text, "TASK-") ||
			strings.Contains(text, "@") || strings.Contains(text, "secret") {
			t.Errorf("attribute %s = %q", key, text)
		}
	}
}

// onlyAcquireWait returns the milliseconds of the one acquire wait sent, after checking that
// it is a distribution.
func onlyAcquireWait(t *testing.T, client *sentry.Client, transport *sentry.MockTransport) float64 {
	t.Helper()
	found := metricsNamed(client, transport, "db.pool.acquire_wait")
	if len(found) != 1 {
		t.Fatalf("got %d metrics, want 1", len(found))
	}
	wait, _ := found[0].Value.Float64()
	if found[0].Type != sentry.MetricTypeDistribution || found[0].Unit != sentry.UnitMillisecond || wait < 0 {
		t.Errorf("metric = %s %v %q", found[0].Type, wait, found[0].Unit)
	}

	return wait
}

// A threshold this long keeps the acquires from being logged: the metric does not depend on it.
func TestConnectPool_Acquire_RecordsTheWait(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		held bool
	}{
		{name: "successful"},
		{name: "failed", held: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool, logs := oneConnectionPool(t, time.Minute)
			if tt.held {
				holdConnection(t, pool, logs)
			}
			ctx, client, transport := contextWithProductionSentry(t)
			ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
			defer cancel()

			conn, err := pool.Acquire(ctx)
			if err == nil {
				conn.Release()
			}

			wait := onlyAcquireWait(t, client, transport)
			if tt.held && wait < 90 {
				t.Errorf("wait = %vms, want the 100ms timeout", wait)
			}
		})
	}
}

type failingList struct {
	store
	err error
}

func (s failingList) List(context.Context, domain.Scope, domain.Attempt) ([]*domain.Task, error) {
	return nil, s.err
}

// A request cannot be canceled at a chosen time through sign-in, so these call the decorator.
func TestMeteredStore_CanceledCall_IsNotCountedAsAServerFault(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		canceled bool
		want     int
	}{
		{name: "client went away", err: context.Canceled, canceled: true},
		{name: "canceled while the request is live", err: context.Canceled, want: 1},
		{name: "audit cut short", err: &domain.AuditError{Err: context.Canceled}, canceled: true, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, client, transport := contextWithProductionSentry(t)
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			if tt.canceled {
				cancel()
			}

			_, err := meteredStore{failingList{err: tt.err}}.List(ctx, domain.EveryOwner{}, domain.Attempt{})

			if !errors.Is(err, tt.err) {
				t.Errorf("List() error = %v, want %v passed through", err, tt.err)
			}
			if got := len(metricsNamed(client, transport, "tasks.operations")); got != tt.want {
				t.Errorf("counted %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNewHandler_KeyedCreate_CountsCreationsAndReplaysOnly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "replay", body: `{"title":"a"}`, want: []string{"create/success", "create/replayed"}},
		{name: "key reused", body: `{"title":"b"}`, want: []string{"create/success"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			api := newMeteredAPI(t, openTestStore(t))

			api.sendKeyed(t, "k1", `{"title":"a"}`)
			api.sendKeyed(t, "k1", tt.body)

			if got := api.operations(t); !slices.Equal(got, tt.want) {
				t.Errorf("operations = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewHandler_KeyedCreateThatFails_IsCountedAsAnUnkeyedOneIs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "invalid title", body: `{"title":" "}`},
		{name: "another owner", body: `{"title":"a","owner_id":"USER-0000000000"}`, want: []string{"create/refused"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			api := newMeteredAPI(t, openTestStore(t))

			api.sendKeyed(t, "k1", tt.body)

			if got := api.operations(t); !slices.Equal(got, tt.want) {
				t.Errorf("operations = %v, want %v", got, tt.want)
			}
		})
	}
}

// outcomeStore is a store whose keyed creation ends as the test says.
type outcomeStore struct {
	store
	outcome domain.KeyedOutcome
	err     error
}

func (s outcomeStore) AddOnce(context.Context, domain.KeyedCreation, domain.Attempt) (domain.KeyedOutcome, error) {
	return s.outcome, s.err
}

func TestMeteredStore_AddOnce_CountsOnlyWhatItDidOrFailedToDo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		outcome domain.KeyedOutcome
		err     error
		want    int
	}{
		{name: "in progress", outcome: domain.CreationInProgress{}},
		{name: "storage failure", err: errors.New("broken"), want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, client, transport := contextWithProductionSentry(t)

			_, err := meteredStore{outcomeStore{outcome: tt.outcome, err: tt.err}}.
				AddOnce(ctx, domain.KeyedCreation{}, domain.Attempt{})

			if !errors.Is(err, tt.err) {
				t.Errorf("AddOnce() error = %v, want %v passed through", err, tt.err)
			}
			if got := len(metricsNamed(client, transport, "tasks.operations")); got != tt.want {
				t.Errorf("counted %d, want %d", got, tt.want)
			}
		})
	}
}

// sendKeyed creates a task as the subscriber ada under the given idempotency key.
func (a meteredAPI) sendKeyed(t *testing.T, key, body string) {
	t.Helper()
	r := httptest.NewRequestWithContext(a.ctx, http.MethodPost, "/tasks", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tokenFor(t, a.issuer, "ada", "subscriber"))
	r.Header.Set("Idempotency-Key", `"`+key+`"`)
	a.handler.ServeHTTP(httptest.NewRecorder(), r)
}
