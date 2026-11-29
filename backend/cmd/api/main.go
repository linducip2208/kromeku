// Command api runs the Universal Scraper REST API, dashboard host and
// (optionally) an in-process worker pool.
package main

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"universalscraper/internal/app"
	"universalscraper/internal/config"
	"universalscraper/internal/database"
	"universalscraper/internal/observability"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	// Go's MIME table does not know .webmanifest; without this the PWA manifest
	// is served as text/plain and browsers may ignore it.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := observability.New(cfg.Env, cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer application.Close()

	// Optionally verify migrations are current without applying them at boot.
	if !cfg.AutoMigrate {
		log.Info("automatic migrations disabled; run cmd/migrate")
	}
	_ = database.Migrations

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           application.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errCh := make(chan error, 2)
	go func() {
		log.Info("http server listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "public_url", cfg.PublicURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	if cfg.RunWorkerInAPI {
		go func() {
			if err := application.RunWorker(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("worker stopped", "error", err)
			}
		}()
	}

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
	return nil
}
