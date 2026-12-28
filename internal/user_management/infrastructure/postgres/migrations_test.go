package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMigrations_UsersTable_RejectsRowsThatBreakAConstraint(t *testing.T) {
	t.Parallel()
	const insert = "INSERT INTO user_management.users (id, issuer, subject, email) VALUES ($1, $2, $3, $4)"
	const (
		goodID           = "USER-7K2QXM9PZT"
		checkViolation   = "23514"
		notNullViolation = "23502"
	)

	tests := []struct {
		name                string
		id, issuer, subject string
		email               any
		wantCode            string
	}{
		{"id with wrong prefix", "TASK-7K2QXM9PZT", issuer, "abc", address, checkViolation},
		{"lowercase id", "user-7k2qxm9pzt", issuer, "abc", address, checkViolation},
		{"empty issuer", goodID, "", "abc", address, checkViolation},
		{"empty subject", goodID, issuer, "", address, checkViolation},
		{"null email", goodID, issuer, "abc", nil, notNullViolation},
		{"empty email", goodID, issuer, "abc", "", checkViolation},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)

			_, err := pool.Exec(context.Background(), insert, tc.id, tc.issuer, tc.subject, tc.email)

			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tc.wantCode {
				t.Fatalf("insert error = %v, want SQLSTATE %s", err, tc.wantCode)
			}
		})
	}
}
