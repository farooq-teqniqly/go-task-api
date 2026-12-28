package testsupport

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// Issuer is a fake token issuer: it signs test tokens and serves its public key, so that
// tests need no Keycloak.
type Issuer struct {
	// URL is the issuer claim of the tokens it signs.
	URL string
	// KeysURL serves the public key set.
	KeysURL string

	mu       sync.Mutex // guards the fields below, which the key server reads
	key      *rsa.PrivateKey
	rotation int
	down     bool
	fetches  int
}

// NewIssuer starts an issuer that stops when t ends.
func NewIssuer(t testing.TB) *Issuer {
	t.Helper()

	issuer := &Issuer{}
	issuer.Rotate(t)
	server := httptest.NewServer(http.HandlerFunc(issuer.serveKeys))
	t.Cleanup(server.Close)
	issuer.URL, issuer.KeysURL = server.URL, server.URL+"/keys"

	return issuer
}

// Rotate replaces the signing key with a new one under a new key id. The old key is no
// longer published.
func (i *Issuer) Rotate(t testing.TB) {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating a signing key: %v", err)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.key = key
	i.rotation++
}

// TakeDown makes the key endpoint answer 503 from now on.
func (i *Issuer) TakeDown() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.down = true
}

// Fetches returns how many times the key set has been requested.
func (i *Issuer) Fetches() int {
	i.mu.Lock()
	defer i.mu.Unlock()

	return i.fetches
}

func (i *Issuer) serveKeys(w http.ResponseWriter, _ *http.Request) {
	i.mu.Lock()
	defer i.mu.Unlock()

	i.fetches++
	if i.down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &i.key.PublicKey, KeyID: i.keyID(), Algorithm: string(jose.RS256), Use: "sig"},
	}}
	_ = json.NewEncoder(w).Encode(set) // a failed write shows up as a failed fetch
}

// keyID names the current key. The caller holds mu.
func (i *Issuer) keyID() string { return "fake-key-" + strconv.Itoa(i.rotation) }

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

	i.mu.Lock()
	defer i.mu.Unlock()
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: i.key},
		(&jose.SignerOptions{}).WithHeader("kid", i.keyID()),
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
