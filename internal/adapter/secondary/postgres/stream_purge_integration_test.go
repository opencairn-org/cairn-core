//go:build integration

package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opencairn-org/cairn-core/internal/domain"
)

func countStreamRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string, src domain.SourceID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM `+table+` WHERE activity_source_id = $1`, src.UUID()).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func seedStream(t *testing.T, ctx context.Context, pool *pgxpool.Pool, src domain.SourceID) {
	t.Helper()
	// Old enough to fall below the continuous-aggregate end_offset so a refresh
	// materialises the buckets into storage (not just the real-time edge).
	base := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	for i := 0; i < 90; i++ {
		if _, err := pool.Exec(ctx,
			`INSERT INTO activity_streams (activity_source_id, ts, latitude, longitude, heart_rate_bpm)
			 VALUES ($1, $2, $3, $4, $5)`,
			src.UUID(), base.Add(time.Duration(i)*time.Second), 52.5+float64(i)*1e-4, 13.4, 120+i); err != nil {
			t.Fatalf("insert sample %d: %v", i, err)
		}
	}
}

// A permanent delete must erase the GPS/heart-rate stream samples and their
// downsampled copies in the continuous aggregates, not just the parent rows.
func TestHardDeleteActivityPurgesStreams(t *testing.T) {
	ctx, pool := requirePool(t)
	uid := seedUser(t)
	acts := NewActivityRepo(pool)
	act, src := seedMaintenanceActivity(t, acts, uid, "raw/stream")
	if err := acts.SoftDeleteActivity(ctx, act, time.Now().Add(-40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	seedStream(t, ctx, pool, src)
	streams := NewStreamRepo(pool)
	if err := streams.RefreshAggregates(ctx, src); err != nil {
		t.Fatalf("refresh aggregates: %v", err)
	}
	if n := countStreamRows(t, ctx, pool, "activity_streams_5s", src); n == 0 {
		t.Fatal("expected 5s aggregate rows before delete (test setup)")
	}

	if _, err := NewMaintenanceRepo(pool).HardDeleteActivity(ctx, act); err != nil {
		t.Fatalf("hard delete activity: %v", err)
	}

	for _, table := range []string{"activity_streams", "activity_streams_5s", "activity_streams_30s"} {
		if n := countStreamRows(t, ctx, pool, table, src); n != 0 {
			t.Errorf("%s: %d rows survived the hard delete (GPS/heart-rate leak)", table, n)
		}
	}
}

func TestHardDeleteUserPurgesStreams(t *testing.T) {
	ctx, pool := requirePool(t)
	uid := seedUser(t)
	acts := NewActivityRepo(pool)
	_, src := seedMaintenanceActivity(t, acts, uid, "raw/user-stream")
	seedStream(t, ctx, pool, src)
	streams := NewStreamRepo(pool)
	if err := streams.RefreshAggregates(ctx, src); err != nil {
		t.Fatalf("refresh aggregates: %v", err)
	}
	if n := countStreamRows(t, ctx, pool, "activity_streams_30s", src); n == 0 {
		t.Fatal("expected 30s aggregate rows before delete (test setup)")
	}

	if err := NewUserRepo(pool).HardDeleteUser(ctx, uid); err != nil {
		t.Fatalf("hard delete user: %v", err)
	}

	for _, table := range []string{"activity_streams", "activity_streams_5s", "activity_streams_30s"} {
		if n := countStreamRows(t, ctx, pool, table, src); n != 0 {
			t.Errorf("%s: %d rows survived the user delete (GPS/heart-rate leak)", table, n)
		}
	}
}
