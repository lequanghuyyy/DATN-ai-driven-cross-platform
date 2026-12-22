package shopify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestResumeFirstDraftMedia(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const gid = "gid://shopify/Product/1"
	db := &testfixtures.PermissionDatabase{}
	db.Allowed.Store(true)
	ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "22222222-2222-4222-8222-222222222222", ProductID: id})
	ctx, err := writegate.BindDraft(ctx, "33333333-3333-4333-8333-333333333333")
	if err != nil || !writegate.FirstDraft(ctx) {
		t.Fatal("missing draft permit")
	}
	media := coreProductMediaExport{ID: id, Bytes: []byte{1}, MIMEType: "image/jpeg", SHA256: strings.Repeat("a", 64)}
	for _, tc := range []struct{ name, expected string }{
		{"processing", "PRODUCT_MEDIA_PROCESSING"}, {"ready", ""}, {"legacy", ""}, {"missing-marker", "PRODUCT_MEDIA_CONFLICT"},
		{"wrong-gid", "MAPPING_CONFLICT"}, {"missing-product", "MAPPING_CONFLICT"}, {"active", "MAPPING_CONFLICT"},
		{"wrong-price", "MAPPING_CONFLICT"}, {"no-receipt", "MAPPING_CONFLICT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			product := coreProductExport{ID: id, Title: "Samantha", resumeMedia: tc.name != "no-receipt", expectedDraftID: gid,
				Variants: []coreVariantExport{{ID: id, SKU: "HM-634426-WHITE", Color: "WHITE", Size: "FREE", Price: 563000}}, Media: []coreProductMediaExport{media}}
			if tc.name == "legacy" {
				product.expectedDraftID = ""
			}
			if tc.name == "wrong-gid" {
				product.expectedDraftID = "gid://shopify/Product/2"
			}
			if tc.name == "wrong-price" {
				product.Variants[0].Price++
			}
			linked := false
			client := draftFixtureClient(t, media, tc.name, tc.expected == "", &linked)
			result, e := client.SetProduct(ctx, product)
			state, code, _ := productSyncOutcome(e, 1)
			if code != tc.expected || (e == nil && (!linked || result.ProductID != gid || result.Status != "DRAFT" || result.CreatedNew || len(result.Variants) != 1)) {
				t.Fatalf("state %s error %v", state, e)
			}
			if code == "MAPPING_CONFLICT" && state != "conflict" {
				t.Fatal("real conflict must not retry")
			}
			if tc.name == "processing" {
				var pending *pendingDraftMedia
				if !errors.As(e, &pending) || pending.productID != gid || state != "retrying" {
					t.Fatal("missing durable retry evidence")
				}
			}
		})
	}
}

func draftFixtureClient(t *testing.T, media coreProductMediaExport, mode string, allowLink bool, linked *bool) *APIClient {
	return authorityClient(gateHTTP(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		query := string(raw)
		data := ""
		switch {
		case strings.Contains(query, "OctoFlowShop"):
			data = `{"shop":{"id":"gid://shopify/Shop/888","name":"Fixture","myshopifyDomain":"fixture.myshopify.com","currencyCode":"VND"}}`
		case strings.Contains(query, "OctoFlowProductIDDefinition"):
			data = `{"metafieldDefinitions":{"nodes":[{"namespace":"octoflow","key":"core_product_id","type":{"name":"id"}}]}}`
		case strings.Contains(query, "OctoFlowSandboxProductByIdentifier"):
			data = `{"product":{"id":"gid://shopify/Product/1","status":"DRAFT","title":"Samantha","variants":{"nodes":[{"id":"gid://shopify/ProductVariant/2","inventoryItem":{"id":"gid://shopify/InventoryItem/3"},"sku":"HM-634426-WHITE","price":"563000","selectedOptions":[{"name":"Color","value":"WHITE"},{"name":"Size","value":"FREE"}]}]}}}`
			if mode == "active" {
				data = strings.Replace(data, "DRAFT", "ACTIVE", 1)
			}
			if mode == "missing-product" {
				data = `{"product":null}`
			}
		case strings.Contains(query, "OctoFlowProductMedia"):
			status, marker, links := "READY", coreProductMediaMarker(media), ""
			if mode == "processing" {
				status = "PROCESSING"
			}
			if mode == "missing-marker" {
				marker = "different"
			}
			if *linked {
				links = `{"id":"gid://shopify/MediaImage/4"}`
			}
			data = `{"product":{"id":"gid://shopify/Product/1","media":{"nodes":[{"__typename":"MediaImage","id":"gid://shopify/MediaImage/4","status":"` + status + `","alt":"` + marker + `"}]},"variants":{"nodes":[{"id":"gid://shopify/ProductVariant/2","sku":"HM-634426-WHITE","media":{"nodes":[` + links + `]}}]}}}`
		case strings.Contains(query, "OctoFlowAttachVariantImages") && !*linked && allowLink:
			*linked = true
			data = `{"productVariantsBulkUpdate":{"product":{"id":"gid://shopify/Product/1"},"productVariants":[{"id":"gid://shopify/ProductVariant/2"}]}}`
		default:
			t.Fatal("unexpected request, possibly a duplicate productSet or upload")
		}
		return authorityResponse(200, `{"data":`+data+`}`), nil
	}))
}
