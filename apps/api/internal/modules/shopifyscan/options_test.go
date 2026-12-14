package shopifyscan

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

var collisionNames = []string{"vendor", "barcode", "shop_gid", "selected_location_gid", "inventory_item_gid", "inventory_tracked", "Color", "option:vendor", "metadata:vendor", "source_metadata", "location:gid://shopify/Location/1"}

func snapshotMetadata(t *testing.T, v onboarding.VariantSnapshot) map[string]string {
	t.Helper()
	var metadata map[string]string
	if e := json.Unmarshal(v.RawAllowed["source_metadata"], &metadata); e != nil {
		t.Fatal(e)
	}
	return metadata
}

func checkOptionNamespaces(t *testing.T, v onboarding.VariantSnapshot, options map[string]string) {
	t.Helper()
	if !reflect.DeepEqual(v.Attributes, options) {
		t.Fatalf("option names/values lost: got=%v want=%v", v.Attributes, options)
	}
	var rawOptions map[string]string
	if e := json.Unmarshal(v.RawAllowed["attributes"], &rawOptions); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(rawOptions, options) {
		t.Fatal("raw options no longer lossless")
	}
	metadata := snapshotMetadata(t, v)
	expected := map[string]string{"vendor": "Authored Brand", "barcode": "8938505974190", "shop_gid": "gid://shopify/Shop/900", "selected_location_gid": "gid://shopify/Location/1", "inventory_item_gid": "gid://shopify/InventoryItem/101", "inventory_tracked": "true"}
	for k, x := range expected {
		if metadata[k] != x {
			t.Fatalf("metadata overwritten %s: %q", k, metadata[k])
		}
	}
	if v.Stock == nil || *v.Stock != 3 || metadata["location:gid://shopify/Location/1"] != `{"available":3,"committed":2,"on_hand":5}` {
		t.Fatal("location stock or metadata changed")
	}
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	var consumer onboarding.VariantSnapshot
	if e = json.Unmarshal(b, &consumer); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(consumer.Attributes, options) || !reflect.DeepEqual(snapshotMetadata(t, consumer), metadata) {
		t.Fatal("typed consumer roundtrip lost namespace")
	}
}

func TestShopifyScanOptionMetadataNamespaces(t *testing.T) {
	f := newNativeHTTP(t, "ok")
	var variants []variant
	if e := json.Unmarshal(f.doc["catalog"], &variants); e != nil {
		t.Fatal(e)
	}
	for _, name := range collisionNames {
		t.Run(name, func(t *testing.T) {
			v := variants[0]
			v.SelectedOptions = []struct{ Name, Value string }{{Name: name, Value: " option value Ω "}}
			r := New(fixtureConfig(), nil, fixtureClient(f))
			mapped, _, e := r.mapVariant(context.Background(), onboarding.ReadScope{AccountKey: "gid://shopify/Shop/900"}, v)
			if e != nil {
				t.Fatal(e)
			}
			checkOptionNamespaces(t, mapped, map[string]string{name: " option value Ω "})
		})
	}
	t.Run("duplicate_option", func(t *testing.T) {
		v := variants[0]
		v.SelectedOptions = []struct{ Name, Value string }{{Name: "vendor", Value: "one"}, {Name: "vendor", Value: "two"}}
		_, _, e := New(fixtureConfig(), nil, fixtureClient(f)).mapVariant(context.Background(), onboarding.ReadScope{AccountKey: "gid://shopify/Shop/900"}, v)
		var failure *onboarding.ReadFailure
		if !errors.As(e, &failure) || failure.Code != "SHOPIFY_VARIANT_OPTIONS_INVALID" {
			t.Fatalf("duplicate options accepted: %v", e)
		}
	})
}
