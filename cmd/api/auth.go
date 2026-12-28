package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/problem"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	taskhttp "github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/http"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

const (
	// defaultIssuer is the realm that compose and kind run, as a browser reaches it.
	defaultIssuer = "http://localhost:8081/realms/go-task-api"
	// audience is what the realm files put in the tokens meant for this API.
	audience = "go-task-api"
	keysPath = "/protocol/openid-connect/certs"
)

// authConfig reads which tokens to accept from OIDC_ISSUER, the exact iss claim, and
// OIDC_KEYS_URL, where the signing keys are fetched from. They are separate because a
// container reaches Keycloak at another address than the browser whose login the issuer
// names. The keys URL defaults to Keycloak's path under the issuer.
func authConfig(getenv func(string) string) userhttp.Config {
	issuer := getenv("OIDC_ISSUER")
	if issuer == "" {
		issuer = defaultIssuer
	}
	keysURL := getenv("OIDC_KEYS_URL")
	if keysURL == "" {
		keysURL = issuer + keysPath
	}

	return userhttp.Config{Issuer: issuer, Audience: audience, KeysURL: keysURL}
}

// newSignIn builds the user management context's part of the request pipeline.
func newSignIn(db store, cfg userhttp.Config, logger *slog.Logger, now func() time.Time) (*userhttp.SignIn, error) {
	auth, err := userhttp.NewAuthenticator(cfg, logger, now)
	if err != nil {
		return nil, fmt.Errorf("creating authenticator: %w", err)
	}
	signIn, err := userhttp.NewSignIn(auth, db)
	if err != nil {
		return nil, fmt.Errorf("creating sign-in: %w", err)
	}

	return signIn, nil
}

// taskCaller tells the task management context who the signed-in user is, in its own terms.
// It is the seam between the two contexts, which do not import each other.
func taskCaller(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, err := toCaller(r)
		if err != nil {
			logger.ErrorContext(r.Context(), "translating the signed-in user", "error", err)
			problem.Write(w, r, http.StatusInternalServerError, problem.InternalDetail)
			return
		}
		next.ServeHTTP(w, r.WithContext(taskhttp.NewContext(r.Context(), caller)))
	})
}

func toCaller(r *http.Request) (domain.Caller, error) {
	// A missing user leaves the zero value, which ParseOwnerID refuses.
	user, _ := userhttp.UserFromContext(r.Context())
	id, err := domain.ParseOwnerID(user.ID.String())
	if err != nil {
		return domain.Caller{}, err
	}
	email, err := domain.NewEmail(user.Email.String())
	if err != nil {
		return domain.Caller{}, err
	}
	role, err := domain.ParseRole(user.Role.String())
	if err != nil {
		return domain.Caller{}, err
	}

	return domain.NewCaller(id, email, role)
}
