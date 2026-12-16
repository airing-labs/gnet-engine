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

	"github.com/airing-labs/gnet-engine/internal/config"
	"github.com/airing-labs/gnet-engine/internal/db"
	"github.com/airing-labs/gnet-engine/internal/httpapi"
	"github.com/airing-labs/gnet-engine/internal/mikrotik"
	"github.com/airing-labs/gnet-engine/internal/notify"
	"github.com/airing-labs/gnet-engine/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("config load failed", "err", err)
		os.Exit(1)
	}

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		logger.Error("db open failed", "err", err)
		os.Exit(1)
	}
	defer func() { _ = store.Close() }()

	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	if !cfg.DisableWorkers {
		runner := worker.NewRunner(
			store,
			mikrotik.NewClient(cfg.MikrotikScheme),
			notify.NewFonnteClient(cfg.WABaseURL, cfg.WAToken),
			logger,
		)
		go runner.Start(workerCtx)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.NewRouter(store, cfg, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("gnet-engine listening", "addr", cfg.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	workerCancel()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
	}
}
