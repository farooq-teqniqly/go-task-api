package keycloaktest_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	apiRealm  = "go-task-api"
	testRealm = "go-task-api-test"
)

func postForm(t *testing.T, endpoint string, form url.Values) map[string]any {
	t.Helper()
	res, err := http.PostForm(endpoint, form)
	if err != nil {
		t.Fatalf("POST %s: %v", endpoint, err)
	}

	return readJSON[map[string]any](t, res, http.StatusOK)
}

func readJSON[T any](t *testing.T, res *http.Response, wantStatus int) T {
	t.Helper()
	defer func() { _ = res.Body.Close() }() // a response body close error changes no outcome
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading body: %v", err)
	}
	if res.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", res.Request.Method, res.Request.URL, res.StatusCode, wantStatus, body)
	}

	var out T
	if len(body) > 0 {
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("decoding %s: %v", body, err)
		}
	}

	return out
}

// admin calls the Keycloak admin REST API as the bootstrap administrator.
func admin(t *testing.T, method, path string, body any, wantStatus int) *http.Response {
	t.Helper()
	token := postForm(t, keycloak.URL+"/realms/master/protocol/openid-connect/token", url.Values{
		"grant_type": {"password"},
		"client_id":  {"admin-cli"},
		"username":   {"admin"},
		"password":   {keycloak.AdminPassword},
	})["access_token"].(string)

	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encoding body: %v", err)
	}
	req, err := http.NewRequest(method, keycloak.URL+"/admin/realms"+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	if res.StatusCode != wantStatus {
		out, _ := io.ReadAll(res.Body) // only used to explain the failure
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, wantStatus, out)
	}

	return res
}

func claims(t *testing.T, jwt string) map[string]any {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %d parts", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decoding payload: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatalf("parsing payload: %v", err)
	}

	return out
}
