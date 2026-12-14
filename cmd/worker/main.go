package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	scheduler "github.com/DuglasAVI/home-scheduler"
	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/config"
	"github.com/DuglasAVI/home-scheduler/internal/migrate"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/telegram"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL, err := config.DatabaseURL()
	if err != nil {
		return err
	}
	// Migrations are idempotent and protected by a PostgreSQL advisory lock.
	if _, err := migrate.Up(databaseURL, scheduler.Migrations); err != nil {
		return err
	}
	token, err := config.Secret("TELEGRAM_BOT_TOKEN", "TELEGRAM_BOT_TOKEN_FILE")
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("TELEGRAM_BOT_TOKEN or TELEGRAM_BOT_TOKEN_FILE is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	database, err := store.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()
	client := telegram.NewClient(token, os.Getenv("TELEGRAM_API_BASE_URL"))
	worker := telegram.NewWorker(database, client, os.Getenv("APP_PUBLIC_URL"))
	worker.EnableDictation(database, ai.Client{Folder: os.Getenv("YANDEX_FOLDER_ID"), KeyFile: os.Getenv("YANDEX_AI_KEY_FILE")})
	slog.Info("Telegram worker started")
	return worker.Run(ctx)
}
