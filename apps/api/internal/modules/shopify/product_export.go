package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"html"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const maxShopifyProductVariants = 2048

var productUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type coreProductExport struct {
	resumeMedia     bool
	expectedDraftID string
	ID              string
	CoreID          string // Database identity; sandbox ID is a separate remote custom identifier.
	Title           string
	Description     string
	CatalogMetadata string
	Vendor          string
	ProductType     string
	Currency        string
	Status          string
	SyncVersion     int64
	Variants        []coreVariantExport
	Media           []coreProductMediaExport
}

type coreVariantExport struct {
	ID      string
	SKU     string
	Color   string
	Size    string
	Price   int64
	Barcode string
}

type coreProductMediaExport struct {
	ID        string
	VariantID string
	ColorCode string
	Position  int
	IsPrimary bool
	MIMEType  string
	SHA256    string
	Bytes     []byte
}

type ProductPushResult struct {
	ProductID      string               `json:"product_id"`
	CreatedNew     bool                 `json:"created_new,omitempty"`
	Title          string               `json:"title"`
	Status         string               `json:"status"`
	VariantCount   int                  `json:"variant_count"`
	ProductVersion int64                `json:"product_version,omitempty"`
	Variants       []ProductPushVariant `json:"variants,omitempty"`
}

type ProductPushVariant struct {
	SKU                        string `json:"sku"`
	VariantID                  string `json:"variant_id"`
	InventoryItemID            string `json:"inventory_item_id,omitempty"`
	InventoryTracked           bool   `json:"inventory_tracked"`
	ConfiguredLocationHasLevel bool   `json:"configured_location_has_level"`
}

// productForExport reads the product and its selected variants from one read-only snapshot so a price
// edit cannot split the Shopify payload across two Core catalogue versions.
func (r *Repository) productForExport(ctx context.Context, channelID, productID string) (coreProductExport, error) {
	if r == nil || r.pool == nil || !productUUIDPattern.MatchString(channelID) || !productUUIDPattern.MatchString(productID) {
		return coreProductExport{}, ErrProductInvalid
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return coreProductExport{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	product := coreProductExport{ID: strings.ToLower(productID), Variants: make([]coreVariantExport, 0), Media: make([]coreProductMediaExport, 0)}
	var description, vendor pgtype.Text
	err = tx.QueryRow(ctx, `SELECT id::text,name,description,brand,category,currency,status,shopify_sync_version,catalog_metadata::text
		FROM products WHERE id=$1::uuid`, productID).Scan(&product.ID, &product.Title, &description,
		&vendor, &product.ProductType, &product.Currency, &product.Status, &product.SyncVersion, &product.CatalogMetadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return coreProductExport{}, ErrProductNotFound
	}
	if err != nil {
		return coreProductExport{}, err
	}
	if description.Valid {
		product.Description = description.String
	}
	if vendor.Valid {
		product.Vendor = vendor.String
	}

	rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku,v.color,v.size,v.price_minor,v.barcode,
		COALESCE(cp.override_amount::text,''),COALESCE(cp.currency,'')
		FROM product_variants v LEFT JOIN channel_variant_prices cp ON cp.channel_id=$2::uuid AND cp.variant_id=v.id
		WHERE v.product_id=$1::uuid AND publication_selected($2,v.product_id,v.id) ORDER BY v.sku,v.id`, productID, channelID)
	if err != nil {
		return coreProductExport{}, err
	}
	for rows.Next() {
		var variant coreVariantExport
		var price pgtype.Int8
		var barcode pgtype.Text
		var overrideAmount, overrideCurrency string
		if err := rows.Scan(&variant.ID, &variant.SKU, &variant.Color, &variant.Size, &price, &barcode, &overrideAmount, &overrideCurrency); err != nil {
			rows.Close()
			return coreProductExport{}, err
		}
		if price.Valid {
			variant.Price = price.Int64
		}
		if overrideAmount != "" {
			if overrideCurrency != product.Currency {
				rows.Close()
				return coreProductExport{}, ErrCurrencyMismatch
			}
			amount, ok := new(big.Rat).SetString(overrideAmount)
			if !ok || !amount.IsInt() || amount.Sign() < 0 || !amount.Num().IsInt64() {
				rows.Close()
				return coreProductExport{}, ErrProductInvalid
			}
			variant.Price = amount.Num().Int64()
		} else if !price.Valid {
			rows.Close()
			return coreProductExport{}, ErrProductInvalid
		}
		if barcode.Valid {
			variant.Barcode = barcode.String
		}
		product.Variants = append(product.Variants, variant)
		if len(product.Variants) > maxShopifyProductVariants {
			rows.Close()
			return coreProductExport{}, ErrProductInvalid
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return coreProductExport{}, err
	}
	rows.Close()
	mediaRows, err := tx.Query(ctx, `SELECT id::text,COALESCE(variant_id::text,''),COALESCE(color_code,''),position,is_primary,mime_type,sha256,image_data
		FROM product_media m WHERE m.product_id=$1::uuid
        AND (m.variant_id IS NULL OR publication_selected($2,m.product_id,m.variant_id))
        AND (m.color_code IS NULL OR EXISTS(SELECT FROM product_variants v WHERE v.product_id=m.product_id
            AND v.color=m.color_code AND publication_selected($2,m.product_id,v.id)))
        ORDER BY variant_id NULLS FIRST,position,id`, productID, channelID)
	if err != nil {
		return coreProductExport{}, err
	}
	mediaByVariant := make(map[string]struct{})
	var mediaBytes int64
	for mediaRows.Next() {
		var media coreProductMediaExport
		if err := mediaRows.Scan(&media.ID, &media.VariantID, &media.ColorCode, &media.Position, &media.IsPrimary, &media.MIMEType, &media.SHA256, &media.Bytes); err != nil {
			mediaRows.Close()
			return coreProductExport{}, err
		}
		if !productUUIDPattern.MatchString(media.ID) || len(media.Bytes) == 0 || len(media.Bytes) > 5<<20 ||
			(media.MIMEType != "image/jpeg" && media.MIMEType != "image/png") {
			mediaRows.Close()
			return coreProductExport{}, ErrProductInvalid
		}
		if media.VariantID != "" {
			if !productUUIDPattern.MatchString(media.VariantID) {
				mediaRows.Close()
				return coreProductExport{}, ErrProductInvalid
			}
			mediaByVariant[media.VariantID] = struct{}{}
		}
		digest := sha256.Sum256(media.Bytes)
		if hex.EncodeToString(digest[:]) != strings.TrimSpace(media.SHA256) {
			mediaRows.Close()
			return coreProductExport{}, ErrProductInvalid
		}
		mediaBytes += int64(len(media.Bytes))
		product.Media = append(product.Media, media)
		if len(product.Media) > 100 || mediaBytes > 50<<20 {
			mediaRows.Close()
			return coreProductExport{}, ErrProductInvalid
		}
	}
	if err := mediaRows.Err(); err != nil {
		mediaRows.Close()
		return coreProductExport{}, err
	}
	mediaRows.Close()
	if err := tx.Commit(ctx); err != nil {
		return coreProductExport{}, err
	}
	if product.Title == "" || product.Status == "archived" || len(product.Variants) == 0 {
		return coreProductExport{}, ErrProductInvalid
	}
	for _, variant := range product.Variants {
		if variant.SKU == "" || variant.Color == "" || variant.Size == "" || variant.Price < 0 {
			return coreProductExport{}, ErrProductInvalid
		}
	}
	for variantID := range mediaByVariant {
		found := false
		for _, variant := range product.Variants {
			if variant.ID == variantID {
				found = true
				break
			}
		}
		if !found {
			return coreProductExport{}, ErrProductInvalid
		}
	}
	return product, nil
}

func (a *ShopifyAdapter) PushProduct(ctx context.Context, productID string) (ProductPushResult, error) {
	return a.PushProductVersion(ctx, productID, 0)
}

// PushProductVersion refuses an outdated durable job before contacting Shopify and verifies
// that Core did not advance while the remote mutation was in flight.
func (a *ShopifyAdapter) PushProductVersion(ctx context.Context, productID string, expectedVersion int64) (ProductPushResult, error) {
	return a.pushProductVersion(ctx, productID, expectedVersion, "")
}

func (a *ShopifyAdapter) pushProductVersion(ctx context.Context, productID string, expectedVersion int64, jobID string) (ProductPushResult, error) {
	if a == nil || !a.config.Enabled || a.client == nil || a.repo == nil {
		return ProductPushResult{}, ErrShopifyNotConnected
	}
	if !a.config.ProductWriteEnabled {
		return ProductPushResult{}, ErrProductWriteDisabled
	}
	connection, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain)
	if err != nil {
		return ProductPushResult{}, err
	}
	if _, err := a.Channel(ctx, connection.ChannelID); err != nil {
		return ProductPushResult{}, err
	}
	if issue, err := hmcatalog.CheckChannel(ctx, a.repo.pool, productID, connection.ChannelID, nil); err != nil {
		return ProductPushResult{}, err
	} else if issue.Code != "" {
		return ProductPushResult{}, ErrProductInvalid
	}
	ctx = writegate.Bind(ctx, a.repo.pool, writegate.Target{ChannelID: connection.ChannelID, ProductID: productID})
	if e := listingidentity.CatalogRewriteAllowed(ctx, a.repo.pool, connection.ChannelID, productID); e != nil {
		return ProductPushResult{}, e
	}
	if err := writegate.CheckContext(ctx); err != nil {
		return ProductPushResult{}, err
	}
	product, err := a.repo.productForExport(ctx, connection.ChannelID, productID)
	if err != nil {
		return ProductPushResult{}, err
	}
	if expectedVersion > 0 && product.SyncVersion != expectedVersion {
		return ProductPushResult{}, ErrProductSyncSuperseded
	}
	if jobID != "" && writegate.FirstDraft(ctx) {
		// Attempt evidence survives a manual retry (attempt_count resets).
		// Legacy processing receipts lack a GID. Require the exact media markers too.
		err = a.repo.pool.QueryRow(ctx, `SELECT count(*)>0, COALESCE(max(e.evidence->>'media_draft_id'),'')
			FROM channel_publication_evidence e
			JOIN channel_publication_attempts t ON t.id=e.attempt_id
			JOIN channel_publication_requests r ON r.id=t.request_id
			WHERE r.shopify_product_sync_job_id=$1::uuid AND r.channel_id=$2::uuid
				AND r.product_id=$3::uuid AND r.product_version=$4 AND r.operation IN ('draft','retry')
				AND e.evidence_type='catalog_sync' AND e.evidence->>'connector'='shopify'
				AND e.evidence->>'safe_error_code'='PRODUCT_MEDIA_PROCESSING'
			HAVING count(DISTINCT e.evidence->>'media_draft_id')<=1`,
			jobID, connection.ChannelID, product.ID, product.SyncVersion).Scan(&product.resumeMedia, &product.expectedDraftID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ProductPushResult{}, &ClientError{Code: "MAPPING_CONFLICT"}
		}
		if err != nil {
			return ProductPushResult{}, err
		}
	}
	shop, err := a.client.Shop(ctx)
	if err != nil {
		a.recordFailure(ctx, err)
		return ProductPushResult{}, err
	}
	if !strings.EqualFold(shop.MyshopifyDomain, a.config.ShopDomain) {
		return ProductPushResult{}, &ClientError{Code: "API_REJECTED"}
	}
	if shop.CurrencyCode != "VND" || connection.Currency != "VND" || product.Currency != "VND" {
		return ProductPushResult{}, ErrCurrencyMismatch
	}
	result, err := a.client.SetProduct(ctx, product)
	if err != nil {
		// A product or media mutation failure does not imply the shop connection is down.
		// The durable product sync job records this error and can safely retry media processing.
		return ProductPushResult{}, err
	}
	var currentVersion int64
	if err := a.repo.pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, product.ID).Scan(&currentVersion); err != nil {
		return ProductPushResult{}, err
	}
	if currentVersion != product.SyncVersion {
		return ProductPushResult{}, ErrProductSyncSuperseded
	}
	result.VariantCount = len(product.Variants)
	result.ProductVersion = product.SyncVersion
	return result, nil
}

func productSetInput(product coreProductExport) map[string]any {
	return productSetInputWithStatus(product, "DRAFT")
}

func productSetInputWithStatus(product coreProductExport, shopifyStatus string) map[string]any {
	colors := make(map[string]struct{})
	sizes := make(map[string]struct{})
	variants := make([]map[string]any, 0, len(product.Variants))
	for _, variant := range product.Variants {
		colors[variant.Color] = struct{}{}
		sizes[variant.Size] = struct{}{}
		value := map[string]any{
			"sku": variant.SKU,
			// Shopify's decimal price uses the currency's major-unit scale. VND has zero
			// fractional digits, so each stored dong is sent unchanged as a decimal string.
			"price":        strconv.FormatInt(variant.Price, 10),
			"barcode":      variant.Barcode,
			"optionValues": []map[string]string{{"optionName": "Color", "name": variant.Color}, {"optionName": "Size", "name": variant.Size}},
		}
		variants = append(variants, value)
	}

	input := map[string]any{
		"title":          product.Title,
		"productType":    product.ProductType,
		"status":         shopifyStatus,
		"productOptions": []map[string]any{{"name": "Color", "position": 1, "values": optionValues(colors)}, {"name": "Size", "position": 2, "values": optionValues(sizes)}},
		"variants":       variants,
	}
	input["vendor"] = product.Vendor
	metafields := make([]map[string]string, 0, 2)
	if productUUIDPattern.MatchString(product.ID) {
		// productSet treats this list as authoritative; retain the custom identifier
		// even when Core has no optional catalog metadata.
		metafields = append(metafields, map[string]string{
			"namespace": shopifyProductIDNamespace, "key": shopifyProductIDKey, "value": product.ID,
		})
	}
	if catalogMetadata, ok := exportableCatalogMetadata(product.CatalogMetadata); ok && catalogMetadata != "" {
		metafields = append(metafields, map[string]string{
			"namespace": "octoflow", "key": "catalog_metadata", "type": "json", "value": catalogMetadata,
		})
	}
	if len(metafields) > 0 {
		input["metafields"] = metafields
	}
	// Core descriptions are plain text. Escape HTML before sending it to Shopify's
	// descriptionHtml field so catalogue text cannot become executable markup. Sending
	// an empty value also clears a description that an administrator removed in Core.
	if product.Description == "" {
		input["descriptionHtml"] = ""
	} else {
		input["descriptionHtml"] = "<p>" + strings.ReplaceAll(html.EscapeString(product.Description), "\n", "<br>") + "</p>"
	}
	return input
}

func optionValues(values map[string]struct{}) []map[string]string {
	ordered := make([]string, 0, len(values))
	for value := range values {
		ordered = append(ordered, value)
	}
	sort.Strings(ordered)
	out := make([]map[string]string, 0, len(ordered))
	for _, value := range ordered {
		out = append(out, map[string]string{"name": value})
	}
	return out
}
