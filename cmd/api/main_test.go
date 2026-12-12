package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testOwner = "USER-7K2QXM9PZT"

var testNow = func() time.Time { return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC) }

func postTask(t *testing.T, baseURL, title string) (*http.Response, []byte) {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, baseURL+"/tasks", strings.NewReader(`{"title":"`+title+`"}`))
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Header.Set("X-Owner-ID", testOwner)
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
	h, err := newHandler(testNow)
	if err != nil {
		t.Fatalf("newHandler() error = %v", err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	created, body := postTask(t, srv.URL, "wired")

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
	req.Header.Set("X-Owner-ID", testOwner)
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer got.Body.Close()
	if got.StatusCode != http.StatusOK {
		t.Errorf("GET status = %d, want 200", got.StatusCode)
	}
	if cc := got.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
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
	go func() { done <- run(ctx, ln, testNow) }()

	resp, body := postTask(t, "http://"+ln.Addr().String(), "served")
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
