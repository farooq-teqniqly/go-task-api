package http_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

func TestNewSignIn_Dependencies_ReturnsSignInOrError(t *testing.T) {
	t.Parallel()
	cfg := userhttp.Config{Issuer: "i", Audience: "a", KeysURL: "k"}
	auth, err := userhttp.NewAuthenticator(cfg, slog.Default(), time.Now)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	// Construction calls no method of the repository.
	users := struct{ domain.UserRepository }{}
	tests := []struct {
		name  string
		auth  *userhttp.Authenticator
		users domain.UserRepository
		want  error
	}{
		{"both given", auth, users, nil},
		{"nil authenticator", nil, users, userhttp.ErrAuthenticatorRequired},
		{"nil repository", auth, nil, userhttp.ErrUserRepositoryRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			signIn, err := userhttp.NewSignIn(tt.auth, tt.users)

			if !errors.Is(err, tt.want) || (signIn == nil) != (tt.want != nil) {
				t.Errorf("NewSignIn() = %v, %v; want error %v", signIn, err, tt.want)
			}
		})
	}
}
