//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCutoverTikiVerifiedWarehouse(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	channel := newSessionID()
	v := unifiedVariant(t, f)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'tiki','Authored Tiki','marketplace','production','connected')`, channel, f.shop)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO tiki_connections(channel_id,shop_id,seller_id,sid,seller_name,status,credential_fingerprint) VALUES($1::uuid,$2::uuid,'5678','authored-sid','Authored','connected','authored-fingerprint')`, channel, f.shop)
	listing := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(id,channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,allocation_state) VALUES($1::uuid,$2::uuid,$3::uuid,'800','800','CORE-OLD-20',false,'excluded')`, listing, channel, v)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,inventory_type,warehouse_id,scope_generation,scope_verified_at) VALUES($1::uuid,$2::uuid,'800','TIKI800','CORE-OLD-20','backorder','90',1,clock_timestamp())`, listing, channel)
	se := f.create(t, channel)
	scope := se.Scopes[0]
	run := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_source_runs(id,session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities) VALUES($1::uuid,$2::uuid,$3::uuid,1,1,$4,'{}')`, run, se.ID, scope.ID, scope.IdentityHash)
	before := cutoverBusinessSnapshot(t, f.db.Pool)
	for _, mode := range []string{"valid", "valid_zero", "missing_warehouse", "generation", "unverified", "fbt", "duplicate", "draft", "unknown_reserved", "reserved_positive", "sellable_mismatch", "available_missing", "sellable_missing", "not_seller", "negative_quantity", "outside_only", "decode_error", "null_inventory", "object_inventory", "unknown_field", "metadata_decode_error"} {
		t.Run(mode, func(t *testing.T) {
			tx, e := f.db.Pool.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer rollbackSession(tx)
			metadata := map[string]string{"source_platform": "tiki", "identity_kind": "product", "tiki_sku": "TIKI800", "inventory_type": "backorder"}
			stocks := []SourceInventory{{Warehouse: "90", Kind: "seller", Sellable: cutoverN(20), Available: cutoverN(20), Reserved: cutoverN(0)}, {Warehouse: "outside", Kind: "seller", Sellable: cutoverN(999), Available: cutoverN(999), Reserved: cutoverN(0)}}
			status := "active"
			switch mode {
			case "missing_warehouse":
				_, e = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET warehouse_id=NULL WHERE listing_id=$1::uuid`, listing)
			case "generation":
				_, e = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET scope_generation=2 WHERE listing_id=$1::uuid`, listing)
			case "unverified":
				_, e = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET scope_verified_at=NULL WHERE listing_id=$1::uuid`, listing)
			case "fbt":
				metadata["inventory_type"] = "tiki"
			case "duplicate":
				stocks = append(stocks, stocks[0])
			case "draft":
				status = "draft"
			case "unknown_reserved":
				stocks[0].Reserved = nil
			case "reserved_positive":
				stocks[0].Reserved = cutoverN(1)
			case "sellable_mismatch":
				stocks[0].Available = cutoverN(19)
			case "available_missing":
				stocks[0].Available = nil
			case "sellable_missing":
				stocks[0].Sellable = nil
			case "not_seller":
				stocks[0].Kind = "fbl"
			case "negative_quantity":
				stocks[0].Sellable, stocks[0].Available = cutoverN(-1), cutoverN(-1)
			case "valid_zero":
				stocks[0].Sellable, stocks[0].Available = cutoverN(0), cutoverN(0)
			case "outside_only":
				stocks = stocks[1:]
			}
			if e != nil {
				t.Fatal(e)
			}
			m, _ := json.Marshal(metadata)
			if mode == "metadata_decode_error" {
				m = []byte(`{"source_platform":"tiki","identity_kind":"product","tiki_sku":"TIKI800","inventory_type":"backorder","seller_id":123}`)
			}
			st, _ := json.Marshal(stocks)
			switch mode {
			case "decode_error":
				// A complete first warehouse must not survive an error later in the array.
				st = []byte(`[{"warehouse_code":"90","kind":"seller","sellable_quantity":20,"available_quantity":20,"reserved_quantity":0},{"warehouse_code":"outside","kind":"seller","sellable_quantity":"invalid"}]`)
			case "null_inventory":
				st = []byte(`null`)
			case "object_inventory":
				st = []byte(`{"warehouse_code":"90"}`)
			case "unknown_field":
				st = []byte(`[{"warehouse_code":"90","kind":"seller","sellable_quantity":20,"available_quantity":20,"reserved_quantity":0,"unknown":true}]`)
			}
			snapshot := VariantSnapshot{ProductID: "800", VariantID: "800", SKU: "CORE-OLD-20", Status: status, Stock: cutoverN(999), RawAllowed: map[string]json.RawMessage{"source_metadata": m, "source_inventory": st}}
			b, _ := json.Marshal(snapshot)
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_variant_snapshots(run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,observed_stock,source_at,fingerprint) VALUES($1::uuid,'800','800','CORE-OLD-20',$2,'{}',$3,'[]',999,clock_timestamp(),repeat('a',64))`, run, status, b)
			if e != nil {
				t.Fatal(e)
			}
			out, e := cutoverTargetState(ctx, tx, cutoverSource{RunID: run, Generation: 1, AccountKey: "5678", InWriteScope: true}, CutoverTarget{ListingID: listing, ChannelID: channel, Platform: "tiki", ProductID: "800", VariantID: "800", SKU: "CORE-OLD-20"}, orderDBTime(t, f))
			if e != nil {
				t.Fatal(e)
			}
			out.Proposed = cutoverN(20)
			row := calculateCutover(CutoverRow{Targets: []CutoverTarget{out}}, cutoverCount(cutoverN(47)))
			if mode == "valid" || mode == "valid_zero" {
				want := int64(20)
				if mode == "valid_zero" {
					want = 0
				}
				if len(out.Issues) > 0 || out.Observed == nil || *out.Observed != want || !row.Reviewable {
					t.Fatal(out)
				}
				out.Proposed = cutoverN(0)
				zero := calculateCutover(CutoverRow{Targets: []CutoverTarget{out}}, cutoverCount(cutoverN(47)))
				if mode == "valid" && (zero.Reviewable || !contains(zero.Issues, "TIKI_ZERO_CONSENT_REQUIRED")) {
					t.Fatal(zero)
				}
				if mode == "valid_zero" && (!zero.Reviewable || zero.Targets[0].TikiZeroConsentRequired) {
					t.Fatal(zero)
				}
				out.TikiZeroConsented = true
				zero = calculateCutover(CutoverRow{Targets: []CutoverTarget{out}}, cutoverCount(cutoverN(47)))
				if !zero.Reviewable {
					t.Fatal(zero)
				}
			} else {
				if len(out.Issues) == 0 || row.Reviewable {
					t.Fatalf("unverified warehouse/policy reviewable with aggregate 999: %+v", row)
				}
				if mode != "draft" && (out.Observed != nil || !contains(out.Issues, "STOCK_READBACK_MISSING_OR_STALE") || !contains(out.Issues, "INVENTORY_POLICY_UNVERIFIED")) {
					t.Fatalf("unsafe stock retained: %+v", out)
				}
				out.Proposed, out.TikiZeroConsented = cutoverN(0), true
				if zero := calculateCutover(CutoverRow{Targets: []CutoverTarget{out}}, cutoverCount(cutoverN(47))); zero.Reviewable {
					t.Fatal("consent bypassed invalid evidence", zero)
				}
			}
		})
	}
	if before != cutoverBusinessSnapshot(t, f.db.Pool) {
		t.Fatal("warehouse preview changed business data")
	}
}
