package keycloaktest_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

func TestTestRealm_ServiceAccountToken_CarriesAudienceAndOneRole(t *testing.T) {
	t.Parallel()

	tests := []struct {
		client string
		role   string
	}{
		{"test-admin", "administrator"},
		{"test-subscriber-a", "subscriber"},
		{"test-subscriber-b", "subscriber"},
	}
	for _, tt := range tests {
		t.Run(tt.client, func(t *testing.T) {
			t.Parallel()
			issuer := keycloak.URL + "/realms/" + testRealm

			got := claims(t, postForm(t, issuer+"/protocol/openid-connect/token", url.Values{
				"grant_type":    {"client_credentials"},
				"client_id":     {tt.client},
				"client_secret": {keycloak.ClientSecret},
			})["access_token"].(string))

			assertAPIToken(t, got, issuer, tt.role)
		})
	}
}

// assertAPIToken checks the claims the API will rely on.
func assertAPIToken(t *testing.T, got map[string]any, issuer, role string) {
	t.Helper()
	if got["iss"] != issuer {
		t.Errorf("iss = %v, want %s", got["iss"], issuer)
	}
	if !slices.Contains(audiences(got["aud"]), "go-task-api") {
		t.Errorf("aud = %v, want it to contain go-task-api", got["aud"])
	}
	if roles := apiRoles(got); !slices.Equal(roles, []string{role}) {
		t.Errorf("API roles = %v, want [%s]", roles, role)
	}
	if got["sub"] == "" || got["preferred_username"] == "" {
		t.Errorf("sub = %v, preferred_username = %v, want both set", got["sub"], got["preferred_username"])
	}
	if email, _ := got["email"].(string); email == "" {
		t.Errorf("email = %v, want it set; the API allows no user without one", got["email"])
	}
	if lifetime := got["exp"].(float64) - got["iat"].(float64); lifetime != 300 {
		t.Errorf("token lifetime = %v seconds, want 300", lifetime)
	}
}

func TestAPIRealm_Settings_AllowNoSelfServiceAccess(t *testing.T) {
	t.Parallel()

	realm := readJSON[map[string]any](t, admin(t, http.MethodGet, "/"+apiRealm, nil, http.StatusOK), http.StatusOK)

	if realm["registrationAllowed"] != false {
		t.Errorf("registrationAllowed = %v, want false", realm["registrationAllowed"])
	}
	if realm["accessTokenLifespan"] != float64(300) {
		t.Errorf("accessTokenLifespan = %v, want 300", realm["accessTokenLifespan"])
	}
}

// audiences reads the aud claim, which is a string when there is one audience and a list
// otherwise.
func audiences(aud any) []string {
	if one, ok := aud.(string); ok {
		return []string{one}
	}
	var out []string
	list, _ := aud.([]any) // a missing claim leaves the list empty
	for _, a := range list {
		out = append(out, a.(string))
	}

	return out
}

// apiRoles returns the realm roles in the token that the API knows about.
func apiRoles(c map[string]any) []string {
	access, _ := c["realm_access"].(map[string]any) // a missing claim leaves it empty
	list, _ := access["roles"].([]any)
	var out []string
	for _, r := range list {
		if name := r.(string); name == "administrator" || name == "subscriber" {
			out = append(out, name)
		}
	}

	return out
}
