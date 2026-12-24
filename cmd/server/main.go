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

	scheduler "github.com/DuglasAVI/home-scheduler"
	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/config"
	"github.com/DuglasAVI/home-scheduler/internal/httpapi"
	"github.com/DuglasAVI/home-scheduler/internal/migrate"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL, err := config.DatabaseURL()
	if err != nil {
		return err
	}
	version, err := migrate.Up(databaseURL, scheduler.Migrations)
	if err != nil {
		return err
	}
	slog.Info("database ready", "schema_version", version)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	database, err := store.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()
	go cleanShoppingHistory(ctx, database)
	static, err := web.Dist()
	if err != nil {
		return err
	}
	handler := httpapi.New(auth.NewService(database), calendar.NewService(database), database, static, os.Getenv("APP_SECURE_COOKIE") == "true")
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{Addr: os.Getenv("APP_HOST") + ":" + port, Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	slog.Info("HTTP server listening", "port", port)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func cleanShoppingHistory(ctx context.Context, db *store.Postgres) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, time.Minute)
		err := db.PurgePurchaseHistory(cleanup)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("purchase history cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
