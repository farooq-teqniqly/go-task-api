package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var testNow = func() time.Time { return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC) }

func postgresHandler(t *testing.T) http.Handler {
	t.Helper()
	h, _ := signedInHandler(t)

	return h
}

// signedInHandler returns the API over an empty database and a token it accepts.
func signedInHandler(t *testing.T) (http.Handler, string) {
	t.Helper()
	issuer := testsupport.NewIssuer(t)

	return handlerOverPostgres(t, pg.NewDatabase(t), issuer, slog.Default()), tokenFor(t, issuer, "ada", "subscriber")
}

// tokenFor returns a token for subject, whose email is subject@example.com.
func tokenFor(t *testing.T, issuer *testsupport.Issuer, subject, role string) string {
	t.Helper()

	return issuer.Token(t, map[string]any{
		"sub":          subject,
		"email":        subject + "@example.com",
		"realm_access": map[string]any{"roles": []string{role}},
	})
}

func postTask(t *testing.T, baseURL, token, title string) (*http.Response, []byte) {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, baseURL+"/tasks", strings.NewReader(`{"title":"`+title+`"}`))
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /tasks: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading body: %v", err)
	}

	return resp, body
}

func TestNewHandler_WiredGraph_CreatesThenReadsTask(t *testing.T) {
	t.Parallel()
	h, token := signedInHandler(t)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	created, body := postTask(t, srv.URL, token, "wired")

	if created.StatusCode != http.StatusCreated {
		t.Fatalf("POST status = %d, want 201; body = %s", created.StatusCode, body)
	}
	var task struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &task); err != nil {
		t.Fatalf("decoding %q: %v", body, err)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+created.Header.Get("Location"), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer got.Body.Close()
	if got.StatusCode != http.StatusOK {
		t.Errorf("GET status = %d, want 200", got.StatusCode)
	}
}

func TestNewHandler_WiredGraph_ServesTheOpenAPIDocument(t *testing.T) {
	t.Parallel()
	h := postgresHandler(t)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))

	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "openapi: ") {
		t.Errorf("status = %d, body = %.40q; want 200 and the document", rec.Code, rec.Body)
	}
}

func TestNewHandler_WiredGraph_ReportsTheDatabaseReady(t *testing.T) {
	t.Parallel()
	h := postgresHandler(t)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("GET /readyz = %d, want 200; body = %s", rec.Code, rec.Body)
	}
}

func TestRun_Readyz_GoesThroughThePipeline(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	handler := postgresHandler(t)
	done := make(chan error, 1)
	go func() { done <- run(ctx, ln, handler, slog.Default(), false) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("run() error = %v, want nil", err)
		}
	})
	client := &http.Client{Timeout: 10 * time.Second}

	tests := []struct {
		name       string
		host       string
		wantStatus int
	}{
		{"loopback host", ln.Addr().String(), http.StatusOK},
		{"foreign host", "example.test", http.StatusMisdirectedRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/readyz", nil)
			if err != nil {
				t.Fatalf("building request: %v", err)
			}
			req.Host = tt.host

			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("GET /readyz: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tt.wantStatus || resp.Header.Get("X-Request-ID") == "" ||
				resp.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("GET /readyz = %d, X-Request-ID %q, Cache-Control %q; want %d with both set",
					resp.StatusCode, resp.Header.Get("X-Request-ID"), resp.Header.Get("Cache-Control"), tt.wantStatus)
			}
		})
	}
}

func TestRun_ContextCancelled_ServesThenShutsDownGracefully(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	handler, token := signedInHandler(t)
	go func() { done <- run(ctx, ln, handler, slog.Default(), false) }()

	resp, body := postTask(t, "http://"+ln.Addr().String(), token, "served")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST status = %d, want 201; body = %s", resp.StatusCode, body)
	}
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run() error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not return after the context was cancelled")
	}
	if conn, err := net.Dial("tcp", ln.Addr().String()); err == nil {
		conn.Close()
		t.Error("server still accepts connections after shutdown")
	}
}

func TestListenAddr_Environment_ReturnsHostAndPort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"defaults to loopback", nil, "127.0.0.1:8080"},
		{"port override stays on loopback", map[string]string{"PORT": "9000"}, "127.0.0.1:9000"},
		{"explicit wider binding", map[string]string{"BIND_HOST": "0.0.0.0"}, "0.0.0.0:8080"},
		{"ipv6 host is bracketed", map[string]string{"BIND_HOST": "::1"}, "[::1]:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := listenAddr(func(key string) string { return tt.env[key] })

			if got != tt.want {
				t.Errorf("listenAddr() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewServer_Handler_SetsTimeouts(t *testing.T) {
	t.Parallel()

	srv := newServer(http.NotFoundHandler())

	tests := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{"read header", srv.ReadHeaderTimeout, 2 * time.Second},
		{"read", srv.ReadTimeout, 5 * time.Second},
		{"write", srv.WriteTimeout, 10 * time.Second},
		{"idle", srv.IdleTimeout, 30 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.got != tt.want {
				t.Errorf("timeout = %v, want %v", tt.got, tt.want)
			}
		})
	}
}

func TestGuardHost_ListenerAndHost_ReturnsStatus(t *testing.T) {
	t.Parallel()
	loopback := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080}
	wildcard := &net.TCPAddr{IP: net.IPv4zero, Port: 8080}

	tests := []struct {
		name    string
		addr    net.Addr
		require bool
		host    string
		want    int
	}{
		{"loopback address with port", loopback, false, "127.0.0.1:8080", http.StatusOK},
		{"localhost in any case", loopback, false, "LocalHost:8080", http.StatusOK},
		{"localhost without port", loopback, false, "localhost", http.StatusOK},
		{"ipv6 loopback with port", loopback, false, "[::1]:8080", http.StatusOK},
		{"ipv6 loopback without port", loopback, false, "[::1]", http.StatusOK},
		{"foreign name", loopback, false, "attacker.example:8080", http.StatusMisdirectedRequest},
		{"name that only starts like localhost", loopback, false, "localhost.attacker.example", http.StatusMisdirectedRequest},
		{"non-loopback address", loopback, false, "192.0.2.1:8080", http.StatusMisdirectedRequest},
		{"no host", loopback, false, "", http.StatusMisdirectedRequest},
		{"wider binding accepts any name", wildcard, false, "api.example:8080", http.StatusOK},
		{"required check rejects a foreign name on a wider binding", wildcard, true, "attacker.example:8080", http.StatusMisdirectedRequest},
		{"required check accepts localhost on a wider binding", wildcard, true, "localhost:8080", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := guardHost(tt.addr, tt.require, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			req := httptest.NewRequest(http.MethodGet, "/tasks", nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status for Host %q = %d, want %d", tt.host, rec.Code, tt.want)
			}
		})
	}
}

func TestRun_LoopbackListenerForeignHost_Rejects(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	handler := postgresHandler(t)
	go func() { done <- run(ctx, ln, handler, slog.Default(), false) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/tasks", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Host = "attacker.example"

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("status = %d, want 421", resp.StatusCode)
	}
}

// waitUntilRefused returns once addr no longer accepts connections.
func waitUntilRefused(t *testing.T, addr string) {
	t.Helper()

	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return
		}
		conn.Close()
	}
	t.Fatalf("%s still accepts connections", addr)
}

func TestRun_CancelledWithRequestInFlight_LetsItFinish(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	handler, token := signedInHandler(t)
	go func() { done <- run(ctx, ln, handler, slog.Default(), false) }()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatalf("setting deadline: %v", err)
	}
	const body = `{"title":"in flight"}`
	fmt.Fprintf(conn, "POST /tasks HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer %s\r\nContent-Length: %d\r\n"+
		"Expect: 100-continue\r\n\r\n", token, len(body))
	reader := bufio.NewReader(conn)
	// The server sends 100 Continue when the handler starts reading the body, so the request
	// is known to be in flight.
	interim, err := http.ReadResponse(reader, nil)
	if err != nil || interim.StatusCode != http.StatusContinue {
		t.Fatalf("interim response = %v, %v; want 100 Continue", interim, err)
	}

	cancel()
	waitUntilRefused(t, ln.Addr().String())
	if _, err := io.WriteString(conn, body); err != nil {
		t.Fatalf("sending body: %v", err)
	}

	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want 201", resp.StatusCode)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run() error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not return")
	}
}

func TestRun_Requests_AnswerWithRequestID(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	handler := postgresHandler(t)
	go func() { done <- run(ctx, ln, handler, slog.Default(), false) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	tests := []struct {
		name     string
		host     string
		sent     string
		wantCode int
		wantID   string
	}{
		{"generated for a served request", "", "", http.StatusUnauthorized, ""},
		{"caller's id is echoed", "", "client-id-42", http.StatusUnauthorized, "client-id-42"},
		{"present on a host-guard rejection", "attacker.example", "", http.StatusMisdirectedRequest, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/tasks", nil)
			if err != nil {
				t.Fatalf("building request: %v", err)
			}
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.sent != "" {
				req.Header.Set("X-Request-ID", tt.sent)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("GET /tasks: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tt.wantCode {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.wantCode)
			}
			got := resp.Header.Get("X-Request-ID")
			if got == "" || (tt.wantID != "" && got != tt.wantID) {
				t.Errorf("X-Request-ID = %q, want %q (any non-empty id if blank)", got, tt.wantID)
			}
		})
	}
}

func TestLogLevel_Environment_ReturnsLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		want  slog.Level
	}{
		{"unset defaults to info", "", slog.LevelInfo},
		{"debug", "debug", slog.LevelDebug},
		{"case is ignored", "DEBUG", slog.LevelDebug},
		{"warn", "warn", slog.LevelWarn},
		{"error", "error", slog.LevelError},
		{"unknown falls back to info", "chatty", slog.LevelInfo},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, _ := logLevel(func(string) string { return tt.value })

			if got != tt.want {
				t.Errorf("logLevel(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// Reset empties the buffer, so a test can discard what was logged before the step it checks.
func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.buf.Reset()
}

func TestRun_Requests_AreAccessLoggedWithRequestID(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	logs := &syncBuffer{}
	logger := slog.New(requestid.NewLogHandler(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	handler := postgresHandler(t)
	go func() { done <- run(ctx, ln, handler, logger, false) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/tasks", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Host = "attacker.example"
	req.Header.Set("X-Request-ID", "wired-1")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks: %v", err)
	}
	resp.Body.Close()

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), "status=421") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if out := logs.String(); !strings.Contains(out, "request_id=wired-1") || !strings.Contains(out, "status=421") {
		t.Errorf("log %q, want a debug entry with request_id=wired-1 and status=421", out)
	}
}

func TestLogLevel_UnknownValue_ReturnsErrorAndInfo(t *testing.T) {
	t.Parallel()

	got, err := logLevel(func(string) string { return "debg" })

	if err == nil {
		t.Error("logLevel(\"debg\") error = nil, want an error")
	}
	if got != slog.LevelInfo {
		t.Errorf("logLevel(\"debg\") = %v, want info", got)
	}
}

// wildcardAddrListener reports a non-loopback address while listening on loopback, so a
// test can exercise a wider binding without opening a port to the network.
type wildcardAddrListener struct{ net.Listener }

func (l wildcardAddrListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4zero, Port: l.Listener.Addr().(*net.TCPAddr).Port}
}

func startRun(t *testing.T, handler http.Handler, wrap func(net.Listener) net.Listener) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, wrap(ln), handler, slog.Default(), false) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	return addr
}

type safeHeadersCase struct {
	name   string
	addr   string
	method string
	path   string
	host   string
	body   string
	want   int
}

func assertSafeHeaders(t *testing.T, client *http.Client, token string, tt safeHeadersCase) {
	t.Helper()
	req, err := http.NewRequest(tt.method, "http://"+tt.addr+tt.path, strings.NewReader(tt.body))
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	if tt.host != "" {
		req.Host = tt.host
	}
	if tt.body != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", tt.method, tt.path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != tt.want {
		t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestRun_AnyResponse_CarriesSafeHeaders(t *testing.T) {
	t.Parallel()
	handler, token := signedInHandler(t)
	loopback := startRun(t, handler, func(ln net.Listener) net.Listener { return ln })
	wildcard := startRun(t, handler, func(ln net.Listener) net.Listener { return wildcardAddrListener{ln} })
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	tests := []safeHeadersCase{
		{"task route", loopback, http.MethodGet, "/tasks", "", "", http.StatusUnauthorized},
		{"created task", loopback, http.MethodPost, "/tasks", "", `{"title":"headers"}`, http.StatusCreated},
		{"unknown path without a token", loopback, http.MethodGet, "/nope", "", "", http.StatusUnauthorized},
		{"unknown method without a token", loopback, http.MethodPut, "/tasks", "", "", http.StatusUnauthorized},
		{"unclean path without a token", loopback, http.MethodGet, "//tasks", "", "", http.StatusUnauthorized},
		{"OpenAPI document", loopback, http.MethodGet, "/openapi.yaml", "", "", http.StatusOK},
		{"OpenAPI HEAD", loopback, http.MethodHead, "/openapi.yaml", "", "", http.StatusOK},
		{"OpenAPI wrong method", loopback, http.MethodPost, "/openapi.yaml", "", "", http.StatusMethodNotAllowed},
		{"host-guard rejection", loopback, http.MethodGet, "/tasks", "attacker.example", "", http.StatusMisdirectedRequest},
		{"wider binding, any host", wildcard, http.MethodGet, "/tasks", "attacker.example", "", http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertSafeHeaders(t, noRedirect, token, tt)
		})
	}
}

// wildcardListener reports a wildcard address while accepting on loopback, so a test can
// exercise a wider binding without opening a port to the network.
type wildcardListener struct{ net.Listener }

func (wildcardListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero} }

func TestRun_RequiredHostCheckOnWiderBinding_RejectsForeignHost(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	handler := postgresHandler(t)
	go func() { done <- run(ctx, wildcardListener{ln}, handler, slog.Default(), true) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/tasks", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Host = "attacker.example"

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("status = %d, want 421", resp.StatusCode)
	}
}

func TestRequireLoopbackHost_Environment_ReturnsSetting(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   string
		want    bool
		wantErr bool
	}{
		{"unset is off", "", false, false},
		{"true is on", "true", true, false},
		{"one is on", "1", true, false},
		{"false is off", "false", false, false},
		{"unrecognized value is an error", "yes please", false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"REQUIRE_LOOPBACK_HOST": tt.value}

			got, err := requireLoopbackHost(func(key string) string { return env[key] })

			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("requireLoopbackHost() = %v, %v; want %v, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// Not parallel: it sets environment variables, and serve replaces the default logger.
func TestServe_InvalidRequireLoopbackHost_ReturnsErrorBeforeListening(t *testing.T) {
	logger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(logger) })
	t.Setenv("REQUIRE_LOOPBACK_HOST", "yes please")
	// An unusable port, so a serve that skipped the check would fail instead of blocking.
	t.Setenv("PORT", "not-a-port")

	err := serve()

	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("serve() error = %v, want %v", err, strconv.ErrSyntax)
	}
}
