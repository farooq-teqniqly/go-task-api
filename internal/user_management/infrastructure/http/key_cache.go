package http

import (
	"bytes"
	"context"
	"errors"
	"io"
	nethttp "net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// go-oidc's remote key set never expires a key, and fetches again for every token that no
// cached key verifies, which any anonymous caller can provoke. The two types here bound both.
const (
	// keyFetchTimeout bounds one fetch of the signing keys. It stays under the server's write
	// timeout, so that a request held up by the fetch can still be answered.
	keyFetchTimeout = 5 * time.Second
	// keyMinRefresh is the least time between two fetches from the issuer.
	keyMinRefresh = 10 * time.Second
	// keyMaxAge is how long a fetched key is trusted without asking the issuer again.
	keyMaxAge = 10 * time.Minute
	// maxKeyResponseBytes bounds what is kept of the key endpoint's response.
	maxKeyResponseBytes = 1 << 20
)

// expiringKeySet replaces its remote key set when it reaches keyMaxAge, so that a key the
// issuer has removed stops being trusted.
type expiringKeySet struct {
	newSet func() oidc.KeySet
	now    func() time.Time

	mu      sync.Mutex // guards the fields below
	current oidc.KeySet
	created time.Time
	// proven is the latest set to have verified a token, kept for when the issuer cannot be
	// reached to fill a new one.
	proven oidc.KeySet
}

func newExpiringKeySet(url string, now func() time.Time) *expiringKeySet {
	client := &nethttp.Client{
		Timeout:   keyFetchTimeout,
		Transport: &throttledTransport{next: nethttp.DefaultTransport, now: now},
	}
	// go-oidc takes the HTTP client, like HttpClient in .NET, from the context.
	ctx := oidc.ClientContext(context.Background(), client)

	return &expiringKeySet{newSet: func() oidc.KeySet { return oidc.NewRemoteKeySet(ctx, url) }, now: now}
}

// VerifySignature verifies with the current key set, falling back to the proven one if the
// keys cannot be fetched.
func (k *expiringKeySet) VerifySignature(ctx context.Context, jwt string) ([]byte, error) {
	current, proven := k.sets()

	payload, err := current.VerifySignature(ctx, jwt)
	switch {
	case err == nil:
		k.prove(current)
	// As in observedKeySet, only a failed fetch is a wrapped error.
	case errors.Unwrap(err) != nil && proven != nil && proven != current:
		if fallback, fallbackErr := proven.VerifySignature(ctx, jwt); fallbackErr == nil {
			return fallback, nil
		}
	}

	return payload, err
}

func (k *expiringKeySet) sets() (current, proven oidc.KeySet) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.current == nil || k.now().Sub(k.created) >= keyMaxAge {
		k.current, k.created = k.newSet(), k.now()
	}

	return k.current, k.proven
}

func (k *expiringKeySet) prove(set oidc.KeySet) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.proven = set
}

// throttledTransport sends at most one request per keyMinRefresh and answers any other with
// the result of the last one. It serves a single URL.
type throttledTransport struct {
	next nethttp.RoundTripper
	now  func() time.Time

	mu     sync.Mutex // guards the fields below, and is held while fetching
	sent   time.Time
	status string
	code   int
	header nethttp.Header
	body   []byte
	err    error
}

// RoundTrip fetches, or replays the last response if it is recent enough.
func (t *throttledTransport) RoundTrip(req *nethttp.Request) (*nethttp.Response, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.sent.IsZero() || t.now().Sub(t.sent) >= keyMinRefresh {
		t.fetch(req)
		t.sent = t.now()
	}
	if t.err != nil {
		return nil, t.err
	}

	return &nethttp.Response{
		StatusCode: t.code,
		Status:     t.status,
		Header:     t.header.Clone(),
		Body:       io.NopCloser(bytes.NewReader(t.body)),
		Request:    req,
	}, nil
}

func (t *throttledTransport) fetch(req *nethttp.Request) {
	t.code, t.status, t.header, t.body = 0, "", nil, nil
	res, err := t.next.RoundTrip(req)
	if err != nil {
		t.err = err
		return
	}
	defer func() { _ = res.Body.Close() }() // the body has been read, or the read error is kept

	t.code, t.status, t.header = res.StatusCode, res.Status, res.Header
	t.body, t.err = io.ReadAll(io.LimitReader(res.Body, maxKeyResponseBytes))
}
