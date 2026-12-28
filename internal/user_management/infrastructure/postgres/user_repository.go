// Package postgres holds the user-management context's PostgreSQL repository and its migrations.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

var _ domain.UserRepository = (*UserRepository)(nil)

// UserRepository is a domain.UserRepository backed by Postgres. It is safe for concurrent use.
type UserRepository struct{ pool *pgxpool.Pool }

// NewUserRepository returns a repository that uses pool, whose Schema must already be migrated.
// The caller owns pool and closes it.
func NewUserRepository(pool *pgxpool.Pool) *UserRepository { return &UserRepository{pool: pool} }

// Record stores a sighting of identity with its current email. The first sighting creates the
// user and returns domain.UserCreated; later ones return domain.UserKnown with the same id,
// replacing the email if it changed. A sighting that changes nothing does not write.
// Concurrent first sightings of an identity create one user. It returns
// domain.ErrIdentityRequired or domain.ErrEmailRequired if that argument is the zero value.
func (r *UserRepository) Record(ctx context.Context, identity domain.Identity, email domain.Email) (domain.Recording, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if identity.IsZero() {
		return nil, domain.ErrIdentityRequired
	}
	if email.IsZero() {
		return nil, domain.ErrEmailRequired
	}

	var stored string
	err := r.pool.QueryRow(ctx,
		"SELECT id FROM "+Schema+".users WHERE issuer = $1 AND subject = $2 AND email = $3",
		identity.Issuer(), identity.Subject(), email.String()).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return r.upsert(ctx, identity, email)
	}
	if err != nil {
		return nil, fmt.Errorf("recording user: %w", err)
	}

	id, err := parseStored(stored)
	if err != nil {
		return nil, err
	}
	return domain.UserKnown{ID: id}, nil
}

// upsert creates the user or replaces their email. It is one statement, so a concurrent
// sighting of the same identity cannot create a second user.
func (r *UserRepository) upsert(ctx context.Context, identity domain.Identity, email domain.Email) (domain.Recording, error) {
	// The new id is used only if this identity has no row yet; otherwise RETURNING gives the
	// stored one.
	candidate := domain.NewUserID()
	var stored string
	err := r.pool.QueryRow(ctx,
		"INSERT INTO "+Schema+".users (id, issuer, subject, email) VALUES ($1, $2, $3, $4) "+
			"ON CONFLICT (issuer, subject) DO UPDATE SET email = EXCLUDED.email RETURNING id",
		candidate.String(), identity.Issuer(), identity.Subject(), email.String()).Scan(&stored)
	if err != nil {
		return nil, fmt.Errorf("recording user: %w", err)
	}

	id, err := parseStored(stored)
	if err != nil {
		return nil, err
	}
	if id == candidate {
		return domain.UserCreated{ID: id}, nil
	}
	return domain.UserKnown{ID: id}, nil
}

func parseStored(stored string) (domain.UserID, error) {
	id, err := domain.ParseUserID(stored)
	if err != nil {
		return domain.UserID{}, fmt.Errorf("stored user %s is invalid: %w", stored, err)
	}
	return id, nil
}

// ListUsers returns every recorded user, ordered by email and then id.
func (r *UserRepository) ListUsers(ctx context.Context) ([]domain.User, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, "SELECT id, email FROM "+Schema+".users ORDER BY email, id")
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	users, err := pgx.CollectRows(rows, scanUser)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	return users, nil
}

// UserExists reports whether a user with id has been recorded. It returns domain.ErrUserIDRequired
// if id is the zero value.
func (r *UserRepository) UserExists(ctx context.Context, id domain.UserID) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if id.IsZero() {
		return false, domain.ErrUserIDRequired
	}

	var exists bool
	err := r.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM "+Schema+".users WHERE id = $1)", id.String()).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("looking up user: %w", err)
	}
	return exists, nil
}

func scanUser(row pgx.CollectableRow) (domain.User, error) {
	var storedID, storedEmail string
	if err := row.Scan(&storedID, &storedEmail); err != nil {
		return domain.User{}, err
	}
	id, err := parseStored(storedID)
	if err != nil {
		return domain.User{}, err
	}
	email, err := domain.NewEmail(storedEmail)
	if err != nil {
		return domain.User{}, fmt.Errorf("stored email of user %s is invalid: %w", storedID, err)
	}
	return domain.NewUser(id, email)
}
