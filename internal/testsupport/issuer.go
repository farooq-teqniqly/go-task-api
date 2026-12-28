package testsupport

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

const issuerKeyID = "fake-key"

// Issuer is a fake token issuer: it signs test tokens and serves its public key, so that
// tests need no Keycloak.
type Issuer struct {
	// URL is the issuer claim of the tokens it signs.
	URL string
	// KeysURL serves the public key set.
	KeysURL string
	key     *rsa.PrivateKey
}

// NewIssuer starts an issuer that stops when t ends.
func NewIssuer(t testing.TB) *Issuer {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating a signing key: %v", err)
	}
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &key.PublicKey, KeyID: issuerKeyID, Algorithm: string(jose.RS256), Use: "sig"},
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(set) // a failed write shows up as a failed fetch
	}))
	t.Cleanup(server.Close)

	return &Issuer{URL: server.URL, KeysURL: server.URL + "/keys", key: key}
}

// Token returns a signed token for subject "subject-1" and audience "go-task-api" that
// expires in five minutes and carries no email or role. Each entry of claims adds or
// replaces a claim, and a nil value removes it.
func (i *Issuer) Token(t testing.TB, claims map[string]any) string {
	t.Helper()

	all := map[string]any{
		"iss": i.URL,
		"sub": "subject-1",
		"aud": "go-task-api",
		"exp": time.Now().Add(5 * time.Minute).Unix(),
	}
	maps.Copy(all, claims)
	maps.DeleteFunc(all, func(_ string, v any) bool { return v == nil })

	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: i.key},
		(&jose.SignerOptions{}).WithHeader("kid", issuerKeyID),
	)
	if err != nil {
		t.Fatalf("creating a signer: %v", err)
	}
	payload, err := json.Marshal(all)
	if err != nil {
		t.Fatalf("encoding claims: %v", err)
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		t.Fatalf("signing: %v", err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		t.Fatalf("serializing: %v", err)
	}

	return token
}
