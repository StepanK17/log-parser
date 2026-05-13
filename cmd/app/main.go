package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/StepanK17/log-parser/internal/config"
	"github.com/StepanK17/log-parser/internal/httpapi"
	"github.com/StepanK17/log-parser/internal/parser"
	"github.com/StepanK17/log-parser/internal/storage"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(cfg.LogLevel),
	}))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	store, err := storage.Open(cfg.DatabaseURL)
	if err != nil {
		logger.Error("open storage", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := store.Close(); err != nil {
			logger.Error("close storage", "error", err)
		}
	}()

	if err := waitForDatabase(ctx, store, logger); err != nil {
		logger.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	if err := store.Migrate(ctx); err != nil {
		logger.Error("apply migrations", "error", err)
		os.Exit(1)
	}

	api := httpapi.NewServer(parser.New(), store, cfg.DataDir, logger)

	addr := ":" + cfg.Port
	logger.Info("starting server", "addr", addr, "data_dir", cfg.DataDir)
	if err := http.ListenAndServe(addr, api.Routes()); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

type databasePinger interface {
	Ping(ctx context.Context) error
}

func waitForDatabase(ctx context.Context, pinger databasePinger, logger *slog.Logger) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		if err := pinger.Ping(ctx); err == nil {
			return nil
		} else {
			logger.Warn("waiting for database", "error", err)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
