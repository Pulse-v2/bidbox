// Command api runs the Bidbox HTTP server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Pulse-v2/bidbox/internal/config"
	"github.com/Pulse-v2/bidbox/internal/httpapi"
)

// readHeaderTimeout protects the server from clients that open a connection and send
// headers very slowly (Slowloris). It is a transport safeguard, not a business limit.
const readHeaderTimeout = 5 * time.Second

func main() {
	if err := run(context.Background(), os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "bidbox: %v\n", err)
		os.Exit(1)
	}
}

// run wires the application together and blocks until ctx is cancelled or a signal arrives.
// Keeping this out of main means main has one exit point and run can return errors normally.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}

	logger := newLogger(cfg.LogFormat, stdout)

	// pgxpool.New does not connect yet; connections open on first use.
	// So the server starts without a database and /readyz reports 503 until it is reachable.
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create database pool: %w", err)
	}
	defer pool.Close()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewServer(pool, logger),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	// The goroutine owns ListenAndServe. It reports a startup/serve error on serveErr,
	// and closes the channel when it returns, so we can wait for it during shutdown.
	serveErr := make(chan error, 1)
	go func() {
		defer close(serveErr)
		logger.Info("http server listening", "addr", cfg.HTTPAddr, "extractor", cfg.Extractor)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutdown started", "timeout", cfg.ShutdownTimeout.String())

	// ctx is already cancelled, so the shutdown deadline needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown http server: %w", err)
	}
	// Wait for the serving goroutine to return. It can still hold an error if serving
	// failed at the same moment the signal arrived.
	if err := <-serveErr; err != nil {
		return fmt.Errorf("http server: %w", err)
	}

	pool.Close() // safe to call again from the defer
	logger.Info("shutdown complete")
	return nil
}

func newLogger(format string, w io.Writer) *slog.Logger {
	if format == config.LogFormatJSON {
		return slog.New(slog.NewJSONHandler(w, nil))
	}
	return slog.New(slog.NewTextHandler(w, nil))
}
