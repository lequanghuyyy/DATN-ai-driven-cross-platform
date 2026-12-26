package woocommerce

import (
	"context"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const (
	maxCatalogProducts = 10000
	maxCatalogRows     = 50000
)

type CatalogListing struct {
	ProductID  int64             `json:"product_id"`
	VariantID  int64             `json:"variation_id,omitempty"`
	Identity   string            `json:"external_identity"`
	SKU        string            `json:"sku"`
	Name       string            `json:"name"`
	Status     string            `json:"status"`
	Type       string            `json:"type"`
	StockMode  StockMode         `json:"manage_stock"`
	Stock      *int64            `json:"stock_quantity"`
	Backorders string            `json:"backorders"`
	Price      string            `json:"price"`
	ModifiedAt *time.Time        `json:"date_modified_gmt,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type MappingIssue struct {
	Identity          string     `json:"external_identity"`
	ExternalProductID string     `json:"external_product_id"`
	ExternalVariantID string     `json:"external_variant_id"`
	SKU               string     `json:"sku,omitempty"`
	ProductTitle      string     `json:"product_title,omitempty"`
	Reason            string     `json:"reason"`
	LastSeenAt        *time.Time `json:"last_seen_at,omitempty"`
}

type MappingReport struct {
	RemoteProducts int            `json:"remote_products"`
	RemoteListings int            `json:"remote_listings"`
	Mapped         int            `json:"mapped"`
	WouldMap       int            `json:"would_map"`
	Conflicts      int            `json:"conflicts"`
	Unmapped       int            `json:"unmapped"`
	Stale          int            `json:"stale"`
	Issues         []MappingIssue `json:"issues"`
	RefreshedAt    time.Time      `json:"refreshed_at"`
}

type catalogRecord struct {
	listing CatalogListing
	parent  WooProduct
	item    WooProduct
}

type coreSKU struct {
	variantID, productName, color, size, currency, productStatus string
	variantActive                                                bool
	price                                                        pgtype.Int8
}

type storedListing struct {
	listingID, variantID, externalSKU, externalProductID, externalVariantID string
	listed                                                                  bool
	allocationState                                                         string
}

func (c *APIClient) ReadCatalog(ctx context.Context) ([]CatalogListing, int, error) {
	if c == nil {
		return nil, 0, &ClientError{Code: "NOT_CONFIGURED"}
	}
	products := make([]WooProduct, 0, 64)
	seenProductIDs := make(map[int64]struct{})
	for page := 1; page <= 10000; page++ {
		result, err := c.ListProducts(ctx, page, 100)
		if err != nil {
			return nil, 0, fmt.Errorf("read WooCommerce products page %d: %w", page, err)
		}
		for _, product := range result.Items {
			if product.ID < 1 {
				return nil, 0, &ClientError{Code: "INVALID_RESPONSE"}
			}
			if _, ok := seenProductIDs[product.ID]; ok {
				return nil, 0, &ClientError{Code: "INCOMPLETE_PAGINATION"}
			}
			seenProductIDs[product.ID] = struct{}{}
			products = append(products, product)
			if len(products) > maxCatalogProducts {
				return nil, 0, &ClientError{Code: "CATALOG_TOO_LARGE"}
			}
		}
		if result.TotalPages > 0 && int64(page) >= result.TotalPages || len(result.Items) == 0 {
			break
		}
	}

	listings := make([]CatalogListing, 0, len(products))
	for _, product := range products {
		switch product.Type {
		case "simple":
			listings = append(listings, makeCatalogListing(product, product, product, 0))
		case "variable":
			for page := 1; page <= 10000; page++ {
				result, err := c.ListVariations(ctx, product.ID, page, 100)
				if err != nil {
					return nil, 0, fmt.Errorf("read WooCommerce variations for product %d page %d: %w", product.ID, page, err)
				}
				for _, variation := range result.Items {
					if variation.ID < 1 || variation.ParentID != product.ID {
						return nil, 0, &ClientError{Code: "INVALID_RESPONSE"}
					}
					listings = append(listings, makeCatalogListing(product, variation, product, variation.ID))
					if len(listings) > maxCatalogRows {
						return nil, 0, &ClientError{Code: "CATALOG_TOO_LARGE"}
					}
				}
				if result.TotalPages > 0 && int64(page) >= result.TotalPages || len(result.Items) == 0 {
					break
				}
			}
		}
	}
	return listings, len(products), nil
}

func makeCatalogListing(parent, item, source WooProduct, variationID int64) CatalogListing {
	identity := fmt.Sprintf("wc:p:%d", parent.ID)
	productID := parent.ID
	status := item.Status
	stockMode := item.ManageStock
	if variationID > 0 {
		identity = fmt.Sprintf("wc:v:%d:%d", parent.ID, variationID)
		productID = parent.ID
		if parent.Status != "publish" {
			status = parent.Status
		} else if status == "" {
			status = parent.Status
		}
	} else {
		stockMode = item.ManageStock
	}
	modified := item.DateModified
	if modified.IsZero() {
		modified = parent.DateModified
	}
	var modifiedPtr *time.Time
	if !modified.IsZero() {
		value := modified.UTC()
		modifiedPtr = &value
	}
	name := parent.Name
	if strings.TrimSpace(item.Name) != "" {
		name = item.Name
	}
	attrs := make(map[string]string)
	for _, attribute := range item.Attributes {
		if len(attribute.Options) > 0 && (strings.EqualFold(attribute.Name, "color") || strings.EqualFold(attribute.Name, "colour") || strings.EqualFold(attribute.Name, "size")) {
			attrs[strings.ToLower(strings.TrimSpace(attribute.Name))] = strings.TrimSpace(attribute.Options[0])
		}
		if strings.TrimSpace(attribute.Option) != "" && (strings.EqualFold(attribute.Name, "color") || strings.EqualFold(attribute.Name, "colour") || strings.EqualFold(attribute.Name, "size")) {
			attrs[strings.ToLower(strings.TrimSpace(attribute.Name))] = strings.TrimSpace(attribute.Option)
		}
	}
	price := item.Price
	if price == "" {
		price = item.RegularPrice
	}
	return CatalogListing{ProductID: productID, VariantID: variationID, Identity: identity, SKU: item.SKU,
		Name: name, Status: status, Type: parent.Type, StockMode: stockMode, Stock: item.StockQuantity,
		Backorders: item.Backorders, Price: price, ModifiedAt: modifiedPtr, Attributes: attrs}
}

func (s *Service) PreviewMappings(ctx context.Context) (MappingReport, error) {
	return s.planMappings(ctx, false)
}

func (s *Service) ImportMappings(ctx context.Context) (MappingReport, error) {
	return s.planMappings(ctx, true)
}

func (s *Service) RefreshMappings(ctx context.Context) (MappingReport, error) {
	return s.planMappings(ctx, true)
}

func (s *Service) planMappings(ctx context.Context, commit bool) (MappingReport, error) {
	if err := s.requireClient(); err != nil {
		return MappingReport{}, err
	}
	remote, productCount, err := s.Client.ReadCatalog(ctx)
	if err != nil {
		return MappingReport{}, err
	}
	if s.Repo == nil || s.Repo.pool == nil {
		return MappingReport{}, ErrUnavailable
	}
	var tx pgx.Tx
	queryer := mappingQueryer(s.Repo.pool)
	if commit {
		tx, err = s.Repo.pool.Begin(ctx)
		if err != nil {
			return MappingReport{}, err
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		queryer = tx
	}
	shopID, coreCurrency, err := s.Repo.singleShop(ctx)
	if err != nil {
		return MappingReport{}, err
	}
	var channelID, origin, channelStatus, connectionStatus, code, channelType, environment string
	query := `SELECT w.channel_id::text,w.store_origin,c.status,w.connection_status,c.code,c.type,c.environment
		FROM woocommerce_connections w JOIN channels c ON c.id=w.channel_id
		WHERE w.shop_id=$1::uuid AND c.shop_id=$1::uuid`
	if commit {
		query += ` FOR UPDATE OF w,c`
	}
	if err := queryer.QueryRow(ctx, query, shopID).Scan(&channelID, &origin, &channelStatus, &connectionStatus, &code, &channelType, &environment); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MappingReport{}, ErrNotConnected
		}
		return MappingReport{}, err
	}
	if origin != s.Client.origin.String() || channelStatus != "connected" || connectionStatus != "connected" || code != "woocommerce" || channelType != "website" || environment != "development" || coreCurrency != "VND" {
		return MappingReport{}, ErrNotConnected
	}
	if commit {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('woocommerce-development-store',0))`); err != nil {
			return MappingReport{}, err
		}
	}
	remoteSKUs := make(map[string]int)
	identities := make(map[string]int)
	for _, row := range remote {
		if strings.TrimSpace(row.SKU) != "" {
			remoteSKUs[row.SKU]++
		}
		identities[row.Identity]++
	}
	coreSKUKeys := make([]string, 0, len(remoteSKUs))
	for sku := range remoteSKUs {
		coreSKUKeys = append(coreSKUKeys, sku)
	}
	sort.Strings(coreSKUKeys)
	cores, err := loadCoreSKUs(ctx, queryer, coreSKUKeys)
	if err != nil {
		return MappingReport{}, err
	}
	stored, err := loadStoredListings(ctx, queryer, channelID)
	if err != nil {
		return MappingReport{}, err
	}
	seen := make(map[string]struct{}, len(remote))
	result := MappingReport{RemoteProducts: productCount, RemoteListings: len(remote), Issues: make([]MappingIssue, 0), RefreshedAt: time.Now().UTC()}
	for _, row := range remote {
		seen[row.Identity] = struct{}{}
		_, imported, resolveErr := listingidentity.PreserveImported(ctx, queryer, listingidentity.Request{ShopID: shopID, ChannelID: channelID, ExternalProductID: strconv.FormatInt(row.ProductID, 10), ExternalVariantID: row.Identity, ObservedSKU: row.SKU})
		// Keep the existing alias intact. Only the read-only preview can
		// continue past an unverified row without deactivating a listing.
		if !commit && errors.Is(resolveErr, listingidentity.ErrUnverified) {
			result.Conflicts++
			result.Issues = append(result.Issues, *issueFor(row, "mapping_conflict"))
			continue
		}
		if resolveErr != nil {
			return result, resolveErr
		}
		if imported {
			result.WouldMap++
			if commit {
				result.Mapped++
			}
			continue
		}

		old, hadOld := stored[row.Identity]
		var issue *MappingIssue
		if hadOld && (old.externalSKU != row.SKU || old.externalProductID != strconv.FormatInt(row.ProductID, 10) || old.externalVariantID != row.Identity) {
			issue = issueFor(row, "external_sku_changed")
		} else {
			issue = validateRemoteMapping(row, remoteSKUs[row.SKU], identities[row.Identity], cores[row.SKU])
		}
		if issue == nil {
			if commit {
				inserted, insertErr := tx.Exec(ctx, `INSERT INTO channel_listings
					(channel_id,variant_id,external_sku,external_product_id,external_variant_id,woocommerce_stock_managed,listed,quantity_basis,external_verified_at)
					VALUES($1::uuid,$2::uuid,$3,$4,$5,true,true,'ats',clock_timestamp()) ON CONFLICT DO NOTHING`,
					channelID, cores[row.SKU][0].variantID, row.SKU, strconv.FormatInt(row.ProductID, 10), row.Identity)
				if insertErr != nil {
					return MappingReport{}, insertErr
				}
				if inserted.RowsAffected() == 0 {
					var listing storedListing
					err := tx.QueryRow(ctx, `SELECT id::text,variant_id::text,external_sku,COALESCE(external_product_id,''),COALESCE(external_variant_id,''),listed,allocation_state
						FROM channel_listings WHERE channel_id=$1::uuid AND external_variant_id=$2 FOR UPDATE`, channelID, row.Identity).
						Scan(&listing.listingID, &listing.variantID, &listing.externalSKU, &listing.externalProductID, &listing.externalVariantID, &listing.listed, &listing.allocationState)
					if errors.Is(err, pgx.ErrNoRows) || err == nil && (listing.variantID != cores[row.SKU][0].variantID || listing.externalSKU != row.SKU || listing.externalProductID != strconv.FormatInt(row.ProductID, 10)) {
						issue = issueFor(row, "mapping_conflict")
					} else if err != nil {
						return MappingReport{}, err
					} else {
						_, err = tx.Exec(ctx, `UPDATE channel_listings SET listed=true,woocommerce_stock_managed=true,quantity_basis='ats',external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
							WHERE id=$1::uuid AND channel_id=$2::uuid AND variant_id=$3::uuid`, listing.listingID, channelID, listing.variantID)
						if err != nil {
							return MappingReport{}, err
						}
						if !listing.listed && listing.allocationState != "excluded" {
							if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
								ChannelID: channelID, VariantID: listing.variantID, SKU: row.SKU,
								Operation: outbox.OpListed, Source: outbox.SourceChannel,
							}); err != nil {
								return MappingReport{}, err
							}
						}
					}
				}
			}
		}
		if issue != nil {
			if strings.Contains(issue.Reason, "conflict") || issue.Reason == "external_sku_changed" {
				result.Conflicts++
			} else {
				result.Unmapped++
			}
			result.Issues = append(result.Issues, *issue)
			if commit {
				if hadOld {
					if err := deactivateWooListing(ctx, tx, channelID, old.listingID); err != nil {
						return MappingReport{}, err
					}
				}
				if err := saveWooIssue(ctx, tx, shopID, channelID, *issue); err != nil {
					return MappingReport{}, err
				}
			}
			continue
		}
		if commit {
			if _, err := tx.Exec(ctx, `DELETE FROM woocommerce_mapping_issues WHERE channel_id=$1::uuid AND external_identity=$2`, channelID, row.Identity); err != nil {
				return MappingReport{}, err
			}
		}
		result.WouldMap++
		if commit {
			result.Mapped++
		}
	}
	for identity, old := range stored {
		if _, ok := seen[identity]; ok {
			continue
		}
		issue := MappingIssue{Identity: identity, ExternalProductID: old.externalProductID, ExternalVariantID: identity, SKU: old.externalSKU, Reason: "remote_product_missing"}
		result.Stale++
		result.Issues = append(result.Issues, issue)
		if commit {
			if err := deactivateWooListing(ctx, tx, channelID, old.listingID); err != nil {
				return MappingReport{}, err
			}
			if err := saveWooIssue(ctx, tx, shopID, channelID, issue); err != nil {
				return MappingReport{}, err
			}
		}
	}
	if commit {
		if err := tx.Commit(ctx); err != nil {
			return MappingReport{}, err
		}
	}
	return result, nil
}

type mappingQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func loadCoreSKUs(ctx context.Context, q mappingQueryer, skus []string) (map[string][]coreSKU, error) {
	rows, err := q.Query(ctx, `SELECT v.sku,v.id::text,p.name,v.color,v.size,p.currency,p.status,v.is_active,v.price_minor
		FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.sku=ANY($1::text[])
		ORDER BY v.sku,v.id FOR SHARE OF v,p`, skus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string][]coreSKU)
	for rows.Next() {
		var sku string
		var row coreSKU
		if err := rows.Scan(&sku, &row.variantID, &row.productName, &row.color, &row.size,
			&row.currency, &row.productStatus, &row.variantActive, &row.price); err != nil {
			return nil, err
		}
		result[sku] = append(result[sku], row)
	}
	return result, rows.Err()
}

func loadStoredListings(ctx context.Context, q mappingQueryer, channelID string) (map[string]storedListing, error) {
	rows, err := q.Query(ctx, `SELECT id::text,variant_id::text,external_sku,COALESCE(external_product_id,''),COALESCE(external_variant_id,''),listed,allocation_state
		FROM channel_listings WHERE channel_id=$1::uuid AND external_variant_id LIKE 'wc:%'`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]storedListing)
	for rows.Next() {
		var row storedListing
		if err := rows.Scan(&row.listingID, &row.variantID, &row.externalSKU, &row.externalProductID, &row.externalVariantID, &row.listed, &row.allocationState); err != nil {
			return nil, err
		}
		result[row.externalVariantID] = row
	}
	return result, rows.Err()
}

func validateRemoteMapping(row CatalogListing, duplicateSKU, duplicateIdentity int, cores []coreSKU) *MappingIssue {
	if row.ProductID < 1 || row.Identity == "" || duplicateIdentity != 1 {
		return issueFor(row, "invalid_external_id")
	}
	if strings.TrimSpace(row.SKU) == "" {
		return issueFor(row, "missing_sku")
	}
	if len([]rune(row.SKU)) > 128 {
		return issueFor(row, "sku_too_long")
	}
	if duplicateSKU > 1 {
		return issueFor(row, "duplicate_woocommerce_sku")
	}
	if row.Status != "publish" {
		if row.VariantID > 0 {
			return issueFor(row, "variation_not_active")
		}
		return issueFor(row, "product_not_active")
	}
	if row.StockMode == StockParent {
		return issueFor(row, "variation_uses_parent_stock")
	}
	if row.StockMode != StockManaged {
		return issueFor(row, "stock_not_managed")
	}
	if row.Stock == nil || *row.Stock < 0 {
		return issueFor(row, "stock_quantity_missing")
	}
	if row.Backorders != "no" {
		return issueFor(row, "backorders_enabled")
	}
	if len(cores) == 0 {
		return issueFor(row, "core_sku_missing")
	}
	if len(cores) > 1 {
		return issueFor(row, "core_sku_duplicate")
	}
	core := cores[0]
	if !core.variantActive || core.productStatus != "active" {
		return issueFor(row, "core_product_not_active")
	}
	if core.currency != "VND" || !core.price.Valid {
		return issueFor(row, "price_mismatch")
	}
	if !vndPriceEquals(row.Price, core.price.Int64) {
		return issueFor(row, "price_mismatch")
	}
	if row.VariantID > 0 && (!attributeMatches(row.Attributes, "color", core.color) || !attributeMatches(row.Attributes, "size", core.size)) {
		return issueFor(row, "attributes_mismatch")
	}
	return nil
}

func attributeMatches(attributes map[string]string, name, expected string) bool {
	actual := attributes[name]
	if actual == "" && name == "color" {
		actual = attributes["colour"]
	}
	return actual != "" && strings.EqualFold(strings.TrimSpace(actual), strings.TrimSpace(expected))
}

func vndPriceEquals(raw string, expected int64) bool {
	value, ok := new(big.Rat).SetString(strings.TrimSpace(raw))
	return ok && value.Cmp(new(big.Rat).SetInt64(expected)) == 0
}

func issueFor(row CatalogListing, reason string) *MappingIssue {
	return &MappingIssue{Identity: row.Identity, ExternalProductID: strconv.FormatInt(row.ProductID, 10),
		ExternalVariantID: row.Identity, SKU: row.SKU, ProductTitle: row.Name, Reason: reason}
}

func saveWooIssue(ctx context.Context, q mappingQueryer, shopID, channelID string, issue MappingIssue) error {
	_, err := q.Exec(ctx, `INSERT INTO woocommerce_mapping_issues
		(channel_id,shop_id,external_identity,external_product_id,external_variant_id,external_sku,product_title,reason)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,NULLIF($6,''),$7,$8)
		ON CONFLICT(channel_id,external_identity) DO UPDATE SET shop_id=excluded.shop_id,
		external_product_id=excluded.external_product_id,external_variant_id=excluded.external_variant_id,
		external_sku=excluded.external_sku,product_title=excluded.product_title,reason=excluded.reason,last_seen_at=clock_timestamp()`,
		channelID, shopID, issue.Identity, issue.ExternalProductID, issue.ExternalVariantID, issue.SKU, issue.ProductTitle, issue.Reason)
	return err
}

func deactivateWooListing(ctx context.Context, q mappingQueryer, channelID, listingID string) error {
	var variantID, sku, allocationState string
	var listed bool
	err := q.QueryRow(ctx, `SELECT l.variant_id::text,v.sku,l.listed,l.allocation_state FROM channel_listings l
		JOIN product_variants v ON v.id=l.variant_id WHERE l.id=$1::uuid AND l.channel_id=$2::uuid FOR UPDATE OF l`,
		listingID, channelID).Scan(&variantID, &sku, &listed, &allocationState)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if listed {
		if err := writegate.Check(ctx, q, writegate.Target{ChannelID: channelID, VariantID: variantID, ListingID: listingID}); err != nil {
			return err
		}
	}

	if listed && allocationState != "excluded" {
		if err := outbox.RecordMembershipChange(ctx, q, outbox.MembershipChange{
			ChannelID: channelID, VariantID: variantID, ListingID: listingID, SKU: sku,
			Operation: outbox.OpDelisted, Source: outbox.SourceChannel,
		}); err != nil {
			return err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE channel_listings SET listed=false,external_verified_at=NULL,woocommerce_stock_managed=NULL,
		pushed_on_hand=NULL,reported_on_hand=NULL,pushed_quantity=NULL,reported_quantity=NULL,target_quantity=NULL,target_at=NULL,
		updated_at=clock_timestamp() WHERE id=$1::uuid AND channel_id=$2::uuid`, listingID, channelID); err != nil {
		return err
	}
	return nil
}

func (r *Repository) MappingIssues(ctx context.Context) ([]MappingIssue, error) {
	if r == nil || r.pool == nil {
		return nil, ErrUnavailable
	}
	status, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	if status.ChannelID == "" {
		return []MappingIssue{}, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT external_identity,external_product_id,external_variant_id,COALESCE(external_sku,''),product_title,reason,last_seen_at
		FROM woocommerce_mapping_issues WHERE channel_id=$1::uuid ORDER BY last_seen_at DESC,external_identity LIMIT 1000`, status.ChannelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	issues := make([]MappingIssue, 0)
	for rows.Next() {
		var issue MappingIssue
		var lastSeenAt time.Time
		if err := rows.Scan(&issue.Identity, &issue.ExternalProductID, &issue.ExternalVariantID, &issue.SKU, &issue.ProductTitle, &issue.Reason, &lastSeenAt); err != nil {
			return nil, err
		}
		issue.LastSeenAt = &lastSeenAt
		issues = append(issues, issue)
	}
	return issues, rows.Err()
}

var _ mappingQueryer = (*pgxpool.Pool)(nil)
var _ mappingQueryer = (pgx.Tx)(nil)
