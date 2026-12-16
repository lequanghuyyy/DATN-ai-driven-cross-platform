//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
	"os"
	"testing"
	"time"
)

func TestSalesDatabaseAsOfFreezeAndPermission(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewSalesFeedService(f.db.Pool)
	// Test-only event/system clocks. Production recorder never accepts known_at.
	q, m, w, r := salesGolden()
	q.ShopID = f.shop
	m[0].ShopID = f.shop
	m[0].ChannelID = f.lazadaA
	m[0].AccountKey = "seller-0|vn"
	r[0].Order.ExternalOrderID = "GOLDEN21"
	r[0].Order.Currency = "VND"
	money := "9999999"
	r[0].Order.Total = &money
	r[0].ChannelID = f.lazadaA
	r[0].AccountKey = m[0].AccountKey
	mustSessionSQL(t, f.db.Pool, `UPDATE channels SET created_at=$2 WHERE id=$1::uuid`, f.lazadaA, q.T.Add(-24*time.Hour))
	variant := unifiedVariant(t, f)
	m[0].VariantID = variant
	m[0].ListingID = newSessionID()
	m[0].ID = testfixtures.ID(t, f.db.Pool, `INSERT INTO sales_mapping_versions(listing_id,shop_id,channel_id,variant_id,account_key,environment,generation,external_product_id,external_variant_id,external_sku,eligible,recorded_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,'seller-0|vn','production',1,'','remote','outside',true,$5) RETURNING id::text`, m[0].ListingID, f.shop, f.lazadaA, variant, m[0].RecordedAt)
	for _, window := range w {
		mustSessionSQL(t, f.db.Pool, `INSERT INTO sales_observation_windows(mapping_key,covered_from,covered_to,quota_state,orders_complete,source_separated,evidence_digest,recorded_at) VALUES($1::uuid,$2,$3,'available',true,true,repeat('a',64),$4)`, m[0].ID, window.From, window.To, window.KnownAt)
	}
	account := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_accounts(shop_id,channel_id,platform,environment,account_key) VALUES($1::uuid,$2::uuid,'lazada','production','seller-0|vn') RETURNING id::text`, f.shop, f.lazadaA)
	registry := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_registry(account_id,external_order_id) VALUES($1::uuid,'GOLDEN21') RETURNING id::text`, account)
	observation := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_observations(registry_id,fingerprint,external_revision,source_at,received_at,connection_generation,complete,payload) VALUES($1::uuid,$2,'1',$3,$4,1,true,$5::jsonb) RETURNING id::text`, registry, sessionHash(r[0].Order), r[0].Order.SourceAt, r[0].KnownAt, orderPayload(r[0].Order))
	mustSessionSQL(t, f.db.Pool, `UPDATE external_order_registry SET latest_observation_id=$2::uuid WHERE id=$1::uuid`, registry, observation)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO historical_order_imports(registry_id) VALUES($1::uuid)`, registry)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO external_order_deliveries(account_id,registry_id,observation_id,source,delivery_key,connection_generation,fingerprint) VALUES($1::uuid,$2::uuid,$3::uuid,'backfill','golden21',1,$4)`, account, registry, observation, sessionHash(r[0].Order))
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	feed, e := s.Export(ctx, f.admin, q)
	if e != nil || feed.Units == nil || *feed.Units != 3 || len(feed.Lines) != 1 {
		t.Fatal(feed, e)
	}
	order, e := NewUnifiedOrderService(f.db.Pool).ResolveUnified(ctx, f.admin, f.shop, "", registry)
	if e != nil {
		t.Fatal(e)
	}
	detail, e := NewUnifiedOrderService(f.db.Pool).DetailUnified(ctx, f.admin, f.shop, order.ID)
	if e != nil || detail.Commercial == nil || detail.Commercial.Order.Lines[0].Quantity != 3 || *order.TotalAmount != "9999999" {
		t.Fatal("Orders/feed reconciliation", detail, e)
	}
	if target := os.Getenv("SALES_FEED_FIXTURE_OUT"); target != "" {
		b, _ := json.Marshal(feed)
		if e = os.WriteFile(target, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	// The current mutable registry pointer is deliberately newer than cutoff.
	late := r[0].Order
	late.Revision = "2"
	late.SourceAt = q.T.Add(46 * time.Hour)
	late.SalesOrigin = "unknown"
	latest := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_observations(registry_id,fingerprint,external_revision,source_at,received_at,connection_generation,complete,payload) VALUES($1::uuid,$2,'2',$3,$4,1,true,$5::jsonb) RETURNING id::text`, registry, sessionHash(late), late.SourceAt, q.T.Add(49*time.Hour), orderPayload(late))
	mustSessionSQL(t, f.db.Pool, `UPDATE external_order_registry SET latest_observation_id=$2::uuid WHERE id=$1::uuid`, registry, latest)
	seal, e := s.Seal(ctx, f.admin, q)
	if e != nil || seal.Digest != feed.Digest {
		t.Fatal("future knowledge leaked", seal, e)
	}
	q.AsOf = q.T.Add(80 * time.Hour)
	again, e := s.Seal(ctx, f.admin, q)
	if e != nil || again.Digest != seal.Digest {
		t.Fatal("label changed", again, e)
	}
	if _, e = s.Export(ctx, f.outsider, q); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if _, e = s.Seal(ctx, f.staff, q); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("feed changed sale/stock/outbox")
	}
	for _, table := range []string{"sales_mapping_versions", "sales_observation_windows", "sales_frozen_labels"} {
		if _, e = f.db.Pool.Exec(ctx, `DELETE FROM `+table); e == nil {
			t.Fatal("mutable evidence", table)
		}
	}
}

func TestSalesMigrationAndNoHistoricalBackdate(t *testing.T) {
	f := newSessionFixture(t)
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 135"); e != nil {
		t.Fatal(e)
	}
	variant := unifiedVariant(t, f)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_variant_id,listed,allocation_state) VALUES($1::uuid,$2::uuid,'CORE-OLD-20','initial',false,'excluded')`, f.lazadaA, variant)
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	if e := f.db.Migrate(f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("migration rewrote operational mapping")
	}
	var n int
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sales_mapping_versions`).Scan(&n); e != nil || n != 0 {
		t.Fatal("invented old mapping history", n, e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET external_variant_id='A21' WHERE channel_id=$1::uuid`, f.lazadaA)
	mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET external_variant_id='B21' WHERE channel_id=$1::uuid`, f.lazadaA)
	mustSessionSQL(t, f.db.Pool, `UPDATE channel_listings SET external_variant_id='A21' WHERE channel_id=$1::uuid`, f.lazadaA)
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT count(DISTINCT id) FROM sales_mapping_versions`).Scan(&n); e != nil || n != 3 {
		t.Fatal("ABA lost identity", n, e)
	}
	if e := f.db.Migrate(f.db.MigrationDir, "down-to 135"); e == nil {
		t.Fatal("discarded mapping history")
	}
}

func TestSalesR1DatabaseEmptySeal(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewSalesFeedService(f.db.Pool)
	// Test-only event/system clocks. Production recorder never accepts known_at.
	q, m, w, r := salesGolden()
	q.ShopID = f.shop
	m[0].ShopID = f.shop
	m[0].ChannelID = f.lazadaA
	m[0].AccountKey = "seller-0|vn"
	r[0].Order.ExternalOrderID = "GOLDEN21"
	r[0].Order.Currency = "VND"
	money := "9999999"
	r[0].Order.Total = &money
	r[0].ChannelID = f.lazadaA
	r[0].AccountKey = m[0].AccountKey
	mustSessionSQL(t, f.db.Pool, `UPDATE channels SET created_at=$2 WHERE id=$1::uuid`, f.lazadaA, q.T.Add(-24*time.Hour))
	variant := unifiedVariant(t, f)
	m[0].VariantID = variant
	m[0].ListingID = newSessionID()
	m[0].ID = testfixtures.ID(t, f.db.Pool, `INSERT INTO sales_mapping_versions(listing_id,shop_id,channel_id,variant_id,account_key,environment,generation,external_product_id,external_variant_id,external_sku,eligible,recorded_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,'seller-0|vn','production',1,'','remote','outside',true,$5) RETURNING id::text`, m[0].ListingID, f.shop, f.lazadaA, variant, m[0].RecordedAt)
	for _, window := range w {
		mustSessionSQL(t, f.db.Pool, `INSERT INTO sales_observation_windows(mapping_key,covered_from,covered_to,quota_state,orders_complete,source_separated,evidence_digest,recorded_at) VALUES($1::uuid,$2,$3,'available',true,true,repeat('a',64),$4)`, m[0].ID, window.From, window.To, window.KnownAt)
	}
	account := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_accounts(shop_id,channel_id,platform,environment,account_key) VALUES($1::uuid,$2::uuid,'lazada','production','seller-0|vn') RETURNING id::text`, f.shop, f.lazadaA)
	registry := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_registry(account_id,external_order_id) VALUES($1::uuid,'GOLDEN21') RETURNING id::text`, account)
	observation := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_observations(registry_id,fingerprint,external_revision,source_at,received_at,connection_generation,complete,payload) VALUES($1::uuid,$2,'1',$3,$4,1,true,$5::jsonb) RETURNING id::text`, registry, sessionHash(r[0].Order), r[0].Order.SourceAt, r[0].KnownAt, orderPayload(r[0].Order))
	mustSessionSQL(t, f.db.Pool, `UPDATE external_order_registry SET latest_observation_id=$2::uuid WHERE id=$1::uuid`, registry, observation)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO historical_order_imports(registry_id) VALUES($1::uuid)`, registry)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO external_order_deliveries(account_id,registry_id,observation_id,source,delivery_key,connection_generation,fingerprint) VALUES($1::uuid,$2::uuid,$3::uuid,'backfill','golden21',1,$4)`, account, registry, observation, sessionHash(r[0].Order))
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	feed, e := s.Export(ctx, f.admin, q)
	if e != nil || feed.Units == nil || *feed.Units != 3 || len(feed.Lines) != 1 {
		t.Fatal(feed, e)
	}
	order, e := NewUnifiedOrderService(f.db.Pool).ResolveUnified(ctx, f.admin, f.shop, "", registry)
	if e != nil {
		t.Fatal(e)
	}
	detail, e := NewUnifiedOrderService(f.db.Pool).DetailUnified(ctx, f.admin, f.shop, order.ID)
	if e != nil || detail.Commercial == nil || detail.Commercial.Order.Lines[0].Quantity != 3 || *order.TotalAmount != "9999999" {
		t.Fatal("Orders/feed reconciliation", detail, e)
	}
	if target := os.Getenv("SALES_FEED_FIXTURE_OUT"); target != "" {
		b, _ := json.Marshal(feed)
		if e = os.WriteFile(target, b, 0600); e != nil {
			t.Fatal(e)
		}
	}

	empty := r[0].Order
	empty.Revision = "2"
	empty.SourceAt = q.T.Add(25 * time.Hour)
	empty.Lines = nil
	empty.LinesComplete = false
	emptyID := testfixtures.ID(t, f.db.Pool, `INSERT INTO external_order_observations(registry_id,fingerprint,external_revision,source_at,received_at,connection_generation,complete,payload) VALUES($1::uuid,$2,'2',$3,$4,1,false,$5::jsonb) RETURNING id::text`, registry, sessionHash(empty), empty.SourceAt, q.T.Add(26*time.Hour), orderPayload(empty))
	mustSessionSQL(t, f.db.Pool, `UPDATE external_order_registry SET latest_observation_id=$2::uuid WHERE id=$1::uuid`, registry, emptyID)
	missing, e := s.Export(ctx, f.admin, q)
	if e != nil || missing.Units != nil || missing.State != "missing" {
		t.Fatal(missing, e)
	}
	sealed, e := s.Seal(ctx, f.admin, q)
	if e != nil || sealed.Units != nil || sealed.State != "missing" {
		t.Fatal("sealed false zero", sealed, e)
	}
	poisonedQuery := q
	poisonedQuery.T = poisonedQuery.T.Add(time.Minute)
	poisonedQuery.AsOf = poisonedQuery.T.Add(48 * time.Hour)
	current, err := s.Export(ctx, f.admin, poisonedQuery)
	if err != nil {
		t.Fatal(err)
	}
	poison := current
	poison.Version = "octoflow-sales/1"
	poison.State = "complete"
	zero := int64(0)
	poison.Units = &zero
	poison.Digest = "old-false-zero"
	payload, _ := json.Marshal(poison)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO sales_frozen_labels(shop_id,period_start,scope_digest,payload,digest) VALUES($1::uuid,$2,$3,$4::jsonb,$5)`, f.shop, poisonedQuery.T, current.ScopeDigest, payload, poison.Digest)
	if _, err = s.Seal(ctx, f.admin, poisonedQuery); !errors.Is(err, ErrSessionConflict) {
		t.Fatal("old false-zero seal returned", err)
	}
	if path := os.Getenv("SALES_FEED_EMPTY_OUT"); path != "" {
		b, _ := json.Marshal(sealed)
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("seal changed business")
	}
}
