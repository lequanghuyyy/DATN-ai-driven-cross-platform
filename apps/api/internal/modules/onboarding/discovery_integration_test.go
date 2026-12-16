//go:build integration

package onboarding

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDiscoveryLegacyScopeAndReadOnly(t *testing.T) {
	c := newCutoverFixture(t, true)
	s := NewDiscoveryService(c.f.db.Pool)
	ctx := context.Background()
	q := DiscoveryQuery{ShopID: c.f.shop, Limit: 1}
	before := sessionBusinessFingerprint(t, c.f.db.Pool)
	a, e := s.Inventory(ctx, c.f.admin, c.se.ID, q)
	if e != nil || len(a.Items) != 1 || len(a.Items[0].Listings) != 1 {
		t.Fatal(a, e)
	}
	if a.Items[0].VariantID != c.variant || a.Items[0].Listings[0].ListingID != c.listing || !a.SelectionOnly {
		t.Fatal(a)
	}
	var receipts int
	c.f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_catalog_identities`).Scan(&receipts)
	if receipts != 0 {
		t.Fatal(receipts)
	}
	// Real legacy listing on another channel of the same SKU is budget context,
	// never an implicit write target of this session.
	mustSessionSQL(t, c.f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,allocation_state) VALUES($1::uuid,$2::uuid,'old-parent','old-variant','OLD-OTHER',true,'participating')`, c.f.lazadaA, c.variant)
	before = sessionBusinessFingerprint(t, c.f.db.Pool)
	a, e = s.Inventory(ctx, c.f.admin, c.se.ID, q)
	if e != nil || len(a.Items[0].Listings) != 2 {
		t.Fatal(a, e)
	}
	for _, l := range a.Items[0].Listings {
		if l.ChannelID == c.f.lazadaA && (l.InWriteScope || len(l.Issues) == 0) {
			t.Fatal(l)
		}
	}
	if before != sessionBusinessFingerprint(t, c.f.db.Pool) {
		t.Fatal("read wrote tables")
	}
	for _, actor := range []string{c.f.staff, c.f.outsider} {
		if _, e = s.Inventory(ctx, actor, c.se.ID, q); !errors.Is(e, ErrSessionForbidden) {
			t.Fatal(e)
		}
	}
	q.ShopID = newSessionID()
	if _, e = s.Inventory(ctx, c.f.admin, c.se.ID, q); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	q.ShopID = c.f.shop
	mustSessionSQL(t, c.f.db.Pool, `UPDATE woocommerce_connections SET site_url='http://changed.invalid' WHERE channel_id=$1::uuid`, c.f.woo)
	a, e = s.Inventory(ctx, c.f.admin, c.se.ID, q)
	if e != nil {
		t.Fatal(e)
	}
	for _, l := range a.Items[0].Listings {
		if l.ChannelID == c.f.woo && (l.InWriteScope || len(l.Issues) == 0) {
			t.Fatal("stale generation selectable", l)
		}
	}
	mustSessionSQL(t, c.f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, c.f.admin)
	if _, e = s.Inventory(ctx, c.f.admin, c.se.ID, q); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
}
func TestDiscoveryCheckpointRecoveryPaginationAndActors(t *testing.T) {
	h := newHandoffFixture(t, false, 47)
	h.confirm(t)
	c := h.c
	ctx := context.Background()
	s := NewDiscoveryService(c.f.db.Pool)
	q := DiscoveryQuery{ShopID: c.f.shop, Kind: "preview", Limit: 1}
	c.preview(t, "another-24-preview")
	before := sessionBusinessFingerprint(t, c.f.db.Pool)
	a, e := s.Checkpoints(ctx, c.f.admin, c.se.ID, q)
	if e != nil || len(a.Items) != 1 || a.NextAfter == "" || a.Items[0].Status != "RECORDED" || !a.Items[0].RequiresDetailRead {
		t.Fatal(a, e)
	}
	q.After = a.NextAfter
	q.AsOf = a.AsOf
	b, e := s.Checkpoints(ctx, c.f.admin, c.se.ID, q)
	if e != nil || len(b.Items) != 1 || b.Items[0].ID == a.Items[0].ID {
		t.Fatal(b, e)
	}
	if !strings.Contains(b.Items[0].DetailURL, c.se.ID) {
		t.Fatal(b)
	}
	q.After = ""
	q.AsOf = time.Time{}
	q.Kind = "execution"
	ex, e := s.Checkpoints(ctx, c.f.admin, c.se.ID, q)
	if e != nil || len(ex.Items) != 1 || ex.Items[0].ID != h.job.ID {
		t.Fatal(ex, e)
	}
	if _, e = h.s.ReadHandoff(ctx, c.f.admin, c.se.ID, ex.Items[0].ID, c.f.shop); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, c.f.db.Pool, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, c.f.shop, c.f.outsider)
	other, e := s.Checkpoints(ctx, c.f.outsider, c.se.ID, q)
	if e != nil || len(other.Items) != 0 {
		t.Fatal(other, e)
	}
	if _, e = s.Checkpoints(ctx, c.f.staff, c.se.ID, q); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal(e)
	}
	mustSessionSQL(t, c.f.db.Pool, `INSERT INTO onboarding_history_jobs(session_id,scope_id,actor_id,request_key,request_digest,session_revision,orders_from,orders_to) VALUES($1::uuid,$2::uuid,$3::uuid,'history24',repeat('a',64),1,'2026-01-01','2026-01-02')`, c.se.ID, c.se.Scopes[0].ID, c.f.admin)
	q.Kind = "backfill"
	jobs, e := s.Checkpoints(ctx, c.f.staff, c.se.ID, q)
	if e != nil || len(jobs.Items) != 1 {
		t.Fatal(jobs, e)
	}
	before = sessionBusinessFingerprint(t, c.f.db.Pool)
	for _, kind := range []string{"backfill", "preview", "execution"} {
		q.Kind = kind
		if _, e = s.Checkpoints(ctx, c.f.admin, c.se.ID, q); e != nil {
			t.Fatal(e)
		}
	}
	if before != sessionBusinessFingerprint(t, c.f.db.Pool) {
		t.Fatal("checkpoint read wrote state")
	}
	mustSessionSQL(t, c.f.db.Pool, `UPDATE onboarding_sessions SET status='CANCELLED',revision=revision+1 WHERE id=$1::uuid`, c.se.ID)
	q.Kind = "execution"
	ex, e = s.Checkpoints(ctx, c.f.admin, c.se.ID, q)
	if e != nil || !ex.Items[0].Stale {
		t.Fatal(ex, e)
	}
	if _, e = s.Inventory(ctx, c.f.admin, c.se.ID, q); !errors.Is(e, ErrSessionExpired) {
		t.Fatal(e)
	}
	q.After = "bad"
	if _, e = s.Checkpoints(ctx, c.f.admin, c.se.ID, q); !errors.Is(e, ErrSessionInvalid) {
		t.Fatal(e)
	}
}

func TestDiscoveryInventoryKeysetAndCutoff(t *testing.T) {
	f := newSessionFixture(t)
	se := f.create(t, f.woo)
	ctx := context.Background()
	s := NewDiscoveryService(f.db.Pool)
	add := func(sku, channel string) string {
		v := reviewCore(t, &reviewFixture{f: f}, sku, "M")
		mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,allocation_state) VALUES($1::uuid,$2::uuid,$3::text,$3::text,$3::text,true,'participating')`, channel, v, sku)
		return v
	}
	add("PAGING-A", f.woo)
	add("PAGING-B", f.woo)
	outside := add("OUTSIDE-CHANNEL", f.lazadaB)
	q := DiscoveryQuery{ShopID: f.shop, Limit: 1}
	a, e := s.Inventory(ctx, f.admin, se.ID, q)
	if e != nil || len(a.Items) != 1 || a.NextAfter == "" {
		t.Fatal(a, e)
	}
	late := ""
	q.After = a.NextAfter
	q.DirectoryRevision = a.DirectoryRevision
	q.AsOf = a.AsOf
	b, e := s.Inventory(ctx, f.admin, se.ID, q)
	if e != nil || len(b.Items) != 1 || b.Items[0].VariantID == a.Items[0].VariantID || b.Items[0].VariantID == late || b.Items[0].VariantID == outside || b.NextAfter != "" {
		t.Fatal(b, e)
	}
	late = add("CREATED-LATER", f.woo)
	if _, e = s.Inventory(ctx, f.admin, se.ID, q); !errors.Is(e, ErrSessionStale) {
		t.Fatal("changed directory cursor accepted", e)
	}
	q.DirectoryRevision = ""
	q.After = ""
	q.AsOf = time.Time{}
	q.Limit = 50
	all, e := s.Inventory(ctx, f.admin, se.ID, q)
	if e != nil || len(all.Items) != 3 {
		t.Fatal(all, e)
	}
	q.Limit = 51
	if _, e = s.Inventory(ctx, f.admin, se.ID, q); !errors.Is(e, ErrSessionInvalid) {
		t.Fatal(e)
	}
}
