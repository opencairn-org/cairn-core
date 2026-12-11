// Package dbtest holds helpers for integration tests against a real database.
package dbtest

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opencairn-org/cairn-core/internal/db"
)

// MigrateUp applies the embedded migrations under a session advisory lock.
// `go test` runs packages in parallel against the one test database, and
// goose does not serialise concurrent runs: the first migrations would
// collide on CREATE EXTENSION / CREATE TYPE.
func MigrateUp(ctx context.Context, pool *pgxpool.Pool) error {
	// A dedicated session: closing it frees the lock even if unlock fails.
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return fmt.Errorf("connect for migration lock: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('cairn integration migrations'))`); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	if _, err := db.MigrateUp(ctx, pool); err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
