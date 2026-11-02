package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const mediaTestProductID = "gid://shopify/Product/901"
const mediaTestVariantID = "gid://shopify/ProductVariant/902"
const mediaTestImageID = "gid://shopify/MediaImage/903"
const mediaTestCoreProductID = "10000000-0000-4000-8000-000000000001"
const mediaTestCoreVariantID = "20000000-0000-4000-8000-000000000001"
const mediaTestCoreImageID = "30000000-0000-4000-8000-000000000001"

func TestShopifyProductMediaUsesStagedUploadReadbackAndVariantAssociation(t *testing.T) {
	imageBytes := []byte("validated-image-bytes")
	digest := sha256.Sum256(imageBytes)
	media := coreProductMediaExport{ID: mediaTestCoreImageID, VariantID: mediaTestCoreVariantID, Position: 0,
		IsPrimary: true, MIMEType: "image/jpeg", SHA256: hex.EncodeToString(digest[:]), Bytes: imageBytes}
	marker := coreProductMediaMarker(media)
	readCount, uploadCount, updateCount, associateCount := 0, 0, 0, 0
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products","expires_in":3600}`), nil
		}
		if request.URL.Host == "shopify-staged-uploads.storage.googleapis.com" {
			uploadCount++
			if request.Method != http.MethodPost || request.Header.Get("X-Shopify-Access-Token") != "" {
				t.Fatal("staged image upload must use HTTPS POST without sending Shopify credentials")
			}
			if err := request.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("parse staged multipart upload: %v", err)
			}
			file, header, err := request.FormFile("file")
			if err != nil {
				t.Fatalf("staged upload file: %v", err)
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || string(data) != string(imageBytes) || header.Filename != mediaTestCoreImageID+".jpg" || request.FormValue("key") != "temporary-key" {
				t.Fatalf("staged upload payload mismatch: filename=%q key=%q data=%q err=%v", header.Filename, request.FormValue("key"), data, err)
			}
			return response(http.StatusCreated, ""), nil
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "OctoFlowProductMedia"):
			readCount++
			if readCount == 1 {
				return response(http.StatusOK, `{"data":{"product":{"id":"gid://shopify/Product/901","media":{"pageInfo":{"hasNextPage":false},"nodes":[]},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/902","sku":"MEDIA-SKU","media":{"pageInfo":{"hasNextPage":false},"nodes":[]}}]}}}}`), nil
			}
			linked := readCount >= 3
			variantMedia := `[]`
			if linked {
				variantMedia = `[{"id":"gid://shopify/MediaImage/903"}]`
			}
			return response(http.StatusOK, `{"data":{"product":{"id":"gid://shopify/Product/901","media":{"pageInfo":{"hasNextPage":false},"nodes":[{"__typename":"MediaImage","id":"gid://shopify/MediaImage/903","alt":"`+marker+`","status":"READY"}]},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/902","sku":"MEDIA-SKU","media":{"pageInfo":{"hasNextPage":false},"nodes":`+variantMedia+`}}]}}}}`), nil
		case strings.Contains(body.Query, "stagedUploadsCreate"):
			if strings.Contains(body.Query, "userErrors { code") || !strings.Contains(body.Query, "userErrors { field message }") {
				t.Fatalf("stagedUploadsCreate must select the Shopify UserError fields: %s", body.Query)
			}
			input := body.Variables["input"].([]any)
			if len(input) != 1 || input[0].(map[string]any)["resource"] != "PRODUCT_IMAGE" {
				t.Fatalf("unexpected staged upload input: %#v", body.Variables["input"])
			}
			return response(http.StatusOK, `{"data":{"stagedUploadsCreate":{"stagedTargets":[{"url":"https://shopify-staged-uploads.storage.googleapis.com/upload","resourceUrl":"https://shopify-staged-uploads.storage.googleapis.com/staged/image.jpg","parameters":[{"name":"key","value":"temporary-key"}]}],"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "OctoFlowAttachProductImages"):
			updateCount++
			images := body.Variables["media"].([]any)
			if len(images) != 1 || images[0].(map[string]any)["alt"] != marker || images[0].(map[string]any)["originalSource"] != "https://shopify-staged-uploads.storage.googleapis.com/staged/image.jpg" {
				t.Fatalf("unexpected product media payload: %#v", images)
			}
			return response(http.StatusOK, `{"data":{"productUpdate":{"product":{"id":"gid://shopify/Product/901"},"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "OctoFlowAttachVariantImages"):
			associateCount++
			variants := body.Variables["variants"].([]any)
			if len(variants) != 1 || variants[0].(map[string]any)["id"] != mediaTestVariantID || variants[0].(map[string]any)["mediaId"] != mediaTestImageID {
				t.Fatalf("unexpected variant media association: %#v", variants)
			}
			return response(http.StatusOK, `{"data":{"productVariantsBulkUpdate":{"product":{"id":"gid://shopify/Product/901"},"productVariants":[{"id":"gid://shopify/ProductVariant/902"}],"userErrors":[]}}}`), nil
		default:
			t.Fatalf("unexpected Shopify media query: %s", body.Query)
			return response(http.StatusBadRequest, `{}`), nil
		}
	}), time.Now)

	err := client.syncProductMedia(context.Background(), mediaTestCoreProductID, mediaTestProductID,
		[]coreProductMediaExport{media}, []coreVariantExport{{ID: mediaTestCoreVariantID, SKU: "MEDIA-SKU"}})
	if err != nil {
		t.Fatal(err)
	}
	if readCount != 3 || uploadCount != 1 || updateCount != 1 || associateCount != 1 {
		t.Fatalf("media calls: read=%d upload=%d productUpdate=%d variantUpdate=%d", readCount, uploadCount, updateCount, associateCount)
	}
}

func TestShopifyProductMediaRetryRecognizesStableMarker(t *testing.T) {
	imageBytes := []byte("validated-image-bytes")
	digest := sha256.Sum256(imageBytes)
	media := coreProductMediaExport{ID: mediaTestCoreImageID, MIMEType: "image/png", SHA256: hex.EncodeToString(digest[:]), Bytes: imageBytes}
	marker := coreProductMediaMarker(media)
	client := testClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/admin/oauth/access_token" {
			return response(http.StatusOK, `{"access_token":"token-fixture","scope":"write_products","expires_in":3600}`), nil
		}
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body.Query, "OctoFlowProductMedia") {
			t.Fatalf("retry unexpectedly mutated or staged media: %s", body.Query)
		}
		return response(http.StatusOK, `{"data":{"product":{"id":"gid://shopify/Product/901","media":{"pageInfo":{"hasNextPage":false},"nodes":[{"__typename":"MediaImage","id":"gid://shopify/MediaImage/904","alt":"`+marker+`","status":"READY"}]},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`), nil
	}), time.Now)
	if err := client.syncProductMedia(context.Background(), mediaTestCoreProductID, mediaTestProductID,
		[]coreProductMediaExport{media}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestShopifyStagedUploadURLRejectsUnsafeHostsAndProtocols(t *testing.T) {
	for _, test := range []struct {
		url   string
		valid bool
	}{
		{"https://shopify-staged-uploads.storage.googleapis.com/upload", true},
		{"https://bucket.s3.amazonaws.com/upload", true},
		{"http://shopify-staged-uploads.storage.googleapis.com/upload", false},
		{"https://127.0.0.1/upload", false},
		{"https://localhost/upload", false},
		{"https://attacker.example/upload", false},
		{"https://user:password@shopify-staged-uploads.storage.googleapis.com/upload", false},
		{"https://shopify-staged-uploads.storage.googleapis.com:8443/upload", false},
	} {
		if got := validShopifyStagedURL(test.url, true); got != test.valid {
			t.Errorf("validShopifyStagedURL(%q) = %v, want %v", test.url, got, test.valid)
		}
	}
}
