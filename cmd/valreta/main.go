package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/airing-labs/valreta/internal/config"
	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/httpapi"
	"github.com/airing-labs/valreta/internal/mikrotik"
	"github.com/airing-labs/valreta/internal/notify"
	"github.com/airing-labs/valreta/internal/secret"
	"github.com/airing-labs/valreta/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	args := os.Args[1:]
	if len(args) > 0 {
		if len(args) == 2 && args[0] == "secret" && args[1] == "reencrypt" {
			if err := runReencrypt(logger); err != nil {
				logger.Error("secret reencrypt failed", "err", err)
				os.Exit(1)
			}
			return
		}
		fmt.Fprintln(os.Stderr, "usage: valreta [secret reencrypt]")
		os.Exit(2)
	}

	cfg, store, err := loadAndOpen(logger)
	if err != nil {
		logger.Error("startup refused", "err", err)
		os.Exit(1)
	}
	defer func() { _ = store.Close() }()

	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	if !cfg.DisableWorkers {
		runner := worker.NewRunnerWithKeyring(
			store,
			mikrotik.NewClient(cfg.MikrotikScheme),
			notify.NewFonnteClient(cfg.WABaseURL, cfg.WAToken),
			logger,
			cfg.Keyring,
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
		logger.Info("valreta listening", "addr", cfg.Addr, "env", cfg.Env)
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

// loadAndOpen loads config, opens the database (running migrations), and
// refuses to start when a stored secret's key_id is not in the keyring:
// a wrong or missing master key must fail closed, never serve with
// undecryptable device credentials. The database is not modified.
func loadAndOpen(logger *slog.Logger) (config.Config, *db.Store, error) {
	cfg, err := config.Load()
	if err != nil {
		return config.Config{}, nil, fmt.Errorf("config load failed: %w", err)
	}
	if cfg.EphemeralSecrets {
		logger.Warn("ephemeral server secrets generated for development: sessions and device secrets will not survive a restart; set VALRETA_JWT_SECRET and VALRETA_SECRET_KEYS to persist them")
	}
	store, err := db.Open(cfg.DBPath)
	if err != nil {
		return config.Config{}, nil, fmt.Errorf("db open failed: %w", err)
	}
	if err := secret.ValidateStoredKeys(context.Background(), store.Reader, cfg.Keyring); err != nil {
		_ = store.Close()
		return config.Config{}, nil, err
	}
	return cfg, store, nil
}

// runReencrypt implements `valreta secret reencrypt`: move every stored
// secret onto the active (first) key in VALRETA_SECRET_KEYS. Rows already
// on the active key are skipped; each moved row is audited per tenant
// with actor system. Safe to run concurrently with another reencrypt.
func runReencrypt(logger *slog.Logger) error {
	cfg, store, err := loadAndOpen(logger)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	moved, err := secret.Reencrypt(context.Background(), store, cfg.Keyring)
	if err != nil {
		return err
	}
	logger.Info("secret reencrypt complete", "moved", moved, "active_key_id", cfg.Keyring.ActiveID())
	fmt.Printf("secret reencrypt: %d row(s) moved to the active key\n", moved)
	return nil
}
