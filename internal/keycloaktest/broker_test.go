package keycloaktest_test

import (
	"crypto/sha256"
	"encoding/base64"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const (
	fakeRealm    = "fake-google"
	redirectURI  = "http://127.0.0.1:8765/callback"
	codeVerifier = "a-test-only-verifier-that-is-at-least-43-characters"
	password     = "test-only-password" // NOSONAR: for a throwaway container's throwaway users
)

var (
	formAction = regexp.MustCompile(`action="([^"]+)"`)
	errorText  = regexp.MustCompile(`(?s)id="kc-(?:error-message|page-title)"[^>]*>\s*(.{0,200})`)
)

// The real Google provider cannot run in a test, so a second realm stands in for it. The
// stand-in provider takes its first-login flow and email trust from the google provider in
// the realm file, which is what makes this a test of that configuration.
func TestAPIRealm_BrokeredLogin_LinksOnlyPreCreatedUsers(t *testing.T) {
	setUpFakeGoogle(t)
	// Without a first and last name Keycloak stops the first login to ask for them.
	admin(t, http.MethodPost, "/"+apiRealm+"/users", map[string]any{
		"username": "known@example.com", "email": "known@example.com", "enabled": true,
		"firstName": "Known", "lastName": "User",
	}, http.StatusCreated)

	tests := []struct {
		name       string
		email      string
		wantLogin  bool
		wantInUser int
	}{
		{"pre-created user is linked", "known@example.com", true, 1},
		{"unknown account is refused", "stranger@example.com", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createFakeUser(t, tt.email)

			code := brokeredLogin(t, tt.email)

			if got := code != ""; got != tt.wantLogin {
				t.Errorf("logged in = %v, want %v", got, tt.wantLogin)
			}
			users := readJSON[[]map[string]any](t, admin(t, http.MethodGet,
				"/"+apiRealm+"/users?exact=true&email="+url.QueryEscape(tt.email), nil, http.StatusOK), http.StatusOK)
			if len(users) != tt.wantInUser {
				t.Errorf("users with %s = %d, want %d", tt.email, len(users), tt.wantInUser)
			}
		})
	}
}

func setUpFakeGoogle(t *testing.T) {
	t.Helper()
	google := readJSON[map[string]any](t, admin(t, http.MethodGet,
		"/"+apiRealm+"/identity-provider/instances/google", nil, http.StatusOK), http.StatusOK)

	admin(t, http.MethodPost, "", map[string]any{"realm": fakeRealm, "enabled": true}, http.StatusCreated)
	admin(t, http.MethodPost, "/"+fakeRealm+"/clients", map[string]any{
		"clientId": "api-realm", "secret": keycloak.ClientSecret, "enabled": true,
		"redirectUris": []string{keycloak.URL + "/realms/" + apiRealm + "/broker/" + fakeRealm + "/endpoint"},
	}, http.StatusCreated)

	base := keycloak.URL + "/realms/" + fakeRealm
	// Keycloak calls these from inside its own container, where it listens on 8080.
	internal := "http://localhost:8080/realms/" + fakeRealm + "/protocol/openid-connect"
	admin(t, http.MethodPost, "/"+apiRealm+"/identity-provider/instances", map[string]any{
		"alias": fakeRealm, "providerId": "oidc", "enabled": true,
		"trustEmail":                google["trustEmail"],
		"firstBrokerLoginFlowAlias": google["firstBrokerLoginFlowAlias"],
		"config": map[string]string{
			"clientId": "api-realm", "clientSecret": keycloak.ClientSecret, "clientAuthMethod": "client_secret_post",
			"issuer":           base,
			"authorizationUrl": base + "/protocol/openid-connect/auth",
			"tokenUrl":         internal + "/token",
			"defaultScope":     "openid email profile",
		},
	}, http.StatusCreated)
}

func createFakeUser(t *testing.T, email string) {
	t.Helper()
	admin(t, http.MethodPost, "/"+fakeRealm+"/users", map[string]any{
		"username": email, "email": email, "emailVerified": true, "enabled": true,
		"firstName": "Test", "lastName": "User",
		"credentials": []map[string]any{{"type": "password", "value": password, "temporary": false}},
	}, http.StatusCreated)
}

// brokeredLogin signs in to the API realm through the stand-in provider, as a browser would,
// and returns the authorization code, or "" if Keycloak refused the login.
func brokeredLogin(t *testing.T, username string) string {
	t.Helper()
	client := &http.Client{
		Jar: newLocalJar(),
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if strings.HasPrefix(req.URL.String(), redirectURI) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	challenge := sha256.Sum256([]byte(codeVerifier))
	start := keycloak.URL + "/realms/" + apiRealm + "/protocol/openid-connect/auth?" + url.Values{
		"client_id": {"task-api-bruno"}, "response_type": {"code"}, "scope": {"openid"},
		"redirect_uri": {redirectURI}, "kc_idp_hint": {fakeRealm},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}.Encode()

	res, err := client.Get(start)
	if err != nil {
		t.Fatalf("starting login: %v", err)
	}
	page := readPage(t, res)
	action := formAction.FindStringSubmatch(page)
	if action == nil {
		t.Fatalf("no login form at %s: %s", res.Request.URL, page)
	}

	res, err = client.PostForm(html.UnescapeString(action[1]),
		url.Values{"username": {username}, "password": {password}})
	if err != nil {
		t.Fatalf("submitting login: %v", err)
	}
	page = readPage(t, res)

	location, err := res.Location()
	if err != nil {
		t.Logf("refused: status %d, %v", res.StatusCode, errorText.FindStringSubmatch(page))
		return ""
	}

	return location.Query().Get("code")
}

func readPage(t *testing.T, res *http.Response) string {
	t.Helper()
	defer func() { _ = res.Body.Close() }() // a response body close error changes no outcome
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading page: %v", err)
	}

	return string(body)
}

func TestAPIRealm_LoginPage_OffersGoogle(t *testing.T) {
	t.Parallel()
	challenge := sha256.Sum256([]byte(codeVerifier))

	res, err := http.Get(keycloak.URL + "/realms/" + apiRealm + "/protocol/openid-connect/auth?" + url.Values{
		"client_id": {"task-api-bruno"}, "response_type": {"code"}, "redirect_uri": {redirectURI},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}.Encode())
	if err != nil {
		t.Fatalf("opening login page: %v", err)
	}
	page := readPage(t, res)

	if want := "/realms/" + apiRealm + "/broker/google/login"; !strings.Contains(page, want) {
		t.Errorf("login page has no %s link", want)
	}
}
