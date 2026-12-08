package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// freeAddr asks the OS for a free local port and returns it as "127.0.0.1:port".
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	return addr
}

// TestRunServesAndShutsDownCleanly starts the real server, waits until /healthz answers,
// then cancels the context (what SIGINT/SIGTERM do through signal.NotifyContext) and
// checks that run returns nil and logs a clean shutdown. No database is needed:
// the pool connects lazily and /healthz does not touch it.
func TestRunServesAndShutsDownCleanly(t *testing.T) {
	addr := freeAddr(t)
	env := map[string]string{
		"DATABASE_URL":     "postgres://bidbox:bidbox@127.0.0.1:1/bidbox?sslmode=disable",
		"HTTP_ADDR":        addr,
		"SHUTDOWN_TIMEOUT": "5s",
	}
	getenv := func(key string) string { return env[key] }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The buffer is written by run's goroutine and read only after run has returned,
	// so the two never touch it at the same time.
	var logs bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- run(ctx, getenv, &logs) }()

	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := client.Get("http://" + addr + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server did not become healthy: last error %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return after cancellation")
	}

	for _, want := range []string{"http server listening", "shutdown started", "shutdown complete"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs missing %q:\n%s", want, logs.String())
		}
	}
}

func TestRunFailsFastOnInvalidConfig(t *testing.T) {
	err := run(context.Background(), func(string) string { return "" }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Errorf("run error = %v, want DATABASE_URL is required", err)
	}
}
