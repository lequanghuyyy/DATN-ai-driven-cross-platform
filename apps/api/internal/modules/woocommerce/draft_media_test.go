package woocommerce

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"net/url"
	"testing"
)

func TestWooDraftMediaOrigin(t *testing.T) {
	const external = "https://callback.example.invalid/api/v1/webhooks/woocommerce"
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct{ env, internal, host string }{
		{"development", "http://wordpress", "api:8080"},
		{"development", "http://other", "callback.example.invalid"},
		{"development", "", "callback.example.invalid"},
		{"production", "http://wordpress", "callback.example.invalid"},
	} {
		w := WooProductSyncWorker{Config: config.WooCommerceConfig{AppEnvironment: tc.env, DevelopmentInternalURL: tc.internal, CallbackURL: external, WebhookSecret: "test-only"}}
		images, err := w.imagePayload(context.Background(), wooCoreProduct{ID: id, Media: []wooCoreMedia{{ID: id, MimeType: "image/jpeg"}}}, nil)
		if err != nil || len(images) != 1 {
			t.Fatal(err)
		}
		u, err := url.Parse(images[0]["src"].(string))
		if err != nil || u.Host != tc.host || u.Path != "/api/v1/integrations/woocommerce/product-media/"+id+"/"+id+".jpg" || u.Query().Get("signature") != wooMediaSignature("test-only", id, id, u.Query().Get("expires")) || w.Config.CallbackURL != external {
			t.Fatal("unexpected media URL")
		}
	}
}

func TestRejectedProductImageIsNotMappingConflict(t *testing.T) {
	for raw, want := range map[string]string{
		`{"code":"woocommerce_product_image_upload_error","message":"sensitive url"}`: "PRODUCT_IMAGE_DOWNLOAD_FAILED",
		`{"code":"product_invalid_sku"}`:                                              "PRODUCT_SKU_CONFLICT",
		`{"code":"rest_invalid_param"}`:                                               "PRODUCT_FIELDS_INVALID",
		`{"code":"untrusted"}`:                                                        "UPSTREAM_HTTP_ERROR",
		`non-json`:                                                                    "UPSTREAM_HTTP_ERROR",
	} {
		got := wooProductRejection([]byte(raw))
		if got != want || wooRequestRejected(got) != (want != "PRODUCT_SKU_CONFLICT") {
			t.Fatalf("want %s got %s", want, got)
		}
	}
}
