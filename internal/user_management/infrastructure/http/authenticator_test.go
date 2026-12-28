package http_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

type result struct {
	response *httptest.ResponseRecorder
	caller   userhttp.Caller
	reached  bool
	logs     string
}

func serve(t *testing.T, cfg userhttp.Config, authorization string) result {
	t.Helper()

	var logs bytes.Buffer
	auth, err := userhttp.NewAuthenticator(cfg, slog.New(slog.NewTextHandler(&logs, nil)), time.Now)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	var got result
	next := nethttp.HandlerFunc(func(_ nethttp.ResponseWriter, r *nethttp.Request) {
		got.caller, got.reached = userhttp.CallerFromContext(r.Context())
	})
	req := httptest.NewRequest(nethttp.MethodGet, "/tasks", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	got.response = httptest.NewRecorder()

	auth.Require(next).ServeHTTP(got.response, req)

	got.logs = logs.String()

	return got
}

func configFor(issuer *testsupport.Issuer) userhttp.Config {
	return userhttp.Config{Issuer: issuer.URL, Audience: "go-task-api", KeysURL: issuer.KeysURL}
}

func validClaims(roles ...string) map[string]any {
	return map[string]any{
		"email":        "ada@example.com",
		"realm_access": map[string]any{"roles": roles},
	}
}

func validClaimsWith(claim string, value any) map[string]any {
	claims := validClaims("subscriber")
	claims[claim] = value

	return claims
}

func TestRequire_ValidToken_PassesTheCallerOn(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	for _, role := range []string{"administrator", "subscriber"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			token := issuer.Token(t, validClaims("offline_access", role))

			got := serve(t, configFor(issuer), "Bearer "+token)

			if !got.reached {
				t.Fatalf("next handler got no caller; status %d, logs %s", got.response.Code, got.logs)
			}
			if got.caller.Identity.Issuer() != issuer.URL || got.caller.Identity.Subject() != "subject-1" {
				t.Errorf("identity = %q at %q", got.caller.Identity.Subject(), got.caller.Identity.Issuer())
			}
			if got.caller.Email.String() != "ada@example.com" {
				t.Errorf("email = %q", got.caller.Email)
			}
			if got.caller.Role.String() != role {
				t.Errorf("role = %q, want %q", got.caller.Role, role)
			}
		})
	}
}

func assertProblem(t *testing.T, got result, status int, level string) {
	t.Helper()

	if got.reached {
		t.Error("next handler ran for a rejected request")
	}
	if got.response.Code != status {
		t.Errorf("status = %d, want %d", got.response.Code, status)
	}
	if contentType := got.response.Header().Get("Content-Type"); contentType != "application/problem+json" {
		t.Errorf("content type = %q", contentType)
	}
	if !strings.Contains(got.logs, "level="+level) {
		t.Errorf("logs = %q, want level %s", got.logs, level)
	}
}

func TestRequire_UnacceptableToken_Is401AndLogsTheReason(t *testing.T) {
	t.Parallel()
	issuer, other := testsupport.NewIssuer(t), testsupport.NewIssuer(t)
	tests := map[string]struct {
		authorization string
		reason        string
	}{
		"no header":      {"", "missing token"},
		"another scheme": {"Basic YWRhOnNlY3JldA==", "missing token"},
		"empty token":    {"Bearer ", "missing token"},
		"not a token":    {"Bearer nonsense", "malformed token"},
		"expired":        {"Bearer " + issuer.Token(t, validClaimsWith("exp", time.Now().Add(-time.Minute).Unix())), "expired"},
		"no expiry":      {"Bearer " + issuer.Token(t, validClaimsWith("exp", nil)), "expired"},
		"bad signature":  {"Bearer " + other.Token(t, validClaimsWith("iss", issuer.URL)), "bad signature"},
		"wrong issuer":   {"Bearer " + issuer.Token(t, validClaimsWith("iss", "https://elsewhere.example")), "wrong issuer"},
		"wrong audience": {"Bearer " + issuer.Token(t, validClaimsWith("aud", "another-api")), "wrong audience"},
		"not yet valid":  {"Bearer " + issuer.Token(t, validClaimsWith("nbf", time.Now().Add(time.Hour).Unix())), "invalid claims"},
		"blank subject":  {"Bearer " + issuer.Token(t, validClaimsWith("sub", " ")), "invalid claims"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := serve(t, configFor(issuer), tt.authorization)

			assertProblem(t, got, nethttp.StatusUnauthorized, "INFO")
			if !strings.Contains(got.logs, `reason="`+tt.reason+`"`) && !strings.Contains(got.logs, "reason="+tt.reason+"\n") {
				t.Errorf("logs = %q, want reason %q", got.logs, tt.reason)
			}
			if challenge := got.response.Header().Get("WWW-Authenticate"); !strings.HasPrefix(challenge, "Bearer") {
				t.Errorf("WWW-Authenticate = %q", challenge)
			}
		})
	}
}

func TestRequire_LowercaseScheme_IsAccepted(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)

	got := serve(t, configFor(issuer), "bearer "+issuer.Token(t, validClaims("subscriber")))

	if !got.reached {
		t.Errorf("status %d, logs %s", got.response.Code, got.logs)
	}
}

func TestRequire_UnacceptableCaller_Is403AndLogsOnlyTheSubject(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	tests := map[string]map[string]any{
		"neither role":         validClaims("offline_access"),
		"no roles":             validClaimsWith("realm_access", nil),
		"both roles":           validClaims("administrator", "subscriber"),
		"roles not in a list":  validClaimsWith("realm_access", map[string]any{"roles": "administrator"}),
		"a role not a string":  validClaimsWith("realm_access", map[string]any{"roles": []any{"administrator", 1}}),
		"access not an object": validClaimsWith("realm_access", "administrator"),
		"no email":             validClaimsWith("email", nil),
		"email not a string":   validClaimsWith("email", 42),
		"email with a name":    validClaimsWith("email", "Ada <ada@example.com>"),
		"email with no domain": validClaimsWith("email", "ada-at-example.com"),
	}
	for name, claims := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := serve(t, configFor(issuer), "Bearer "+issuer.Token(t, claims))

			assertProblem(t, got, nethttp.StatusForbidden, "WARN")
			if !strings.Contains(got.logs, "subject=subject-1") {
				t.Errorf("logs = %q, want the subject", got.logs)
			}
			if strings.Contains(got.logs, "example.com") {
				t.Errorf("logs = %q, want no email", got.logs)
			}
		})
	}
}

func TestRequire_KeysCannotBeFetched_Is503AndLogsAnError(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	failing := httptest.NewServer(nethttp.NotFoundHandler())
	t.Cleanup(failing.Close)
	closed := httptest.NewServer(nethttp.NotFoundHandler())
	closed.Close()
	tests := map[string]string{
		"the endpoint answers an error": failing.URL,
		"nothing is listening":          closed.URL,
	}
	for name, keysURL := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := configFor(issuer)
			cfg.KeysURL = keysURL

			got := serve(t, cfg, "Bearer "+issuer.Token(t, validClaims("subscriber")))

			assertProblem(t, got, nethttp.StatusServiceUnavailable, "ERROR")
		})
	}
}

func TestRequire_AnyOutcome_NeverLogsTheTokenOrHeader(t *testing.T) {
	t.Parallel()
	issuer, other := testsupport.NewIssuer(t), testsupport.NewIssuer(t)
	unreachable := configFor(issuer)
	unreachable.KeysURL = "http://127.0.0.1:0/keys"
	tests := map[string]struct {
		cfg   userhttp.Config
		token string
	}{
		"accepted":      {configFor(issuer), issuer.Token(t, validClaims("subscriber"))},
		"bad signature": {configFor(issuer), other.Token(t, validClaims("subscriber"))},
		"forbidden":     {configFor(issuer), issuer.Token(t, validClaims())},
		"no keys":       {unreachable, issuer.Token(t, validClaims("subscriber"))},
		"malformed":     {configFor(issuer), "not-a-real-token"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := serve(t, tt.cfg, "Bearer "+tt.token)

			// Any one segment of a token is enough to leak something.
			for _, part := range strings.Split(tt.token, ".") {
				if strings.Contains(got.logs, part) {
					t.Errorf("logs contain part of the token: %q", got.logs)
				}
			}
		})
	}
}

func TestNewAuthenticator_IncompleteConfig_ReturnsError(t *testing.T) {
	t.Parallel()
	complete := userhttp.Config{Issuer: "https://issuer.example", Audience: "go-task-api", KeysURL: "https://issuer.example/keys"}
	tests := map[string]func(*userhttp.Config){
		"no issuer":   func(c *userhttp.Config) { c.Issuer = "" },
		"no audience": func(c *userhttp.Config) { c.Audience = " " },
		"no keys URL": func(c *userhttp.Config) { c.KeysURL = "" },
	}
	for name, blank := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := complete
			blank(&cfg)

			_, err := userhttp.NewAuthenticator(cfg, slog.Default(), time.Now)

			if !errors.Is(err, userhttp.ErrInvalidConfig) {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestNewAuthenticator_NilLogger_ReturnsError(t *testing.T) {
	t.Parallel()

	_, err := userhttp.NewAuthenticator(userhttp.Config{Issuer: "i", Audience: "a", KeysURL: "k"}, nil, time.Now)

	if !errors.Is(err, userhttp.ErrLoggerRequired) {
		t.Errorf("error = %v", err)
	}
}

func TestRequire_ClientGoneWhileFetchingKeys_IsNotLoggedAsAnError(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	release := make(chan struct{})
	slow := httptest.NewServer(nethttp.HandlerFunc(func(nethttp.ResponseWriter, *nethttp.Request) { <-release }))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) }) // runs first, so Close is not left waiting
	cfg := configFor(issuer)
	cfg.KeysURL = slow.URL
	var logs bytes.Buffer
	auth, err := userhttp.NewAuthenticator(cfg, slog.New(slog.NewTextHandler(&logs, nil)), time.Now)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, nethttp.MethodGet, "/tasks", nil)
	req.Header.Set("Authorization", "Bearer "+issuer.Token(t, validClaims("subscriber")))

	auth.Require(nethttp.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), req)

	if got := logs.String(); !strings.Contains(got, "level=INFO") {
		t.Errorf("logs = %q, want level INFO", got)
	}
}

func TestRequire_LargeKeyEndpointError_IsTruncatedInTheLog(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	proxy := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
		nethttp.Error(w, strings.Repeat("é", 10_000), nethttp.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	cfg := configFor(issuer)
	cfg.KeysURL = proxy.URL

	got := serve(t, cfg, "Bearer "+issuer.Token(t, validClaims("subscriber")))

	assertProblem(t, got, nethttp.StatusServiceUnavailable, "ERROR")
	if len(got.logs) > 1000 {
		t.Errorf("log entry is %d bytes", len(got.logs))
	}
	for _, want := range []string{"502 Bad Gateway", "(truncated)"} {
		if !strings.Contains(got.logs, want) {
			t.Errorf("logs = %q, want %q", got.logs, want)
		}
	}
	// A cut through a character would be logged as an escaped byte.
	if strings.Contains(got.logs, `\x`) {
		t.Errorf("logs = %q, want whole characters", got.logs)
	}
}

func TestNewAuthenticator_NilClock_ReturnsError(t *testing.T) {
	t.Parallel()

	_, err := userhttp.NewAuthenticator(userhttp.Config{Issuer: "i", Audience: "a", KeysURL: "k"}, slog.Default(), nil)

	if !errors.Is(err, userhttp.ErrClockRequired) {
		t.Errorf("error = %v", err)
	}
}

// longLived is one Authenticator with a clock the test moves. The clock drives only the key
// cache; token expiry still follows the real one.
type longLived struct {
	handler nethttp.Handler
	now     time.Time
}

func newLongLived(t *testing.T, issuer *testsupport.Issuer) *longLived {
	t.Helper()

	l := &longLived{now: time.Now()}
	auth, err := userhttp.NewAuthenticator(configFor(issuer), slog.New(slog.DiscardHandler), func() time.Time { return l.now })
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	l.handler = auth.Require(nethttp.HandlerFunc(func(nethttp.ResponseWriter, *nethttp.Request) {}))

	return l
}

func (l *longLived) status(token string) int {
	req := httptest.NewRequest(nethttp.MethodGet, "/tasks", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	l.handler.ServeHTTP(rec, req)

	return rec.Code
}

func (l *longLived) expect(t *testing.T, token string, status int) {
	t.Helper()

	if got := l.status(token); got != status {
		t.Errorf("status = %d, want %d", got, status)
	}
}

// eventually repeats try until it reports true. go-oidc forgets a finished key fetch only
// after waking those who waited on it, so a request made straight after one can be handed
// its result instead of fetching again.
func eventually(t *testing.T, try func() bool) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); !try(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("gave up waiting for the keys to be fetched again")
		}
	}
}

func TestRequire_RepeatedBadTokens_FetchKeysOncePerInterval(t *testing.T) {
	t.Parallel()
	issuer, other := testsupport.NewIssuer(t), testsupport.NewIssuer(t)
	forged := other.Token(t, map[string]any{"iss": issuer.URL})
	auth := newLongLived(t, issuer)

	for range 5 {
		auth.expect(t, forged, nethttp.StatusUnauthorized)
	}

	if got := issuer.Fetches(); got != 1 {
		t.Errorf("fetches = %d, want 1", got)
	}
	auth.now = auth.now.Add(10 * time.Second)
	eventually(t, func() bool {
		auth.expect(t, forged, nethttp.StatusUnauthorized)
		return issuer.Fetches() == 2
	})
}

func TestRequire_RotatedKey_IsAcceptedAfterTheInterval(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	auth := newLongLived(t, issuer)
	auth.expect(t, issuer.Token(t, validClaims("subscriber")), nethttp.StatusOK)
	issuer.Rotate(t)

	auth.now = auth.now.Add(10 * time.Second)

	rotated := issuer.Token(t, validClaims("subscriber"))
	eventually(t, func() bool { return auth.status(rotated) == nethttp.StatusOK })
}

func TestRequire_RemovedKey_IsRefusedOnceTheCacheExpires(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	auth := newLongLived(t, issuer)
	token := issuer.Token(t, validClaims("subscriber"))
	auth.expect(t, token, nethttp.StatusOK)
	issuer.Rotate(t)

	auth.now = auth.now.Add(10 * time.Minute)

	auth.expect(t, token, nethttp.StatusUnauthorized)
}

func TestRequire_IssuerDownAfterTheCacheExpires_KeepsAcceptingKnownKeys(t *testing.T) {
	t.Parallel()
	issuer := testsupport.NewIssuer(t)
	auth := newLongLived(t, issuer)
	token := issuer.Token(t, validClaims("subscriber"))
	auth.expect(t, token, nethttp.StatusOK)
	issuer.TakeDown()

	for range 3 {
		auth.now = auth.now.Add(10 * time.Minute)

		auth.expect(t, token, nethttp.StatusOK)
	}
}
