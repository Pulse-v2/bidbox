// Package httpapi implements the REST API: routing, handlers, middleware and error responses.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
)

// Pinger reports whether a dependency is reachable. *pgxpool.Pool satisfies it.
type Pinger interface {
	Ping(ctx context.Context) error
}

// NewServer returns the API's root handler with all middleware applied.
func NewServer(db Pinger, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	mux.HandleFunc("GET /readyz", handleReadyz(db, logger))

	// Middleware wraps from the inside out, so a request passes through
	// requestID, then accessLog, then recoverPanics, then the mux.
	// recoverPanics sits inside accessLog so the access log records the 500.
	var h http.Handler = mux
	h = recoverPanics(logger, h)
	h = accessLog(logger, h)
	h = requestID(h)
	return h
}
