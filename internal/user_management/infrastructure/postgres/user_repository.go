// Package postgres holds the user-management context's PostgreSQL repository and its migrations.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

var _ domain.UserRepository = (*UserRepository)(nil)

// UserRepository is a domain.UserRepository backed by Postgres. It is safe for concurrent use.
type UserRepository struct{ pool *pgxpool.Pool }

// NewUserRepository returns a repository that uses pool, whose Schema must already be migrated.
// The caller owns pool and closes it.
func NewUserRepository(pool *pgxpool.Pool) *UserRepository { return &UserRepository{pool: pool} }

// Record stores a sighting of identity with its current email and returns the user's id. The
// first sighting creates the user; later ones return the same id and replace the email. It is
// one statement, so concurrent first sightings of an identity create one user. It returns
// domain.ErrIdentityRequired or domain.ErrEmailRequired if that argument is the zero value.
func (r *UserRepository) Record(ctx context.Context, identity domain.Identity, email domain.Email) (domain.UserID, error) {
	if err := ctx.Err(); err != nil {
		return domain.UserID{}, err
	}
	if identity.IsZero() {
		return domain.UserID{}, domain.ErrIdentityRequired
	}
	if email.IsZero() {
		return domain.UserID{}, domain.ErrEmailRequired
	}

	// The new id is used only if this identity has no row yet; otherwise RETURNING gives the
	// stored one.
	var stored string
	err := r.pool.QueryRow(ctx,
		"INSERT INTO "+Schema+".users (id, issuer, subject, email) VALUES ($1, $2, $3, $4) "+
			"ON CONFLICT (issuer, subject) DO UPDATE SET email = EXCLUDED.email RETURNING id",
		domain.NewUserID().String(), identity.Issuer(), identity.Subject(), email.String()).Scan(&stored)
	if err != nil {
		return domain.UserID{}, fmt.Errorf("recording user: %w", err)
	}

	id, err := domain.ParseUserID(stored)
	if err != nil {
		return domain.UserID{}, fmt.Errorf("stored user %s is invalid: %w", stored, err)
	}
	return id, nil
}
