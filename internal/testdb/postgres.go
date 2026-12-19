package testdb

import (
	"context"
	"fmt"
	"net"
	"os"
	"testing"

	scheduler "github.com/DuglasAVI/home-scheduler"
	"github.com/DuglasAVI/home-scheduler/internal/migrate"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	embeddedPostgres "github.com/fergusstrange/embedded-postgres"
)

func New(t *testing.T) (*store.Postgres, string) {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		port := freePort(t)
		runtimePath := t.TempDir()
		// Telegram receipts include emoji even when the host locale uses WIN1251.
		postgres := embeddedPostgres.NewDatabase(embeddedPostgres.DefaultConfig().
			Version(embeddedPostgres.V16).Encoding("UTF8").
			Username("postgres").Password("postgres").Database("postgres").
			Port(uint32(port)).RuntimePath(runtimePath).BinariesPath(runtimePath))
		if err := postgres.Start(); err != nil {
			t.Fatalf("start embedded PostgreSQL: %v", err)
		}
		t.Cleanup(func() { _ = postgres.Stop() })
		databaseURL = fmt.Sprintf("postgres://postgres:postgres@localhost:%d/postgres?sslmode=disable", port)
	}
	if _, err := migrate.Up(databaseURL, scheduler.Migrations); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	database, err := store.Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database, databaseURL
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
