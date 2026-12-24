package woocommerce

import "testing"

func TestWooTitleMatches(t *testing.T) {
	for _, tc := range []struct {
		core, remote string
		want         bool
	}{
		{"&denim", "&amp;denim", true}, {"H&M", "H&M", true}, {"A & B & C", "A &amp; B &amp; C", true},
		{"&denim", "&amp;amp;denim", false}, {"&denim", "denim", false}, {"&amp;denim", "&denim", false},
		{"A", "a", false}, {"X", "X ", false},
	} {
		if wooTitleMatches(tc.core, tc.remote) != tc.want {
			t.Errorf("%q -> %q", tc.core, tc.remote)
		}
	}
}

func TestRecoverWooSimpleDraft(t *testing.T) {
	job := wooProductJob{Operation: string(WooProductDraft), Attempt: 2, ProductID: "core", Version: 2, RemoteProductID: 116}
	core := wooCoreProduct{ID: "core", Name: "&denim", Description: "jeans", Version: 2, Variants: []wooCoreVariant{{ID: "blue", SKU: "BLUE", Price: 1266000}}, Media: []wooCoreMedia{{ID: "image"}}}
	remote := WooProduct{ID: 116, Status: "draft", Name: "&amp;denim", Description: "jeans", Slug: "octoflow-core-core", Type: "simple", SKU: "BLUE", RegularPrice: "1266000",
		MetaData: []WooMetaData{{Key: wooCoreProductMarker, Value: "core"}, {Key: wooCoreVariantMarker, Value: "blue"}}, Images: []WooProductImage{{ID: 115, Alt: wooMediaMarker + "image"}}}
	got, err := recoverWooSimpleDraft(job, core, remote)
	if err != nil || got.MappingState != "mapped" || len(got.Variants) != 1 || got.Variants[0].Identity != "wc:p:116" || got.InventoryOn {
		t.Fatalf("wrong recovery: %+v %v", got, err)
	}
	for label, change := range map[string]func(*WooProduct){
		"id": func(p *WooProduct) { p.ID++ }, "live": func(p *WooProduct) { p.Status = "publish" }, "sku": func(p *WooProduct) { p.SKU = "OTHER" },
		"marker": func(p *WooProduct) { p.MetaData = nil }, "variant": func(p *WooProduct) { p.MetaData = p.MetaData[:1] },
		"image": func(p *WooProduct) { p.Images = []WooProductImage{{ID: 115, Alt: "other"}} },
		"price": func(p *WooProduct) { p.RegularPrice = "1" }, "description": func(p *WooProduct) { p.Description = "wrong" },
		"title": func(p *WooProduct) { p.Name = "wrong" }, "slug": func(p *WooProduct) { p.Slug = "wrong" },
	} {
		p := remote
		change(&p)
		if _, err := recoverWooSimpleDraft(job, core, p); err == nil {
			t.Error(label)
		}
	}
	job.Attempt = 1
	if _, err := recoverWooSimpleDraft(job, core, remote); err == nil {
		t.Error("unexpected adoption on initial send")
	}
}
