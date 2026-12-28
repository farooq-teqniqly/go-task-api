package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
	"github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/postgres"
)

var template *testsupport.Template

func TestMain(m *testing.M) {
	os.Exit(testsupport.RunMain(m, func(pg *testsupport.Postgres) {
		var err error
		template, err = pg.NewTemplate(context.Background(), func(ctx context.Context, db *sql.DB) error {
			return migrate.Apply(ctx, db, postgres.Schema, postgres.Migrations())
		})
		if err != nil {
			panic(err) // a template that cannot be built leaves nothing to test against
		}
	}))
}

const (
	issuer  = "https://id.example/realms/go-task-api"
	address = "ada@example.com"
)

func mustEmail(t *testing.T, s string) domain.Email {
	t.Helper()
	email, err := domain.NewEmail(s)
	if err != nil {
		t.Fatalf("NewEmail(%q) returned error %v", s, err)
	}
	return email
}

func openPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), template.NewDatabase(t))
	if err != nil {
		t.Fatalf("opening pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func mustIdentity(t *testing.T, issuer, subject string) domain.Identity {
	t.Helper()
	identity, err := domain.NewIdentity(issuer, subject)
	if err != nil {
		t.Fatalf("NewIdentity returned error %v", err)
	}
	return identity
}

func mustRecord(t *testing.T, repo *postgres.UserRepository, identity domain.Identity, email domain.Email) domain.UserID {
	t.Helper()
	recording, err := repo.Record(context.Background(), identity, email)
	if err != nil {
		t.Fatalf("Record returned error %v", err)
	}
	return recording.UserID()
}

type storedUser struct {
	id, issuer, subject, email string
}

func storedUsers(t *testing.T, pool *pgxpool.Pool) []storedUser {
	t.Helper()
	rows, err := pool.Query(context.Background(), "SELECT id, issuer, subject, email FROM user_management.users")
	if err != nil {
		t.Fatalf("reading users: %v", err)
	}
	defer rows.Close()

	var users []storedUser
	for rows.Next() {
		var u storedUser
		if err := rows.Scan(&u.id, &u.issuer, &u.subject, &u.email); err != nil {
			t.Fatalf("reading users: %v", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading users: %v", err)
	}
	return users
}

func TestUserRepository_Record_FirstSighting_CreatesUser(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewUserRepository(pool)

	id := mustRecord(t, repo, mustIdentity(t, issuer, "abc"), mustEmail(t, address))

	want := storedUser{id: id.String(), issuer: issuer, subject: "abc", email: address}
	if got := storedUsers(t, pool); id.IsZero() || len(got) != 1 || got[0] != want {
		t.Errorf("stored users = %v, want [%v] with a non-zero id", got, want)
	}
}

func TestUserRepository_Record_Outcome_SaysWhetherTheUserIsNew(t *testing.T) {
	t.Parallel()
	repo := postgres.NewUserRepository(openPool(t))
	identity := mustIdentity(t, issuer, "abc")

	first, firstErr := repo.Record(context.Background(), identity, mustEmail(t, address))
	second, secondErr := repo.Record(context.Background(), identity, mustEmail(t, address))

	if err := errors.Join(firstErr, secondErr); err != nil {
		t.Fatalf("Record returned errors %v", err)
	}
	if _, ok := first.(domain.UserCreated); !ok {
		t.Errorf("first sighting = %T, want UserCreated", first)
	}
	if _, ok := second.(domain.UserKnown); !ok {
		t.Errorf("second sighting = %T, want UserKnown", second)
	}
}

func TestUserRepository_Record_LaterSighting_ReturnsSameIDAndKeepsLatestEmail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		later string
	}{
		{name: "same email", later: address},
		{name: "changed email", later: "ada@new.example.com"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)
			repo := postgres.NewUserRepository(pool)
			identity := mustIdentity(t, issuer, "abc")
			first := mustRecord(t, repo, identity, mustEmail(t, address))

			again := mustRecord(t, repo, identity, mustEmail(t, tc.later))

			if again != first {
				t.Errorf("second id = %q, want %q", again, first)
			}
			if got := storedUsers(t, pool); len(got) != 1 || got[0].email != tc.later {
				t.Errorf("stored users = %v, want one with email %q", got, tc.later)
			}
		})
	}
}

func TestUserRepository_Record_DifferentIdentity_CreatesAnotherUser(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		issuer, subject string
	}{
		{name: "other subject", issuer: issuer, subject: "xyz"},
		{name: "same subject at another issuer", issuer: "https://other.example", subject: "abc"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := postgres.NewUserRepository(openPool(t))
			first := mustRecord(t, repo, mustIdentity(t, issuer, "abc"), mustEmail(t, address))

			other := mustRecord(t, repo, mustIdentity(t, tc.issuer, tc.subject), mustEmail(t, address))

			if other == first {
				t.Errorf("both identities got id %q", first)
			}
		})
	}
}

func TestUserRepository_Record_ConcurrentFirstSightings_CreatesOneUser(t *testing.T) {
	t.Parallel()
	const workers = 20
	pool := openPool(t)
	repo := postgres.NewUserRepository(pool)
	identity := mustIdentity(t, issuer, "abc")
	recordings := make([]domain.Recording, workers)
	errs := make([]error, workers)
	email := mustEmail(t, address)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			recordings[i], errs[i] = repo.Record(context.Background(), identity, email)
		})
	}

	close(start)
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatalf("Record returned errors %v", err)
	}
	users := storedUsers(t, pool)
	if len(users) != 1 {
		t.Fatalf("stored users = %v, want one", users)
	}
	created := 0
	for _, recording := range recordings {
		if id := recording.UserID(); id.String() != users[0].id {
			t.Errorf("returned id %q, want %q", id, users[0].id)
		}
		if _, ok := recording.(domain.UserCreated); ok {
			created++
		}
	}
	if created != 1 {
		t.Errorf("sightings that created the user = %d, want 1", created)
	}
}

func TestUserRepository_Record_Rejected_ReturnsErrorAndStoresNothing(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name     string
		ctx      context.Context
		identity domain.Identity
		email    domain.Email
		want     error
	}{
		{name: "zero identity", ctx: context.Background(), email: mustEmail(t, address), want: domain.ErrIdentityRequired},
		{name: "zero email", ctx: context.Background(), identity: mustIdentity(t, issuer, "abc"), want: domain.ErrEmailRequired},
		{name: "canceled context", ctx: canceled, identity: mustIdentity(t, issuer, "abc"), email: mustEmail(t, address), want: context.Canceled},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)

			recording, err := postgres.NewUserRepository(pool).Record(tc.ctx, tc.identity, tc.email)

			if !errors.Is(err, tc.want) || recording != nil {
				t.Errorf("Record = (%v, %v), want no recording and %v", recording, err, tc.want)
			}
			if got := storedUsers(t, pool); len(got) != 0 {
				t.Errorf("stored users = %v, want none", got)
			}
		})
	}
}

func TestUserRepository_Record_StoreFailure_ReturnsError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		breakStore func(*testing.T, *pgxpool.Pool)
		want       string
	}{
		{name: "database unreachable", want: "recording user", breakStore: func(_ *testing.T, pool *pgxpool.Pool) {
			pool.Close()
		}},
		{name: "stored id is invalid", want: "stored user nonsense is invalid", breakStore: func(t *testing.T, pool *pgxpool.Pool) {
			_, err := pool.Exec(context.Background(),
				"ALTER TABLE user_management.users DROP CONSTRAINT users_id_check;"+
					"INSERT INTO user_management.users (id, issuer, subject, email) VALUES ('nonsense', '"+issuer+"', 'abc', '"+address+"')")
			if err != nil {
				t.Fatalf("storing an invalid user: %v", err)
			}
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)
			identity := mustIdentity(t, issuer, "abc")
			tc.breakStore(t, pool)

			recording, err := postgres.NewUserRepository(pool).Record(context.Background(), identity, mustEmail(t, address))

			if err == nil || !strings.Contains(err.Error(), tc.want) || recording != nil {
				t.Errorf("Record = (%v, %v), want no recording and an error containing %q", recording, err, tc.want)
			}
		})
	}
}

// Sign-in records every request, so a sighting that changes nothing must not write.
func TestUserRepository_Record_UnchangedSighting_LeavesTheRowAlone(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewUserRepository(pool)
	identity := mustIdentity(t, issuer, "abc")
	first := mustRecord(t, repo, identity, mustEmail(t, address))
	// xmin names the transaction that wrote the row's current version.
	version := func() (v string) {
		if err := pool.QueryRow(context.Background(), "SELECT xmin::text FROM user_management.users").Scan(&v); err != nil {
			t.Fatalf("reading the row version: %v", err)
		}
		return v
	}
	before := version()

	again := mustRecord(t, repo, identity, mustEmail(t, address))

	if after := version(); again != first || after != before {
		t.Errorf("second sighting = %q with row version %s, want %q with %s", again, after, first, before)
	}
}

func TestUserRepository_ListUsers_NoUsers_ReturnsNone(t *testing.T) {
	t.Parallel()
	repo := postgres.NewUserRepository(openPool(t))

	users, err := repo.ListUsers(context.Background())

	if err != nil || len(users) != 0 {
		t.Errorf("ListUsers = %v, %v; want none", users, err)
	}
}

func TestUserRepository_ListUsers_RecordedUsers_AreOrderedByEmail(t *testing.T) {
	t.Parallel()
	repo := postgres.NewUserRepository(openPool(t))
	zed := mustRecord(t, repo, mustIdentity(t, issuer, "z"), mustEmail(t, "zed@example.com"))
	ada := mustRecord(t, repo, mustIdentity(t, issuer, "a"), mustEmail(t, address))

	users, err := repo.ListUsers(context.Background())

	if err != nil || len(users) != 2 || users[0].ID() != ada || users[1].ID() != zed || users[0].Email().String() != address {
		t.Errorf("ListUsers = %v, %v; want %v then %v", users, err, ada, zed)
	}
}

func TestUserRepository_UserExists_ID_ReportsWhetherItIsRecorded(t *testing.T) {
	t.Parallel()
	repo := postgres.NewUserRepository(openPool(t))
	recorded := mustRecord(t, repo, mustIdentity(t, issuer, "abc"), mustEmail(t, address))
	tests := map[string]struct {
		id      domain.UserID
		want    bool
		wantErr error
	}{
		"recorded": {id: recorded, want: true},
		"unknown":  {id: domain.NewUserID()},
		"zero":     {wantErr: domain.ErrUserIDRequired},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.UserExists(context.Background(), tt.id)

			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("UserExists = %t, %v; want %t, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestUserRepository_Reads_UnusableStore_ReturnError(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	list := func(ctx context.Context, repo *postgres.UserRepository) error {
		_, err := repo.ListUsers(ctx)
		return err
	}
	exists := func(ctx context.Context, repo *postgres.UserRepository) error {
		_, err := repo.UserExists(ctx, domain.NewUserID())
		return err
	}
	tests := map[string]struct {
		ctx    context.Context
		closed bool
		read   func(context.Context, *postgres.UserRepository) error
		want   string
	}{
		"list, closed pool":        {context.Background(), true, list, "listing users: closed pool"},
		"exists, closed pool":      {context.Background(), true, exists, "looking up user: closed pool"},
		"list, canceled context":   {canceled, false, list, context.Canceled.Error()},
		"exists, canceled context": {canceled, false, exists, context.Canceled.Error()},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)
			if tt.closed {
				pool.Close()
			}

			err := tt.read(tt.ctx, postgres.NewUserRepository(pool))

			if err == nil || err.Error() != tt.want {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestUserRepository_ListUsers_InvalidStoredEmail_ReturnsError(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	_, err := pool.Exec(context.Background(),
		"INSERT INTO user_management.users (id, issuer, subject, email) VALUES ('USER-7K2QXM9PZT', $1, 'abc', 'nonsense')", issuer)
	if err != nil {
		t.Fatalf("storing an invalid user: %v", err)
	}

	users, err := postgres.NewUserRepository(pool).ListUsers(context.Background())

	if err == nil || !strings.Contains(err.Error(), "stored email of user USER-7K2QXM9PZT is invalid") || users != nil {
		t.Errorf("ListUsers = %v, %v; want an invalid email error", users, err)
	}
}
