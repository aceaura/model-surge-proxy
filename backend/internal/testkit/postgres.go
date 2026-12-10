package testkit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/aceaura/model-surge-proxy/backend/redact"
)

// PostgresPool creates an isolated schema when MSP_TEST_PG_DSN is set and
// skips otherwise. Callers apply store.Migrate after obtaining the pool.
func PostgresPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("MSP_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("MSP_TEST_PG_DSN is not set; skipping PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("parse PostgreSQL test DSN: %s", redact.Error(err, dsn))
	}
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		admin.Close()
		t.Fatalf("generate test schema: %v", err)
	}
	schema := "msp_test_" + hex.EncodeToString(random[:])
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+quotedSchema); err != nil {
		admin.Close()
		t.Fatalf("create test schema: %s", redact.Error(err, dsn))
	}
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, `DROP SCHEMA `+quotedSchema+` CASCADE`); err != nil {
			t.Errorf("drop test schema: %s", redact.Error(err, dsn))
		}
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse pool config: %s", redact.Error(err, dsn))
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err = pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("create test pool: %s", redact.Error(err, dsn))
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping isolated test pool: %s", redact.Error(err, dsn))
	}
	return pool
}
