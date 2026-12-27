//go:build integration

package syncing

import (
	"context"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSupersededJobMigrationDownPreservesHistory(t *testing.T) {
	db := testdb.New(t)
	if err := db.MigrateTo(db.MigrationDir, 29); err != nil {
		t.Fatalf("down migration 00030 with no superseded history: %v", err)
	}
	if err := db.Migrate(db.MigrationDir, "up-by-one"); err != nil {
		t.Fatalf("reapply migration 00030: %v", err)
	}
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO shops (id, name, currency)
		VALUES ('10000000-0000-4000-8000-0000000000f1', 'Migration Test', 'VND');
		INSERT INTO channels (id, shop_id, code, name, type, environment, status)
		VALUES ('30000000-0000-4000-8000-000000000001',
		        '10000000-0000-4000-8000-0000000000f1',
		        'migration-test', 'Migration Test', 'marketplace', 'simulated', 'connected');
		INSERT INTO sync_jobs (channel_id, kind, status)
		VALUES ('30000000-0000-4000-8000-000000000001', 'push_event', 'superseded')`); err != nil {
		t.Fatalf("write superseded history: %v", err)
	}
	err := db.MigrateTo(db.MigrationDir, 29)
	if err == nil || !strings.Contains(err.Error(), "Cannot remove superseded job history") {
		t.Fatalf("down migration with superseded history error = %v, want history-preserving refusal", err)
	}
	var count int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_jobs WHERE status = 'superseded'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("superseded history rows after refused rollback = %d, want 1", count)
	}
}
