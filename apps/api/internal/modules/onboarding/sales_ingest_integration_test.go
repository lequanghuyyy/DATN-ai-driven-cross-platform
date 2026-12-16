//go:build integration

package onboarding

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
	"strings"
	"testing"
	"time"
)

func signSalesTest(b []byte, key []byte) string {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}
func TestSalesSignedCollectionToExport(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewSalesFeedService(f.db.Pool)
	variant := unifiedVariant(t, f)
	listing := testfixtures.ID(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,allocation_state) VALUES($1::uuid,$2::uuid,'parent21','remote21','CORE-OLD-20',true,'excluded') RETURNING id::text`, f.lazadaA, variant)
	var mapping string
	var from, now time.Time
	if e := f.db.Pool.QueryRow(ctx, `SELECT id::text,recorded_at,clock_timestamp() FROM sales_mapping_versions WHERE listing_id=$1::uuid ORDER BY recorded_at DESC,id DESC LIMIT 1`, listing).Scan(&mapping, &from, &now); e != nil {
		t.Fatal(e)
	}
	// All clocks below are real DB values. No received_at/known_at override.
	zero, qty, no := int64(0), int64(9), false
	in := SalesCollection{ActorID: f.admin, ShopID: f.shop, ChannelID: f.lazadaA, AccountKey: "seller-0|vn", Environment: "production", Generation: 1, MappingKey: mapping, From: from, To: now, Available: &qty, OrdersComplete: true, SourceSeparated: true, OrderReadDigest: strings.Repeat("a", 64), InventoryReadDigest: strings.Repeat("b", 64)}
	in.Orders = []OrderEvidence{{SalesOrigin: "natural", ExternalOrderID: "SIGNED21", Revision: "1", CreatedAt: &now, SourceAt: now, State: "open", Status: "pending", Currency: "VND", Test: &no, LinesComplete: true, ExpectedLineCount: 1, Lines: []OrderLineEvidence{{ID: "item21", ProductID: "parent21", VariantID: "remote21", SKU: "CORE-OLD-20", Status: "pending", Quantity: 3, Cancelled: &zero}}}}
	key := []byte(strings.Repeat("k", 32))
	raw, _ := json.Marshal(in)
	sig := signSalesTest(raw, key)
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	if _, e := s.IngestSigned(ctx, f.admin, raw, strings.Repeat("0", 64), key); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("bad signature accepted", e)
	}
	if orderCount(t, f, "external_order_observations") != 0 {
		t.Fatal("rejected source wrote inbox")
	}
	receipt, e := s.IngestSigned(ctx, f.admin, raw, sig, key)
	if e != nil || len(receipt.Orders) != 1 {
		t.Fatal(receipt, e)
	}
	if receipt.RecordedAt.Before(now) {
		t.Fatal("backdated knowledge")
	}
	if _, e = s.IngestSigned(ctx, f.admin, raw, sig, key); e != nil {
		t.Fatal("retry", e)
	}
	if orderCount(t, f, "external_order_observations") != 1 {
		t.Fatal("duplicate source revision")
	}
	var cutoff time.Time
	if e = f.db.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&cutoff); e != nil {
		t.Fatal(e)
	}
	out, e := s.Export(ctx, f.admin, SalesQuery{ShopID: f.shop, T: from, AsOf: cutoff})
	if e != nil || out.Units != nil || out.State != "missing" || len(out.Lines) != 1 || out.Lines[0].Units != 3 || out.Lines[0].Reason != "" {
		t.Fatal("signed source/export", out, e)
	}
	// A short genuine read does not pretend to cover the full target day.
	if len(out.Coverage) == 0 || out.Coverage[0].CoveredSeconds >= 86400 {
		t.Fatal("invented full-day coverage", out)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("ingest posted order or stock")
	}
	bad := in
	bad.ChannelID = f.lazadaB
	b, _ := json.Marshal(bad)
	if _, e = s.IngestSigned(ctx, f.admin, b, signSalesTest(b, key), key); !errors.Is(e, ErrConnectionChanged) {
		t.Fatal("wrong channel", e)
	}
	bad = in
	bad.To = now.Add(time.Hour)
	b, _ = json.Marshal(bad)
	if _, e = s.IngestSigned(ctx, f.admin, b, signSalesTest(b, key), key); !errors.Is(e, ErrSessionInvalid) {
		t.Fatal("future evidence", e)
	}
	bad = in
	bad.Orders = append([]OrderEvidence(nil), in.Orders...)
	bad.Orders[0].ExternalOrderID = "UNKNOWN21"
	bad.Orders[0].SalesOrigin = ""
	b, _ = json.Marshal(bad)
	if _, e = s.IngestSigned(ctx, f.admin, b, signSalesTest(b, key), key); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&cutoff); e != nil {
		t.Fatal(e)
	}
	out, e = s.Export(ctx, f.admin, SalesQuery{ShopID: f.shop, T: from, AsOf: cutoff})
	if e != nil || out.State != "quarantined_source" || out.Units != nil {
		t.Fatal("non-test inferred natural", out, e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.admin)
	if _, e = s.IngestSigned(ctx, f.admin, raw, sig, key); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("revoked collector", e)
	}
}

func TestSalesR2RecorderUsesSameTieOrder(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	s := NewSalesFeedService(f.db.Pool)
	variant := unifiedVariant(t, f)
	listing := newSessionID()
	a, b := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	var now time.Time
	if e := f.db.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{b, a} {
		mustSessionSQL(t, f.db.Pool, `INSERT INTO sales_mapping_versions(id,listing_id,shop_id,channel_id,variant_id,account_key,environment,generation,external_product_id,external_variant_id,external_sku,eligible,recorded_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,'seller-0|vn','production',1,'','remote','outside',true,$6)`, id, listing, f.shop, f.lazadaA, variant, now.Add(-time.Minute))
	}
	w := SalesWindow{MappingKey: a, From: now.Add(-30 * time.Second), To: now, Quota: "available", OrdersComplete: true, Separated: true}
	if e := s.RecordWindow(ctx, f.admin, f.shop, w, strings.Repeat("a", 64)); !errors.Is(e, ErrConnectionChanged) {
		t.Fatal("stale tied key accepted", e)
	}
	w.MappingKey = b
	if e := s.RecordWindow(ctx, f.admin, f.shop, w, strings.Repeat("b", 64)); e != nil {
		t.Fatal("max tied key rejected", e)
	}
	out, e := s.Export(ctx, f.admin, SalesQuery{ShopID: f.shop, T: now, AsOf: now})
	if e != nil || len(out.PinnedMappings) != 1 || out.PinnedMappings[0].ID != b {
		t.Fatal("recorder/export disagree", out, e)
	}
}
