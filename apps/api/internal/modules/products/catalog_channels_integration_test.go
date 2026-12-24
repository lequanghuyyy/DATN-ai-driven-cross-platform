//go:build integration

package products

import (
	"slices"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestListMappedChannelsWithoutMultiplyingStock(t *testing.T) {
	d := testdb.New(t)
	ctx := t.Context()
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(d.Pool)
	read := func() Product {
		t.Helper()
		page, err := repo.List(ctx, ListParams{Query: "SHOE-001-BLK-41"})
		if err != nil || len(page.Products) != 1 {
			t.Fatalf("catalogue lookup: %v (%d results)", err, len(page.Products))
		}
		return page.Products[0]
	}
	before := read()
	if len(before.ChannelCodes) != 0 {
		t.Fatalf("unexpected initial mappings: %v", before.ChannelCodes)
	}
	_, err := d.Pool.Exec(ctx, `WITH shop AS (INSERT INTO shops(name) VALUES ('Test') RETURNING id),
		links AS (INSERT INTO channels(shop_id,code,name,type,environment,status)
			SELECT shop.id,code,code,'marketplace',environment,status FROM shop CROSS JOIN (VALUES
				('tiki','production','connected'), ('lazada','production','connected'),
				('offline','production','disconnected'), ('demo','simulated','connected'),
				('unmapped','sandbox','connected')) AS ch(code,environment,status) RETURNING id,code)
		INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state)
		SELECT links.id,v.id,v.sku,'123',CASE WHEN links.code<>'unmapped' THEN v.sku END,false,'excluded'
		FROM links CROSS JOIN product_variants v WHERE v.product_id=$1::uuid`, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	after := read()
	if !slices.Equal(after.ChannelCodes, []string{"lazada", "tiki"}) || after.Totals != before.Totals {
		t.Fatalf("channels %v, totals before %+v after %+v", after.ChannelCodes, before.Totals, after.Totals)
	}
}
