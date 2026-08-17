// Package main is the entrypoint for the flower-shop order-fulfillment API.
// It loads configuration, applies the database schema, wires the layers and
// serves HTTP on the configured address (default :8122).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"flower-order-api/internal/api"
	"flower-order-api/internal/config"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
	"flower-order-api/migrations"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: config.ParseLevel(cfg.LogLevel)}))
	slog.SetDefault(logger)

	db, err := store.Open(cfg.DatabaseURL(), cfg.DBMaxConns)
	if err != nil {
		logger.Error("failed to open database", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.PingContext(context.Background()); err != nil {
		logger.Error("database unreachable", "err", err)
		os.Exit(1)
	}

	if cfg.AutoMigrate {
		if _, err := db.Exec(migrations.Schema); err != nil {
			logger.Error("failed to apply schema", "err", err)
			os.Exit(1)
		}
		logger.Info("schema applied")
	}

	svc := service.New(store.New(db), logger)
	apiSrv := api.New(svc, logger, db)
	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           apiSrv.Router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("server listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	logger.Info("shutting down")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
	}
	logger.Info("server stopped")
}
