//go:build integration

package publications

import (
	"context"
	"fmt"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestPublicationCyclesKeepHistoryAndDedupeOnlyActiveTransitions(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	f := testfixtures.NewAlias(t, db.Pool, "shopify", "")
	f.Activate(t)
	svc := NewService(db.Pool, true, true, true)
	input := ActionInput{ChannelID: f.Channel, ExpectedProductVersion: 1, PublicationID: "gid://shopify/Publication/111"}
	for i, op := range []Operation{OperationPublish, OperationUnpublish, OperationPublish, OperationUnpublish} {
		input.Operation = op
		if _, found, err := findByOperationVersion(ctx, db.Pool, f.Product, input); err != nil || found {
			t.Fatalf("replayed old %s: %v", op, err)
		}
		id := testfixtures.ID(t, db.Pool, `INSERT INTO channel_publication_requests
            (channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint,confirmed_at,selected_publication_id)
            VALUES ($1::uuid,$2::uuid,1,$3,'queued',$4::uuid,$5,repeat('b',64),clock_timestamp(),$6) RETURNING id::text`,
			f.Channel, f.Product, string(op), f.Actor, fmt.Sprintf("cycle-%d", i), input.PublicationID)
		if prior, found, err := findByOperationVersion(ctx, db.Pool, f.Product, input); err != nil || !found || prior.id != id {
			t.Fatalf("missing pending %s: %v", op, err)
		}
		list, err := svc.List(ctx, f.Product)
		if err != nil || len(list.Channels) != 1 || list.Channels[0].ActiveOperation != string(op) {
			t.Fatalf("progress %s: %+v, %v", op, list, err)
		}
		testfixtures.SQL(t, db.Pool, `UPDATE channel_publication_requests SET state=$2,verified_at=now(),finished_at=now() WHERE id=$1::uuid`, id, string(op)+"ed")
	}
	var total int
	if err := db.Pool.QueryRow(ctx, "SELECT count(*) FROM channel_publication_requests WHERE product_id=$1", f.Product).Scan(&total); err != nil || total != 4 {
		t.Fatalf("history=%d %v", total, err)
	}
}
