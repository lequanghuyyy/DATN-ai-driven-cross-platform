//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestNewProductShoes(t *testing.T)       { testShoeImport(t, true) }
func TestManualNewProductShoes(t *testing.T) { testShoeImport(t, false) }
func testShoeImport(t *testing.T, automatic bool) {
	ctx := context.Background()
	f := newSessionFixture(t)
	f.s = NewScanSessionService(f.db.Pool)
	sh, _ := sessionShopifyFixture(t, f)
	se := f.create(t, sh, f.lazadaA)
	matcher := matcherFunc(func(_ context.Context, q MatcherRequest) (MatcherResponse, error) {
		if q.Mode != "cross_channel" || len(q.Scopes) > 2 || len(q.Snapshots) > 4 {
			t.Fatal("unexpected matcher scope", q.Mode)
		}
		return goodMatcherResponse(q, false), nil
	})
	r := &reviewFixture{f: f, session: se, service: NewReviewService(f.db.Pool, matcher)}
	if endpoint := os.Getenv("AI03_TEST_MATCHER_URL"); endpoint != "" {
		client, err := NewHTTPMatcher(endpoint, os.Getenv("AI03_TEST_MATCHER_KEY"))
		if err != nil {
			t.Fatal(err)
		}
		r.service.matcher = client
	}
	n := &catalogNative{t: t, r: r, values: map[string]VariantSnapshot{}}
	sizeByID := map[string]string{}
	for _, scope := range se.Scopes {
		run := newSessionID()
		g, _ := strconv.ParseInt(scope.Generation, 10, 64)
		mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_source_runs(id,session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities,catalog_complete,status) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4,$5,'{}',true,'PARTIAL')`, run, se.ID, scope.ID, g, scope.IdentityHash)
		mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_scopes SET current_source_run_id=$2::uuid WHERE id=$1::uuid`, scope.ID, run)
		for _, size := range []string{"42", "43"} {
			id := newSessionID()
			sizeByID[id] = size
			v := VariantSnapshot{ProductID: "110", VariantID: "210" + size, Title: "Giày thể thao đa năng", SKU: "LZ-" + size, Status: "inactive", Currency: "VND", Attributes: map[string]string{"color_family": "Black", "size": "EU " + size}, ImageURLs: []string{}, Images: []ImageObservation{}, ReasonCodes: []string{}, RawAllowed: map[string]json.RawMessage{}, SourceAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
			if scope.ChannelID == sh {
				v.ProductID = "gid://shopify/Product/110"
				v.VariantID = "gid://shopify/ProductVariant/210" + size
				v.SKU = "SH-" + size
				v.Status = "DRAFT"
				v.Attributes = map[string]string{"Color": "Đen", "Size": "EU " + size}
				v.RawAllowed["source_metadata"] = json.RawMessage(`{"inventory_item_gid":"gid://shopify/InventoryItem/300` + size + `","selected_location_gid":"gid://shopify/Location/400","inventory_tracked":"true","shop_gid":"gid://shopify/Shop/888"}`)
				r.ids = append(r.ids, id)
			}
			n.values[scope.ChannelID+":"+v.ProductID+":"+v.VariantID] = v
			v, err := validateVariant(v)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(v)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'{}',$7,'[]',$8,$9)`, id, run, v.ProductID, v.VariantID, v.SKU, v.Status, b, v.SourceAt, sessionHash(v))
		}
	}
	r.before = sessionBusinessFingerprint(t, f.db.Pool)
	revision := "1"
	choices := []ReviewChoice{}
	if automatic {
		func() {
			in := groupingCommand{ReviewScopeInput: r.scope("1"), Action: "start"}
			for i := 0; i < 2; i++ {
				if _, err := r.service.groupCommand(ctx, f.admin, se.ID, "group-start", in); err != nil {
					t.Fatal(err)
				}
			}
			run, stop := context.WithCancel(ctx)
			defer stop()
			go r.service.RunGrouping(run)
			for i := 0; i < 80; i++ {
				time.Sleep(150 * time.Millisecond)
				page, err := r.service.Candidates(ctx, f.admin, f.shop, se.ID, "", "", "", 20)
				if err != nil || page.Grouping == nil || page.ReviewRevision != "1" {
					t.Fatal(err, page)
				}
				if page.Grouping.State == "ready" {
					result, e := r.service.productPage(ctx, f.admin, se.ID, r.scope("1"), 1, "LZ-42", "suggested", page.Grouping.Version)
					if e != nil || result.Count != 1 || len(result.Rows) != 1 || len(result.Rows[0].Lines) != 2 {
						t.Fatal(result, e)
					}
					if len(page.Grouping.Lines) != 2 || len(page.Grouping.Families) != 1 || len(page.Grouping.Families[0]) != 2 {
						t.Fatal(page.Grouping)
					}
					seen := map[string]bool{}
					for _, line := range result.Rows[0].Lines {
						if len(line) != 2 || sizeByID[line[0]] == "" || sizeByID[line[0]] != sizeByID[line[1]] || seen[sizeByID[line[0]]] {
							t.Fatal("wrong shoe size or duplicate", line)
						}
						seen[sizeByID[line[0]]] = true
						choices = append(choices, r.choice(line...))
					}
					return
				}
				if page.Grouping.State == "failed" {
					t.Fatal(page.Grouping)
				}
			}
			t.Fatal("not ready")
		}()
	} else {
		build, err := r.service.Build(ctx, f.admin, se.ID, newSessionID(), ReviewBuildInput{ReviewScopeInput: r.scope("1"), NewProduct: true, SourceIDs: r.ids})
		t.Log(build.Status)
		if err != nil || len(build.Groups) != 2 || build.Status != "NEW_PRODUCT/MATCHER_OK" {
			t.Fatal(err, build)
		}
		revision = build.ReviewRevision
		for _, group := range build.Groups {
			if len(group.Members) != 2 || group.Target != nil {
				t.Fatal(group)
			}
			choices = append(choices, r.choice(group.Members...))
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*ReviewChoice)
	}{
		{"different parents", func(c *ReviewChoice) { c.NewFamilyKey = "different" }},
		{"missing parent", func(c *ReviewChoice) { c.NewFamilyKey = "" }},
		{"mixed action", func(c *ReviewChoice) { c.Kind = "skip" }},
		{"missing confirmation", func(c *ReviewChoice) { c.UnitListingConfirmed = false }},
	} {
		invalid := append([]ReviewChoice{}, choices...)
		tc.change(&invalid[1])
		if _, e := r.service.Decide(ctx, f.admin, se.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(revision), Action: "create", Choices: invalid}); !errors.Is(e, ErrSessionInvalid) {
			t.Fatal(tc.name, e)
		}
	}
	if _, e := r.service.Build(ctx, f.admin, se.ID, newSessionID(), ReviewBuildInput{ReviewScopeInput: r.scope(revision), NewProduct: true, SourceIDs: choices[0].Members}); !errors.Is(e, ErrReviewGroup) {
		t.Fatal("mixed source accounts", e)
	}
	draft, err := r.service.Decide(ctx, f.admin, se.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(revision), Action: "create", Choices: choices})
	if err != nil {
		t.Fatal(err)
	}
	receipt := reviewApprove(t, r, draft.ReviewRevision, draft.ID)
	cat := &catalogFixture{r, NewCatalogService(f.db.Pool, map[string]NativeReader{"shopify": n, "lazada": n}), n, draft, receipt.ReviewRevision}
	plan := cat.preview(t)
	if len(plan.Changes) != 2 || plan.Changes[0].Blocked || plan.Changes[1].Blocked {
		t.Fatal(plan.Changes)
	}
	r.unchanged(t)
	key := newSessionID()
	result, err := cat.s.CatalogCommit(ctx, f.admin, se.ID, key, cat.input(plan))
	if err != nil || len(result.Changes) != 2 {
		t.Fatal(err, result)
	}
	a, b := result.Changes[0], result.Changes[1]
	if a.ProductID == "" || a.ProductID != b.ProductID || a.VariantID == b.VariantID || len(a.Links) != 2 || len(b.Links) != 2 {
		t.Fatal(result)
	}
	for _, change := range result.Changes {
		for _, link := range change.Links {
			if link.Active {
				t.Fatal("activated")
			}
		}
	}
	after := sessionBusinessFingerprint(t, f.db.Pool)
	again, e := cat.s.CatalogCommit(ctx, f.admin, se.ID, key, cat.input(plan))
	if e != nil || !again.Repeated || after != sessionBusinessFingerprint(t, f.db.Pool) {
		t.Fatal("catalog import replay changed state", e)
	}
}
