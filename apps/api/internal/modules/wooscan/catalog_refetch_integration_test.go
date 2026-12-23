//go:build integration

package wooscan

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func TestCatalogR1RealWooReaderCanonicalRefetch(t *testing.T) {
	// Reuse the real signed Woo reader and fake native HTTP transport. The
	// onboarding worker performs real staging validation; no snapshot is seeded
	// as if raw adapter output were already canonical.
	f := newScanFixture(t, "ok")
	var rows []map[string]any
	if e := json.Unmarshal(f.native.doc["products"], &rows); e != nil {
		t.Fatal(e)
	}
	product := rows[0]
	product["attributes"] = []any{map[string]any{"name": "Color", "options": []string{"BLACK"}}, map[string]any{"name": "Size", "options": []string{"M"}}}
	product["global_unique_id"] = ""
	product["stock_quantity"] = nil
	product["date_modified_gmt"] = "2026-12-01T01:00:00.123456789"
	product["date_modified"] = "2026-12-01T08:00:00.123456789"
	store := func() {
		b, e := json.Marshal([]any{product})
		if e != nil {
			t.Fatal(e)
		}
		f.native.doc["products"] = b
	}
	store()
	drive(t, f)
	ctx := context.Background()
	var id string
	var body []byte
	if e := f.db.Pool.QueryRow(ctx, `SELECT id::text,normalized FROM onboarding_variant_snapshots WHERE external_variant_id='wc:p:100'`).Scan(&id, &body); e != nil {
		t.Fatal(e)
	}
	var staged onboarding.VariantSnapshot
	if e := json.Unmarshal(body, &staged); e != nil {
		t.Fatal(e)
	}
	raw, e := f.reader.ReadVariant(ctx, readScope(t, f), "100", "wc:p:100")
	if e != nil {
		t.Fatal(e)
	}
	if raw.ReasonCodes != nil || raw.Stock != nil || raw.SourceAt.Nanosecond() != 123456789 || staged.SourceAt.Nanosecond() != 123456000 || !staged.RequiresReview || !strings.Contains(string(body), "STOCK_UNKNOWN") {
		t.Fatal("fixture did not cross raw/canonical boundary", raw, staged)
	}
	review := onboarding.NewReviewService(f.db.Pool, nil)
	scope := onboarding.ReviewScopeInput{ShopID: f.shop, SessionRevision: "1", ReviewRevision: "1"}
	decision, e := review.Decide(ctx, f.actor, f.session.ID, "r1-decision", onboarding.ReviewDecisionInput{ReviewScopeInput: scope, Action: "create", Choices: []onboarding.ReviewChoice{{Kind: "create", Members: []string{id}, MetadataSourceID: id, UnitListingConfirmed: true, NewFamilyKey: "real-woo-family"}}})
	if e != nil {
		t.Fatal(e)
	}
	scope.ReviewRevision = decision.ReviewRevision
	selection := onboarding.ReviewPreviewInput{ReviewScopeInput: scope, DecisionIDs: []string{decision.ID}}
	p, e := review.Preview(ctx, f.actor, f.session.ID, "r1-review-preview", selection)
	if e != nil {
		t.Fatal(e)
	}
	receipt, e := review.Approve(ctx, f.actor, f.session.ID, "r1-approve", onboarding.ReviewApproveInput{ReviewPreviewInput: selection, PreviewID: p.ID, Digest: p.Digest, ConfirmCatalogOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	scope.ReviewRevision = receipt.ReviewRevision
	catalog := onboarding.NewCatalogService(f.db.Pool, map[string]onboarding.NativeReader{"woocommerce": f.reader})
	input := onboarding.CatalogPreviewInput{ReviewScopeInput: scope, DecisionIDs: selection.DecisionIDs}
	preview, e := catalog.CatalogPreview(ctx, f.actor, f.session.ID, "r1-catalog-preview", input)
	if e != nil {
		t.Fatal("unchanged raw detail must match validated staging", e)
	}
	if len(preview.Changes) != 1 || preview.Changes[0].Blocked {
		t.Fatal(preview)
	}
	commit := onboarding.CatalogCommitInput{CatalogPreviewInput: input, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true}
	for _, kind := range []string{"sku", "price", "stock", "revision", "title", "invalid_description"} {
		t.Run(kind, func(t *testing.T) {
			copyBytes, _ := json.Marshal(product)
			var original map[string]any
			_ = json.Unmarshal(copyBytes, &original)
			switch kind {
			case "sku":
				product["sku"] = "SKU-CHANGED"
			case "price":
				product["price"] = "100001"
			case "stock":
				product["stock_quantity"] = float64(3)
			case "revision":
				product["date_modified_gmt"] = "2026-12-01T01:00:01.123456789"
				product["date_modified"] = "2026-12-01T08:00:01.123456789"
			case "title":
				product["name"] = "Changed title"
			case "invalid_description":
				product["description"] = strings.Repeat("x", 17000)
			}
			store()
			_, e := catalog.CatalogCommit(ctx, f.actor, f.session.ID, "r1-changed-"+kind, commit)
			var problem *onboarding.CatalogProblem
			want := "CATALOG_SOURCE_CHANGED"
			if kind == "invalid_description" {
				want = "CATALOG_SOURCE_INVALID"
			}
			if !errors.As(e, &problem) || problem.Code != want {
				t.Fatal("wrong refusal", e, want)
			}
			if count(t, f, "product_variants") != 0 || count(t, f, "channel_listings") != 0 || count(t, f, "sync_events") != 0 {
				t.Fatal("rejected source wrote business")
			}
			product = original
			store()
		})
	}
	out, e := catalog.CatalogCommit(ctx, f.actor, f.session.ID, "r1-catalog-commit", commit)
	if e != nil || !out.CatalogOnly {
		t.Fatal("unchanged detail could not commit", out, e)
	}
	if count(t, f, "product_variants") != 1 || count(t, f, "channel_listings") != 1 || count(t, f, "sync_events") != 0 {
		t.Fatal("wrong catalog-only effect")
	}
	var zero bool
	if e = f.db.Pool.QueryRow(ctx, `SELECT on_hand=0 AND reserved=0 FROM inventory_balances`).Scan(&zero); e != nil || !zero {
		t.Fatal(zero, e)
	}
}
