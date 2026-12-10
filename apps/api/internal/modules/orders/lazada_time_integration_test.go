//go:build integration

package orders

import (
	"context"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestLazadaPlacementUsesOriginalSourceTimeWithoutChangingSyncTime(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	imported := time.Now().UTC().Truncate(time.Microsecond)
	created := imported.Add(-23 * 24 * time.Hour)
	updated := created.Add(2 * time.Minute)
	var id string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO orders(reference,channel_code,placed_at,updated_at) VALUES('time-fixture','lazada',$1,$1) RETURNING id::text`, imported).Scan(&id); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	order := Order{ID: id, ChannelCode: "lazada", Currency: "VND"}
	event := CanonicalOrderEvent{EventTimestamp: updated, ExternalUpdatedAt: &updated, ExternalStatus: "pending", Currency: "VND", Source: "polling"}
	if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
		t.Fatal(err)
	}
	var actualPlaced, actualUpdated time.Time
	if err := tx.QueryRow(ctx, `SELECT placed_at,updated_at FROM orders WHERE id=$1::uuid`, id).Scan(&actualPlaced, &actualUpdated); err != nil || !actualPlaced.Equal(imported) {
		t.Fatalf("unknown source creation time was invented: %v %v", actualPlaced, err)
	}
	event.ExternalCreatedAt = &created
	if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT placed_at,updated_at FROM orders WHERE id=$1::uuid`, id).Scan(&actualPlaced, &actualUpdated); err != nil || !actualPlaced.Equal(created) || !actualUpdated.Equal(imported) {
		t.Fatalf("source time was not repaired independently of sync time: placed=%v updated=%v error=%v", actualPlaced, actualUpdated, err)
	}
	later := created.Add(time.Hour)
	event.ExternalCreatedAt = &later
	if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT placed_at FROM orders WHERE id=$1::uuid`, id).Scan(&actualPlaced); err != nil || !actualPlaced.Equal(created) {
		t.Fatalf("replay changed the first observed creation time: %v %v", actualPlaced, err)
	}
}
