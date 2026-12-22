package shopify

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const stagedUploadsCreateMutation = `mutation OctoFlowStageProductImages($input: [StagedUploadInput!]!) {
  stagedUploadsCreate(input: $input) {
    stagedTargets { url resourceUrl parameters { name value } }
    userErrors { field message }
  }
}`

const productMediaReadQuery = `query OctoFlowProductMedia($id: ID!) {
  product(id: $id) {
    id
    media(first: 250) {
      pageInfo { hasNextPage }
      nodes { __typename ... on MediaImage { id alt status } }
    }
    variants(first: 250) {
      pageInfo { hasNextPage }
      nodes { id sku media(first: 250) { pageInfo { hasNextPage } nodes { id } } }
    }
  }
}`

const productUpdateMediaMutation = `mutation OctoFlowAttachProductImages($product: ProductUpdateInput!, $media: [CreateMediaInput!]) {
  productUpdate(product: $product, media: $media) {
    product { id }
    userErrors { field message }
  }
}`

const productVariantsMediaMutation = `mutation OctoFlowAttachVariantImages($productId: ID!, $variants: [ProductVariantsBulkInput!]!) {
  productVariantsBulkUpdate(productId: $productId, variants: $variants, allowPartialUpdates: false) {
    product { id }
    productVariants { id }
    userErrors { code field }
  }
}`

type stagedUploadParameter struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type stagedUploadTarget struct {
	URL         string                  `json:"url"`
	ResourceURL string                  `json:"resourceUrl"`
	Parameters  []stagedUploadParameter `json:"parameters"`
}

type shopifyProductMedia struct {
	ID     string `json:"id"`
	Alt    string `json:"alt"`
	Status string `json:"status"`
}

type shopifyProductMediaSnapshot struct {
	ID    string `json:"id"`
	Media struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			TypeName string `json:"__typename"`
			shopifyProductMedia
		} `json:"nodes"`
	} `json:"media"`
	Variants struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		Nodes []struct {
			ID    string `json:"id"`
			SKU   string `json:"sku"`
			Media struct {
				PageInfo struct {
					HasNextPage bool `json:"hasNextPage"`
				} `json:"pageInfo"`
				Nodes []struct {
					ID string `json:"id"`
				} `json:"nodes"`
			} `json:"media"`
		} `json:"nodes"`
	} `json:"variants"`
}

// syncProductMedia only adds or associates media owned by Core. It never deletes or
// reorders Shopify media, and uses a stable alt marker to recover after a lost response.
func (c *APIClient) syncProductMedia(ctx context.Context, coreProductID, productID string, coreMedia []coreProductMediaExport, coreVariants []coreVariantExport, resumeOnly bool) error {
	if len(coreMedia) == 0 {
		return nil
	}
	if !productGIDPattern.MatchString(productID) || !productUUIDPattern.MatchString(coreProductID) || len(coreMedia) > 100 {
		return &ClientError{Code: "PRODUCT_MEDIA_INVALID"}
	}
	if err := c.requireScopes(ctx, "read_products", "write_products"); err != nil {
		return err
	}
	for _, variant := range coreVariants {
		if variant.SKU == "" || !productUUIDPattern.MatchString(variant.ID) {
			return &ClientError{Code: "PRODUCT_MEDIA_INVALID"}
		}
	}

	snapshot, err := c.readProductMedia(ctx, productID)
	if err != nil {
		return err
	}
	remoteByMarker := make(map[string]shopifyProductMedia)
	for _, remote := range snapshot.Media.Nodes {
		if remote.TypeName != "MediaImage" || !strings.HasPrefix(remote.Alt, "octoflow-core-media:") {
			continue
		}
		if !mediaGIDPattern.MatchString(remote.ID) {
			return &ClientError{Code: "PRODUCT_READBACK_INVALID"}
		}
		if _, duplicate := remoteByMarker[remote.Alt]; duplicate {
			return &ClientError{Code: "PRODUCT_MEDIA_CONFLICT"}
		}
		remoteByMarker[remote.Alt] = remote.shopifyProductMedia
	}

	missing := make([]coreProductMediaExport, 0, len(coreMedia))
	for _, media := range coreMedia {
		if !validCoreMediaExport(media) {
			return &ClientError{Code: "PRODUCT_MEDIA_INVALID"}
		}
		if _, exists := remoteByMarker[coreProductMediaMarker(media)]; !exists {
			missing = append(missing, media)
		}
	}
	if len(missing) > 0 && resumeOnly {
		return &ClientError{Code: "PRODUCT_MEDIA_CONFLICT"}
	}
	if len(missing) > 0 {
		targets, err := c.createProductMediaTargets(ctx, missing)
		if err != nil {
			return err
		}
		inputs := make([]map[string]string, 0, len(missing))
		for i, media := range missing {
			if err := c.uploadStagedProductMedia(ctx, targets[i], media); err != nil {
				return err
			}
			inputs = append(inputs, map[string]string{
				"originalSource":   targets[i].ResourceURL,
				"mediaContentType": "IMAGE",
				"alt":              coreProductMediaMarker(media),
			})
		}
		var response struct {
			ProductUpdate struct {
				Product *struct {
					ID string `json:"id"`
				} `json:"product"`
				UserErrors []struct {
					Field   []string `json:"field"`
					Message string   `json:"message"`
				} `json:"userErrors"`
			} `json:"productUpdate"`
		}
		// Adding media is not replayed automatically: a later durable retry first reads the
		// marker and only creates media that is still absent.
		if err := c.mutation(ctx, productUpdateMediaMutation, map[string]any{
			"product": map[string]any{"id": productID}, "media": inputs,
		}, false, &response); err != nil {
			return err
		}
		if len(response.ProductUpdate.UserErrors) > 0 {
			return &ClientError{Code: "PRODUCT_MEDIA_ATTACH_REJECTED"}
		}
		if response.ProductUpdate.Product == nil || response.ProductUpdate.Product.ID != productID {
			return &ClientError{Code: "API_REJECTED"}
		}
		snapshot, err = c.readProductMedia(ctx, productID)
		if err != nil {
			return err
		}
		remoteByMarker, err = coreMediaReadbackMap(snapshot)
		if err != nil {
			return err
		}
	}
	for _, media := range coreMedia {
		remote, exists := remoteByMarker[coreProductMediaMarker(media)]
		if !exists || !mediaGIDPattern.MatchString(remote.ID) {
			return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
		}
		if remote.Status == "FAILED" {
			return &ClientError{Code: "PRODUCT_MEDIA_FAILED"}
		}
		if remote.Status != "READY" {
			return &ClientError{Code: "PRODUCT_MEDIA_PROCESSING", Retryable: true}
		}
	}

	coreVariantByID := make(map[string]coreVariantExport, len(coreVariants))
	for _, variant := range coreVariants {
		// Core variants are joined by SKU below; variant IDs are retained on the media row.
		coreVariantByID[variant.ID] = variant
	}
	selectedMedia := make(map[string]coreProductMediaExport)
	selectedRanks := make(map[string]int)
	for _, media := range coreMedia {
		if _, exists := coreVariantByID[media.VariantID]; media.VariantID != "" && !exists {
			return &ClientError{Code: "PRODUCT_MEDIA_INVALID"}
		}
		for _, variant := range coreVariants {
			rank := 0
			switch {
			case media.VariantID == variant.ID:
				rank = 3
			case media.ColorCode != "" && media.ColorCode == variant.Color:
				rank = 2
			case media.VariantID == "" && media.ColorCode == "":
				rank = 1
			}
			if rank == 0 {
				continue
			}
			current, exists := selectedMedia[variant.SKU]
			if !exists || rank > selectedRanks[variant.SKU] || rank == selectedRanks[variant.SKU] && ((media.IsPrimary && !current.IsPrimary) || media.IsPrimary == current.IsPrimary && media.Position < current.Position) {
				selectedMedia[variant.SKU], selectedRanks[variant.SKU] = media, rank
			}
		}
	}

	remoteVariantBySKU := make(map[string]struct {
		ID       string
		MediaIDs map[string]struct{}
	}, len(snapshot.Variants.Nodes))
	for _, remote := range snapshot.Variants.Nodes {
		if !variantGIDPattern.MatchString(remote.ID) || remote.SKU == "" || remote.Media.PageInfo.HasNextPage {
			return &ClientError{Code: "PRODUCT_READBACK_INVALID"}
		}
		if _, duplicate := remoteVariantBySKU[remote.SKU]; duplicate {
			return &ClientError{Code: "MAPPING_CONFLICT"}
		}
		mediaIDs := make(map[string]struct{}, len(remote.Media.Nodes))
		for _, item := range remote.Media.Nodes {
			if mediaGIDPattern.MatchString(item.ID) {
				mediaIDs[item.ID] = struct{}{}
			}
		}
		remoteVariantBySKU[remote.SKU] = struct {
			ID       string
			MediaIDs map[string]struct{}
		}{remote.ID, mediaIDs}
	}

	variantInputs := make([]map[string]string, 0, len(selectedMedia))
	wantAssociations := make(map[string]string, len(selectedMedia))
	for sku, media := range selectedMedia {
		remoteVariant, exists := remoteVariantBySKU[sku]
		remoteImage, imageExists := remoteByMarker[coreProductMediaMarker(media)]
		if !exists || !imageExists || !mediaGIDPattern.MatchString(remoteImage.ID) {
			return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
		}
		if remoteImage.Status == "FAILED" {
			return &ClientError{Code: "PRODUCT_MEDIA_FAILED"}
		}
		if remoteImage.Status != "READY" {
			return &ClientError{Code: "PRODUCT_MEDIA_PROCESSING", Retryable: true}
		}
		if _, alreadyLinked := remoteVariant.MediaIDs[remoteImage.ID]; alreadyLinked {
			wantAssociations[remoteVariant.ID] = remoteImage.ID
			continue
		}
		if len(remoteVariant.MediaIDs) > 0 {
			// Preserve Shopify-owned image associations when a seller added one outside Core.
			continue
		}
		variantInputs = append(variantInputs, map[string]string{"id": remoteVariant.ID, "mediaId": remoteImage.ID})
		wantAssociations[remoteVariant.ID] = remoteImage.ID
	}
	if len(variantInputs) > 0 {
		var response struct {
			ProductVariantsBulkUpdate struct {
				Product *struct {
					ID string `json:"id"`
				} `json:"product"`
				ProductVariants []struct {
					ID string `json:"id"`
				} `json:"productVariants"`
				UserErrors []struct {
					Code string `json:"code"`
				} `json:"userErrors"`
			} `json:"productVariantsBulkUpdate"`
		}
		if err := c.mutation(ctx, productVariantsMediaMutation, map[string]any{
			"productId": productID, "variants": variantInputs,
		}, true, &response); err != nil {
			return err
		}
		updated := response.ProductVariantsBulkUpdate.ProductVariants
		if len(response.ProductVariantsBulkUpdate.UserErrors) > 0 || response.ProductVariantsBulkUpdate.Product == nil ||
			response.ProductVariantsBulkUpdate.Product.ID != productID || len(updated) != len(variantInputs) {
			return &ClientError{Code: "API_REJECTED"}
		}
	}
	if len(wantAssociations) > 0 {
		snapshot, err = c.readProductMedia(ctx, productID)
		if err != nil {
			return err
		}
		for _, remote := range snapshot.Variants.Nodes {
			wantMediaID, shouldHave := wantAssociations[remote.ID]
			if !shouldHave {
				continue
			}
			found := false
			for _, linked := range remote.Media.Nodes {
				if linked.ID == wantMediaID {
					found = true
				}
			}
			if !found {
				return &ClientError{Code: "PRODUCT_READBACK_MISMATCH"}
			}
		}
	}
	return nil
}

func (c *APIClient) readProductMedia(ctx context.Context, productID string) (shopifyProductMediaSnapshot, error) {
	var response struct {
		Product *shopifyProductMediaSnapshot `json:"product"`
	}
	if err := c.query(ctx, productMediaReadQuery, map[string]any{"id": productID}, &response); err != nil {
		return shopifyProductMediaSnapshot{}, err
	}
	if response.Product == nil || response.Product.ID != productID || response.Product.Media.PageInfo.HasNextPage ||
		response.Product.Variants.PageInfo.HasNextPage {
		return shopifyProductMediaSnapshot{}, &ClientError{Code: "INCOMPLETE_PAGINATION"}
	}
	return *response.Product, nil
}

func (c *APIClient) createProductMediaTargets(ctx context.Context, media []coreProductMediaExport) ([]stagedUploadTarget, error) {
	input := make([]map[string]string, 0, len(media))
	for _, item := range media {
		extension := ".jpg"
		if item.MIMEType == "image/png" {
			extension = ".png"
		}
		input = append(input, map[string]string{
			"filename":   "octoflow-" + item.ID + extension,
			"mimeType":   item.MIMEType,
			"httpMethod": "POST",
			"resource":   "PRODUCT_IMAGE",
		})
	}
	var response struct {
		StagedUploadsCreate struct {
			StagedTargets []stagedUploadTarget `json:"stagedTargets"`
			UserErrors    []struct {
				Field   []string `json:"field"`
				Message string   `json:"message"`
			} `json:"userErrors"`
		} `json:"stagedUploadsCreate"`
	}
	if err := c.mutation(ctx, stagedUploadsCreateMutation, map[string]any{"input": input}, true, &response); err != nil {
		return nil, err
	}
	if len(response.StagedUploadsCreate.UserErrors) > 0 {
		return nil, &ClientError{Code: "PRODUCT_MEDIA_STAGE_REJECTED"}
	}
	if len(response.StagedUploadsCreate.StagedTargets) != len(media) {
		return nil, &ClientError{Code: "API_REJECTED"}
	}
	for _, target := range response.StagedUploadsCreate.StagedTargets {
		if !validShopifyStagedURL(target.URL, true) || !validShopifyStagedURL(target.ResourceURL, false) || len(target.Parameters) == 0 || len(target.Parameters) > 128 {
			return nil, &ClientError{Code: "PRODUCT_MEDIA_TARGET_INVALID"}
		}
	}
	return response.StagedUploadsCreate.StagedTargets, nil
}

func (c *APIClient) uploadStagedProductMedia(ctx context.Context, target stagedUploadTarget, media coreProductMediaExport) error {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	seen := make(map[string]struct{}, len(target.Parameters))
	for _, parameter := range target.Parameters {
		if parameter.Name == "" || len(parameter.Name) > 128 || len(parameter.Value) > 16<<10 {
			return &ClientError{Code: "PRODUCT_MEDIA_TARGET_INVALID"}
		}
		if _, duplicate := seen[parameter.Name]; duplicate {
			return &ClientError{Code: "PRODUCT_MEDIA_TARGET_INVALID"}
		}
		seen[parameter.Name] = struct{}{}
		if err := writer.WriteField(parameter.Name, parameter.Value); err != nil {
			return &ClientError{Code: "PRODUCT_MEDIA_UPLOAD_FAILED", Retryable: true}
		}
	}
	extension := ".jpg"
	if media.MIMEType == "image/png" {
		extension = ".png"
	}
	file, err := writer.CreateFormFile("file", filepath.Base(media.ID+extension))
	if err != nil {
		return &ClientError{Code: "PRODUCT_MEDIA_UPLOAD_FAILED"}
	}
	if _, err := file.Write(media.Bytes); err != nil {
		return &ClientError{Code: "PRODUCT_MEDIA_UPLOAD_FAILED"}
	}
	if err := writer.Close(); err != nil {
		return &ClientError{Code: "PRODUCT_MEDIA_UPLOAD_FAILED"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.URL, &body)
	if err != nil {
		return &ClientError{Code: "PRODUCT_MEDIA_TARGET_INVALID"}
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := writegate.CheckContext(ctx); err != nil {
		return err
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &ClientError{Code: "PRODUCT_MEDIA_UPLOAD_FAILED", Retryable: true}
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &ClientError{Code: "PRODUCT_MEDIA_UPLOAD_FAILED", Retryable: response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500}
	}
	return nil
}

func coreMediaReadbackMap(snapshot shopifyProductMediaSnapshot) (map[string]shopifyProductMedia, error) {
	byMarker := make(map[string]shopifyProductMedia)
	for _, remote := range snapshot.Media.Nodes {
		if remote.TypeName != "MediaImage" || !strings.HasPrefix(remote.Alt, "octoflow-core-media:") {
			continue
		}
		if !mediaGIDPattern.MatchString(remote.ID) {
			return nil, &ClientError{Code: "PRODUCT_READBACK_INVALID"}
		}
		if _, duplicate := byMarker[remote.Alt]; duplicate {
			return nil, &ClientError{Code: "PRODUCT_MEDIA_CONFLICT"}
		}
		byMarker[remote.Alt] = remote.shopifyProductMedia
	}
	return byMarker, nil
}

func validCoreMediaExport(media coreProductMediaExport) bool {
	if !productUUIDPattern.MatchString(media.ID) || len(media.Bytes) == 0 || len(media.Bytes) > 5<<20 ||
		(media.MIMEType != "image/jpeg" && media.MIMEType != "image/png") || len(media.SHA256) != 64 {
		return false
	}
	for _, char := range media.SHA256 {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}

func coreProductMediaMarker(media coreProductMediaExport) string {
	return "octoflow-core-media:" + media.ID + ":" + media.SHA256
}

func validShopifyStagedURL(raw string, uploadTarget bool) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" || net.ParseIP(host) != nil {
		return false
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return false
	}
	isGoogle := host == "storage.googleapis.com" || strings.HasSuffix(host, ".storage.googleapis.com")
	isAmazon := strings.HasSuffix(host, ".amazonaws.com")
	isShopify := strings.HasSuffix(host, ".shopifycloud.com") || strings.HasSuffix(host, ".shopify.com") || strings.HasSuffix(host, ".shopifycdn.com")
	if uploadTarget {
		return isGoogle || isAmazon || strings.HasSuffix(host, ".shopifycloud.com")
	}
	return isGoogle || isAmazon || isShopify
}
