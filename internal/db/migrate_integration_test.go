//go:build integration

package db_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/opencairn-org/cairn-core/internal/db"
)

// Replicas starting together against an empty database: every run succeeds and
// each migration is applied once.
func TestMigrateUp_Concurrent(t *testing.T) {
	base := os.Getenv("CAIRN_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("CAIRN_TEST_DATABASE_URL unset — skipping integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)

	pool, err := db.Open(ctx, db.Config{URL: emptyDatabase(ctx, t, base), MaxConns: 4, MinConns: 1})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pool.Close)

	const replicas = 4
	applied := make([]int, replicas)
	errs := make([]error, replicas)
	var wg sync.WaitGroup
	for i := range replicas {
		wg.Go(func() {
			results, err := db.MigrateUp(ctx, pool)
			applied[i], errs[i] = len(results), err
		})
	}
	wg.Wait()

	total := 0
	for i := range replicas {
		if errs[i] != nil {
			t.Errorf("replica %d: %v", i, errs[i])
		}
		total += applied[i]
	}
	statuses, err := db.MigrateStatus(ctx, pool)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if total != len(statuses) {
		t.Errorf("applied %d migrations across replicas %v, want %d", total, applied, len(statuses))
	}
	if _, err := db.EnsureSchemaCurrent(ctx, pool); err != nil {
		t.Errorf("schema after migrating: %v", err)
	}

	var locked bool
	if err := pool.QueryRow(ctx, `SELECT bool_or(locked) FROM goose_lock`).Scan(&locked); err != nil {
		t.Fatalf("read goose_lock: %v", err)
	}
	if locked {
		t.Error("migration lock still held")
	}
}

// emptyDatabase creates a throwaway database and returns its URL.
func emptyDatabase(ctx context.Context, t *testing.T, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("cairn_migrate_%d", time.Now().UnixNano())
	exec := func(ctx context.Context, sql string) error {
		conn, err := pgx.Connect(ctx, base)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close(ctx) }()
		_, err = conn.Exec(ctx, sql)
		return err
	}
	if err := exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		if err := exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Logf("drop database: %v", err)
		}
	})
	u.Path = "/" + name
	return u.String()
}
