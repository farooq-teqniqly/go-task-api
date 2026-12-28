package postgres_test

import (
	"context"
	"testing"
)

func TestMigrations_UsersTable_RejectsRowsThatBreakAConstraint(t *testing.T) {
	t.Parallel()
	const insert = "INSERT INTO user_management.users (id, issuer, subject, email) VALUES ($1, $2, $3, $4)"
	const goodID = "USER-7K2QXM9PZT"

	tests := []struct {
		name                string
		id, issuer, subject string
		email               any
	}{
		{"id with wrong prefix", "TASK-7K2QXM9PZT", issuer, "abc", ""},
		{"lowercase id", "user-7k2qxm9pzt", issuer, "abc", ""},
		{"empty issuer", goodID, "", "abc", ""},
		{"empty subject", goodID, issuer, "", ""},
		{"null email", goodID, issuer, "abc", nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)

			_, err := pool.Exec(context.Background(), insert, tc.id, tc.issuer, tc.subject, tc.email)

			if err == nil {
				t.Fatal("insert succeeded, want a constraint violation")
			}
		})
	}
}
