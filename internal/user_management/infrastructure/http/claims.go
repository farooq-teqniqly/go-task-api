package http

import (
	"encoding/json"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

// callerFrom reads the caller from a verified token's claims.
func callerFrom(token *oidc.IDToken) (Caller, *rejection) {
	var claims struct {
		Email       any
		RealmAccess json.RawMessage `json:"realm_access"`
	}
	if err := token.Claims(&claims); err != nil {
		return Caller{}, unauthorized(reasonInvalidClaims)
	}
	identity, err := domain.NewIdentity(token.Issuer, token.Subject)
	if err != nil {
		return Caller{}, unauthorized(reasonInvalidClaims)
	}
	role, err := domain.SelectRole(roleNames(claims.RealmAccess))
	if err != nil {
		return Caller{}, forbidden(identity, "the token must carry exactly one of the administrator and subscriber roles", err)
	}
	// A claim that is missing or not a string leaves address empty, which NewEmail refuses.
	address, _ := claims.Email.(string)
	email, err := domain.NewEmail(address)
	if err != nil {
		return Caller{}, forbidden(identity, "the token must carry a valid email address", err)
	}

	return Caller{Identity: identity, Email: email, Role: role}, nil
}

// roleNames reads the role names in a realm_access claim. A claim of any other shape names
// no role, so that the token is refused like any other without one.
func roleNames(realmAccess json.RawMessage) []string {
	var access struct{ Roles []string }
	if err := json.Unmarshal(realmAccess, &access); err != nil {
		return nil
	}

	return access.Roles
}
