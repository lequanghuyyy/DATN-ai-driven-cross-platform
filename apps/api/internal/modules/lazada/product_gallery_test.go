package lazada

import (
	"fmt"
	"testing"
)

func TestColorGalleryForLazada(t *testing.T) {
	images := []ProductImage{
		{MediaID: "white", VariantID: "a", Checksum: "1"},
		{MediaID: "white", VariantID: "b", Checksum: "1"},
		{MediaID: "green", VariantID: "c", Checksum: "2", IsPrimary: true},
	}
	m := map[string]imageMapping{
		"white": {CoreChecksum: "1", Status: "ready", LazadaURL: "https://img.slatic.net/white.jpg"},
		"green": {CoreChecksum: "2", Status: "ready", LazadaURL: "https://img.slatic.net/green.jpg"},
	}
	state := assembleImageState("p", 1, images, m)
	gallery := readyImages(state, "")
	if !state.Ready || !state.PrimaryReady || state.ProductImages != 2 || state.Accepted != 3 || len(gallery) != 2 || gallery[0] != m["green"].LazadaURL {
		t.Fatalf("bad gallery %+v", state)
	}
	for _, v := range images {
		if got := readyImages(state, v.VariantID); len(got) != 1 || got[0] != m[v.MediaID].LazadaURL {
			t.Fatal("wrong SKU image")
		}
	}
	images = append(images, ProductImage{MediaID: "old", Checksum: "3"})
	if assembleImageState("p", 1, images, m).Ready {
		t.Fatal("must still prepare existing product images")
	}
	m["old"] = imageMapping{CoreChecksum: "3", Status: "ready", LazadaURL: "https://img.slatic.net/old.jpg"}
	state = assembleImageState("p", 1, images, m)
	if got := readyImages(state, ""); len(got) != 1 || got[0] != m["old"].LazadaURL {
		t.Fatal("legacy gallery changed")
	}
	delete(m, "green")
	state = assembleImageState("p", 1, images[:3], m)
	if state.Ready || state.PrimaryReady {
		t.Fatal("missing primary should block")
	}
	if empty := assembleImageState("p", 1, nil, nil); empty.Ready || empty.Issues[0].Code != "CORE_IMAGE_REQUIRED" {
		t.Fatal("empty product should block")
	}
}

func TestLazadaGalleryLimitKeepsAllSKUImages(t *testing.T) {
	var assets []ImageAsset
	for i := 0; i < 10; i++ {
		id := fmt.Sprint(i)
		assets = append(assets, ImageAsset{CoreMediaID: id, VariantID: id, Scope: "variant", Status: "ready", LazadaURL: "https://img.slatic.net/" + id + ".jpg"})
	}
	state := ProductImageState{Items: assets}
	if ok, _, _, _ := evaluateImageAssets(assets); !ok || len(readyImages(state, "")) != 8 || len(readyImages(state, "9")) != 1 {
		t.Fatal("product limit must not remove SKU images")
	}
}

func TestPackageOverridesRequireCurrentCompleteMeasurements(t *testing.T) {
	core := corePublicationProduct{Version: 3, Variants: []corePublicationVariant{{ID: "a"}, {ID: "b"}}}
	sku := SKUSpec{VariantID: "a", PackageLength: "30", PackageWidth: "20", PackageHeight: "5", PackageWeight: "0.3", PackageSource: "manual"}
	saved := persistedSpecification{Found: true, CoreVersion: 3, Spec: ProductSpec{SKUs: []SKUSpec{sku}}}
	if ids := validatedPackages(core, saved); len(ids) != 1 || ids[0] != "a" {
		t.Fatal("only the measured SKU should pass")
	}
	saved.Stale = true
	if len(validatedPackages(core, saved)) != 0 {
		t.Fatal("stale measurements accepted")
	}
	saved.Stale = false
	saved.Spec.SKUs[0].PackageWeight = ""
	if len(validatedPackages(core, saved)) != 0 {
		t.Fatal("incomplete measurements accepted")
	}
}
