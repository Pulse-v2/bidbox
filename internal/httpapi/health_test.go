package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakePinger returns err from Ping, so tests control whether the "database" is up.
type fakePinger struct {
	err error
}

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestHealthAndReadiness(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		pingErr    error
		wantStatus int
		wantBody   string // expected "status" field on success, or "error.code" on failure
	}{
		{name: "healthz ok", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK, wantBody: "ok"},
		{name: "healthz ignores database", method: http.MethodGet, path: "/healthz", pingErr: errors.New("db down"), wantStatus: http.StatusOK, wantBody: "ok"},
		{name: "readyz ok", method: http.MethodGet, path: "/readyz", wantStatus: http.StatusOK, wantBody: "ok"},
		{name: "readyz database down", method: http.MethodGet, path: "/readyz", pingErr: errors.New("db down"), wantStatus: http.StatusServiceUnavailable, wantBody: "NOT_READY"},
		{name: "wrong method", method: http.MethodPost, path: "/healthz", wantStatus: http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := NewServer(fakePinger{err: tt.pingErr}, slog.New(slog.DiscardHandler))
			rr := httptest.NewRecorder()
			srv.ServeHTTP(rr, httptest.NewRequest(tt.method, tt.path, nil))

			if rr.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rr.Code, tt.wantStatus)
			}
			if tt.wantBody == "" {
				return
			}

			var body struct {
				Status string      `json:"status"`
				Error  errorDetail `json:"error"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body %q: %v", rr.Body.String(), err)
			}
			got := body.Status
			if rr.Code >= 400 {
				got = body.Error.Code
			}
			if got != tt.wantBody {
				t.Errorf("body = %q, want %q", rr.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestReadyzDoesNotLeakDatabaseError(t *testing.T) {
	srv := NewServer(fakePinger{err: errors.New("password authentication failed for user bidbox")}, slog.New(slog.DiscardHandler))
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	want := `{"error":{"code":"NOT_READY","message":"database is not reachable"}}`
	if rr.Body.String() != want {
		t.Errorf("body = %s, want %s", rr.Body.String(), want)
	}
}
