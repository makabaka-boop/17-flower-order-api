package service

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"

	"flower-order-api/internal/store"
	"flower-order-api/migrations"
)

// These integration tests exercise the store layer against a real PostgreSQL
// instance to reproduce concurrency and expiry-sensitive inventory bugs that
// pure unit tests cannot reach. They are skipped when DATABASE_URL is unset so
// `go test ./...` still works in environments without a database.

var (
	testDB  *sql.DB
	testSvc func() *Service
)

func TestMain(m *testing.M) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		os.Exit(m.Run()) // no DB tests; the pure unit tests still run
	}
	db, err := store.Open(dsn, 20)
	if err != nil {
		panic("store.Open: " + err.Error())
	}
	if err := db.PingContext(context.Background()); err != nil {
		panic("db ping: " + err.Error())
	}
	if _, err := db.Exec(migrations.Schema); err != nil {
		panic("apply schema: " + err.Error())
	}
	testDB = db
	testSvc = func() *Service {
		return New(store.New(db), slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	}
	code := m.Run()
	_ = db.Close()
	os.Exit(code)
}

// requireDB skips the calling test when no database is configured.
func requireDB(t *testing.T) {
	t.Helper()
	if testDB == nil {
		t.Skip("DATABASE_URL not set; skipping database integration test")
	}
}

// resetTables truncates every inventory/order table so each test starts clean.
func resetTables(t *testing.T) {
	t.Helper()
	_, err := testDB.Exec(`TRUNCATE TABLE
		stock_ledger, scrap_records, stock_reservations, product_recipes, purchase_batches,
		status_records, production_tasks, order_details, orders,
		florists, products, flowers, customers RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
}
