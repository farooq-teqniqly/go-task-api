package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	userdomain "github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

// A subscriber lists their tasks and succeeds. An administrator lists the users of a store
// that panics there.
func TestNewHandler_SignedInRequest_SentryEventsCarryOnlyTheUserID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		path      string
		role      string
		wantPanic bool
		eventType string
	}{
		{name: "trace", path: "/tasks", role: "subscriber", eventType: "transaction"},
		{name: "panic", path: "/users", role: "administrator", wantPanic: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			issuer := testsupport.NewIssuer(t)
			db := openPanickingStore(t)
			cfg := userhttp.Config{Issuer: issuer.URL, Audience: audience, KeysURL: issuer.KeysURL}
			handler, err := newHandler(testNow, db, cfg, slog.Default())
			if err != nil {
				t.Fatalf("newHandler: %v", err)
			}
			ctx, client, transport := contextWithProductionSentry(t)
			r := httptest.NewRequestWithContext(ctx, http.MethodGet, tt.path, nil)
			r.Header.Set("Authorization", "Bearer "+tokenFor(t, issuer, "ada", tt.role))

			panicked := servePanics(sentryMiddleware(handler), r)
			client.Flush(sentryFlushTimeout)

			if panicked != tt.wantPanic {
				t.Errorf("panicked = %v, want %v", panicked, tt.wantPanic)
			}
			users, err := db.store.ListUsers(t.Context())
			if err != nil || len(users) != 1 {
				t.Fatalf("ListUsers = %v, %v, want the caller", users, err)
			}
			assertOnlyUserID(t, eventOfType(t, transport.Events(), tt.eventType).User, users[0].ID().String())
		})
	}
}

// openPanickingStore returns a store over an empty database whose user list panics.
func openPanickingStore(t *testing.T) panickingUserList {
	t.Helper()
	db, closeStore, err := openStore(context.Background(), envWith(pg.NewDatabase(t)), 5*time.Second, slog.Default())
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t.Cleanup(closeStore)

	return panickingUserList{db}
}

// servePanics serves r and reports whether handler panicked.
func servePanics(handler http.Handler, r *http.Request) (panicked bool) {
	defer func() { panicked = recover() != nil }()
	handler.ServeHTTP(httptest.NewRecorder(), r)

	return false
}

func assertOnlyUserID(t *testing.T, got sentry.User, id string) {
	t.Helper()
	if got.ID != id {
		t.Errorf("user id = %q, want %q", got.ID, id)
	}
	if got.Email != "" || got.Username != "" || got.Name != "" || got.IPAddress != "" || len(got.Data) != 0 {
		t.Errorf("user = %+v, want only the id", got)
	}
}

type panickingUserList struct{ store }

func (panickingUserList) ListUsers(context.Context) ([]userdomain.User, error) {
	panic("kaboom")
}

// contextWithProductionSentry is contextWithSentry with the options the API runs with, which
// turn tracing on.
func contextWithProductionSentry(t *testing.T) (context.Context, *sentry.Client, *sentry.MockTransport) {
	t.Helper()
	options, _, _, err := sentryOptions(func(key string) string { return map[string]string{"SENTRY_DSN": testDSN}[key] })
	if err != nil {
		t.Fatalf("sentryOptions: %v", err)
	}
	transport := &sentry.MockTransport{}
	options.Transport = transport
	client, err := sentry.NewClient(options)
	if err != nil {
		t.Fatalf("creating the Sentry client: %v", err)
	}

	return sentry.SetHubOnContext(t.Context(), sentry.NewHub(client, sentry.NewScope())), client, transport
}

// eventOfType returns the first event of eventType; an error or panic has an empty type.
func eventOfType(t *testing.T, events []*sentry.Event, eventType string) *sentry.Event {
	t.Helper()
	for _, event := range events {
		if event.Type == eventType {
			return event
		}
	}
	t.Fatalf("no %q event among %d events", eventType, len(events))

	return nil
}
