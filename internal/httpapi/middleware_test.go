package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestID(t *testing.T) {
	tests := []struct {
		name     string
		incoming string
		wantSame bool // true if the incoming ID should be kept
	}{
		{name: "generated when missing", incoming: "", wantSame: false},
		{name: "valid incoming kept", incoming: "abc-123_x.y", wantSame: true},
		{name: "unsafe characters replaced", incoming: "abc\ninjected", wantSame: false},
		{name: "too long replaced", incoming: strings.Repeat("a", maxRequestIDLen+1), wantSame: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seenInContext string
			h := requestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				seenInContext = requestIDFrom(r.Context())
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.incoming != "" {
				req.Header.Set(requestIDHeader, tt.incoming)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			got := rr.Header().Get(requestIDHeader)
			if got == "" {
				t.Fatal("response has no request ID header")
			}
			if got != seenInContext {
				t.Errorf("header ID %q differs from context ID %q", got, seenInContext)
			}
			if tt.wantSame && got != tt.incoming {
				t.Errorf("ID = %q, want incoming %q", got, tt.incoming)
			}
			if !tt.wantSame && got == tt.incoming {
				t.Errorf("ID = %q, want a newly generated one", got)
			}
		})
	}
}

func TestAccessLog(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	h := requestID(accessLog(logger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("hello"))
	})))

	req := httptest.NewRequest(http.MethodPost, "/bids", nil)
	req.Header.Set(requestIDHeader, "req-1")
	h.ServeHTTP(httptest.NewRecorder(), req)

	var entry struct {
		Msg       string `json:"msg"`
		RequestID string `json:"request_id"`
		Method    string `json:"method"`
		Path      string `json:"path"`
		Status    int    `json:"status"`
		Bytes     int    `json:"bytes"`
	}
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("decode log line %q: %v", buf.String(), err)
	}
	if entry.Msg != "http request" || entry.RequestID != "req-1" || entry.Method != http.MethodPost ||
		entry.Path != "/bids" || entry.Status != http.StatusCreated || entry.Bytes != 5 {
		t.Errorf("unexpected log entry: %s", buf.String())
	}
}

func TestRecoverPanics(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	h := recoverPanics(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))

	if rr.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	want := `{"error":{"code":"INTERNAL_ERROR","message":"internal server error"}}`
	if rr.Body.String() != want {
		t.Errorf("body = %s, want %s", rr.Body.String(), want)
	}
	if !strings.Contains(buf.String(), "panic recovered") || !strings.Contains(buf.String(), "boom") {
		t.Errorf("panic was not logged: %s", buf.String())
	}
}

func TestRecoverPanicsRepanicsOnAbortHandler(t *testing.T) {
	h := recoverPanics(slog.New(slog.DiscardHandler), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	defer func() {
		v := recover()
		err, ok := v.(error)
		if !ok || !errors.Is(err, http.ErrAbortHandler) {
			t.Errorf("recovered %v, want http.ErrAbortHandler", v)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	t.Error("expected ServeHTTP to panic")
}

func TestMiddlewareOrderLogsPanicAs500(t *testing.T) {
	// Builds the same chain as NewServer (which cannot take a panicking handler):
	// a panic is recovered inside accessLog, so the access log records status 500 and the request ID.
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	var h http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	h = requestID(accessLog(logger, recoverPanics(logger, h)))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(requestIDHeader, "req-2")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !strings.Contains(buf.String(), `"msg":"http request"`) || !strings.Contains(buf.String(), `"status":500`) ||
		!strings.Contains(buf.String(), `"request_id":"req-2"`) {
		t.Errorf("access log did not record the 500: %s", buf.String())
	}
}
