//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestReviewV102ShopsEffectiveRightsAndRevoke(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	directory := f.s
	check := func(actor string, manage bool) {
		t.Helper()
		out, e := directory.Shops(ctx, actor)
		if e != nil || len(out.Shops) != 1 || out.Shops[0].ShopID != f.shop || out.Shops[0].Name != "Authored shop" || out.Shops[0].CanManage != manage || len(out.Shops[0].ChannelIDs) != 3 {
			t.Fatalf("directory %#v %v", out, e)
		}
	}
	check(f.admin, true)
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET can_manage=true WHERE user_id=$1::uuid`, f.staff)
	check(f.staff, false)
	if _, e := directory.Create(ctx, f.staff, "staff-not-manager", f.input(f.woo)); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("STAFF manage flag granted write", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET can_manage=false WHERE user_id=$1::uuid`, f.admin)
	check(f.admin, false)
	if _, e := directory.Create(ctx, f.admin, "directory-not-grant", f.input(f.woo)); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("read-only directory granted write", e)
	}
	out, e := directory.Shops(ctx, f.outsider)
	if e != nil || len(out.Shops) != 0 {
		t.Fatal("outsider membership leaked", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET can_manage=true WHERE user_id=$1::uuid`, f.admin)
	session := f.create(t, f.woo)
	mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.admin)
	out, e = directory.Shops(ctx, f.admin)
	if e != nil || len(out.Shops) != 0 {
		t.Fatal("revoked membership visible", e)
	}
	if _, e = f.s.Get(ctx, f.admin, f.shop, session.ID); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("directory response cached access", e)
	}
	if _, e = NewReviewService(f.db.Pool, nil).Decisions(ctx, f.admin, f.shop, session.ID, "", 20); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("review read survived revoke", e)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE users SET is_active=false WHERE id=$1::uuid`, f.staff)
	if _, e = directory.Shops(ctx, f.staff); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("inactive actor discovered shops", e)
	}
}

func TestReviewV102ShopsChannelIsolationAndSingleShopGuard(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	p := f.db.Pool
	unknown, unbound := newSessionID(), newSessionID()
	mustSessionSQL(t, p, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$3::uuid,'ebay','Outside supported sources','marketplace','sandbox','connected'),($2::uuid,$3::uuid,'shopify','Missing native connection','website','development','connected')`, unknown, unbound, f.shop)
	mustSessionSQL(t, p, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, f.lazadaB)
	other, otherChannel := newSessionID(), newSessionID()
	mustSessionSQL(t, p, `INSERT INTO shops(id,name) VALUES($1::uuid,'Other shop')`, other)
	mustSessionSQL(t, p, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'lazada','Other seller','marketplace','production','connected')`, otherChannel, other)
	mustSessionSQL(t, p, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status) VALUES($1::uuid,$2::uuid,'other','vn','connected')`, otherChannel, other)
	before := sessionBusinessFingerprint(t, p)
	out, e := f.s.Shops(ctx, f.admin)
	if e != nil || len(out.Shops) != 1 || len(out.Shops[0].ChannelIDs) != 2 || contains(out.Shops[0].ChannelIDs, otherChannel) || contains(out.Shops[0].ChannelIDs, unknown) || contains(out.Shops[0].ChannelIDs, unbound) || contains(out.Shops[0].ChannelIDs, f.lazadaB) {
		t.Fatal("channel scope escaped", out, e)
	}
	if _, e = f.s.Create(ctx, f.admin, "still-single-shop", f.input(f.woo)); !errors.Is(e, ErrSingleShop) {
		t.Fatal("directory removed MVP guard", e)
	}
	if before != sessionBusinessFingerprint(t, p) {
		t.Fatal("directory wrote business state")
	}
}

func TestReviewV102MetadataLifecycleReplayAndAudit(t *testing.T) {
	r := newReviewFixture(t, false)
	ctx := context.Background()
	choice := r.choice(r.ids[0])
	choice.NewFamilyKey = "family-01"
	choice.MetadataOverride = &ReviewMetadataOverride{Name: textPointer("Tên nội bộ"), SKU: textPointer("INTERNAL-01")}
	in := ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "create", Reason: "Seller-selected internal metadata", Choices: []ReviewChoice{choice}}
	d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "override", in)
	if e != nil {
		t.Fatal(e)
	}
	assertOverride := func(c ReviewChoice) {
		t.Helper()
		if c.MetadataOverride == nil || *c.MetadataOverride.Name != "Tên nội bộ" || *c.MetadataOverride.SKU != "INTERNAL-01" || c.MetadataSourceID != r.ids[0] || c.NewFamilyKey != "family-01" {
			t.Fatal("override roundtrip changed choice", c)
		}
	}
	assertOverride(d.Choices[0])
	replay, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "override", in)
	if e != nil || !replay.Repeated || replay.ID != d.ID {
		t.Fatal("decision replay", e)
	}
	changed := in
	changed.Choices = append([]ReviewChoice{}, in.Choices...)
	changed.Choices[0].MetadataOverride = &ReviewMetadataOverride{SKU: textPointer("DIFFERENT")}
	if _, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "override", changed); !errors.Is(e, ErrSessionConflict) {
		t.Fatal("key payload overwrite", e)
	}
	page, e := r.service.Decisions(ctx, r.f.admin, r.f.shop, r.session.ID, "", 20)
	if e != nil || len(page.Items) != 1 {
		t.Fatal(e)
	}
	assertOverride(page.Items[0].Choices[0])
	preview, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "preview", ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}})
	if e != nil {
		t.Fatal(e)
	}
	assertOverride(preview.Changes[0])
	var b []byte
	if e = r.f.db.Pool.QueryRow(ctx, `SELECT evidence FROM onboarding_review_decisions WHERE id=$1::uuid`, d.ID).Scan(&b); e != nil {
		t.Fatal(e)
	}
	var proof reviewDecisionEvidence
	if json.Unmarshal(b, &proof) != nil || proof.Choices[0].Metadata == nil || proof.Choices[0].Metadata.Name != "Tên nội bộ" || proof.Choices[0].Metadata.SKU != "INTERNAL-01" {
		t.Fatal("override not frozen in proof")
	}
	if proof.Choices[0].Nodes[0].SKU != "SAME" || proof.Choices[0].Nodes[0].Title == "Tên nội bộ" {
		t.Fatal("source evidence overwritten")
	}
	receipt, e := r.service.Approve(ctx, r.f.admin, r.session.ID, "approve", ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}}, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true})
	if e != nil || receipt.ReviewRevision != "3" {
		t.Fatal(e)
	}
	var count int
	if e = r.f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_review_audit WHERE session_id=$1::uuid AND evidence::text LIKE '%INTERNAL-01%'`, r.session.ID).Scan(&count); e != nil || count < 3 {
		t.Fatal("override absent from audit", count, e)
	}
	r.unchanged(t)
}

func TestReviewV102MetadataCannotBypassIdentityOrOldCore(t *testing.T) {
	for _, mode := range []string{"match", "skip", "core_sku_collision", "rename_native_core_sku", "native_size_conflict", "blank_native_sku", "draft_request"} {
		t.Run(mode, func(t *testing.T) {
			r := newReviewFixture(t, mode == "match" || mode == "core_sku_collision" || mode == "rename_native_core_sku")
			ctx := context.Background()
			choice := r.choice(r.ids[0])
			choice.MetadataOverride = &ReviewMetadataOverride{Name: textPointer("New name"), SKU: textPointer("INTERNAL-NEW")}
			switch mode {
			case "match":
				choice.Kind = "match"
				choice.Target = &ReviewTarget{"core", r.core}
			case "skip":
				choice.Kind = "skip"
			case "core_sku_collision":
				choice.MetadataOverride.SKU = textPointer("SAME")
			case "native_size_conflict":
				choice.Members = append(choice.Members, r.ids[1])
				changeReviewSnapshot(t, r, r.ids[1], func(v *VariantSnapshot) { v.Attributes["Size"] = "L" })
			case "blank_native_sku":
				changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) { v.SKU = "" })
			case "draft_request":
				changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) {
					v.RawAllowed["source_metadata"] = json.RawMessage(`{"identity_kind":"request","source_platform":"tiki"}`)
				})
			}
			if _, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "bypass", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: choice.Kind, Choices: []ReviewChoice{choice}}); e == nil {
				t.Fatal("override bypassed rule")
			}
			r.unchanged(t)
		})
	}
}

func TestReviewV102MetadataStalePreviewAndRevocation(t *testing.T) {
	for _, mode := range []string{"core_inserted", "snapshot_changed", "stored_override_changed", "revoked", "stale_tab"} {
		t.Run(mode, func(t *testing.T) {
			r := newReviewFixture(t, false)
			ctx := context.Background()
			choice := r.choice(r.ids[0])
			choice.MetadataOverride = &ReviewMetadataOverride{SKU: textPointer("NEW-PLAN")}
			d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "draft", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "create", Choices: []ReviewChoice{choice}})
			if e != nil {
				t.Fatal(e)
			}
			preview, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "preview", ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}})
			if e != nil {
				t.Fatal(e)
			}
			switch mode {
			case "core_inserted":
				reviewCore(t, r, "NEW-PLAN", "M")
				r.before = sessionBusinessFingerprint(t, r.f.db.Pool)
			case "snapshot_changed":
				changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) { v.Title = "Changed source" })
			case "stored_override_changed":
				mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_review_decisions SET payload=jsonb_set(payload,'{choices,0,metadata_override,sku}','"CHANGED"') WHERE id=$1::uuid`, d.ID)
			case "revoked":
				mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, r.f.admin)
			case "stale_tab":
				if _, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "other", ReviewDecisionInput{ReviewScopeInput: r.scope(d.ReviewRevision), Action: "skip", Choices: []ReviewChoice{{Kind: "skip", Members: []string{r.ids[1]}}}}); e != nil {
					t.Fatal(e)
				}
			}
			if _, e = r.service.Approve(ctx, r.f.admin, r.session.ID, "approve", ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}}, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true}); e == nil {
				t.Fatal("stale override approved")
			}
			if mode != "revoked" {
				r.unchanged(t)
			}
		})
	}
}

func TestReviewV102MetadataBatchConflicts(t *testing.T) {
	for _, mode := range []string{"same_sku", "same_family_name"} {
		t.Run(mode, func(t *testing.T) {
			r := newReviewFixture(t, false)
			ctx := context.Background()
			ids := []string{}
			rev := "1"
			for i, id := range r.ids[:2] {
				c := r.choice(id)
				sku := "COLLISION"
				name := "Family A"
				if mode == "same_family_name" {
					if i == 1 {
						sku = "VARIANT-B"
						name = "Family B"
					} else {
						sku = "VARIANT-A"
					}
				}
				c.MetadataOverride = &ReviewMetadataOverride{Name: &name, SKU: &sku}
				d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(rev), Action: "create", Choices: []ReviewChoice{c}})
				if e != nil {
					t.Fatal(e)
				}
				ids = append(ids, d.ID)
				rev = d.ReviewRevision
			}
			if _, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "duplicate-metadata", ReviewPreviewInput{ReviewScopeInput: r.scope(rev), DecisionIDs: ids}); !errors.Is(e, ErrReviewGroup) {
				t.Fatal("inconsistent new catalog plan accepted", e)
			}
			r.unchanged(t)
		})
	}
}
