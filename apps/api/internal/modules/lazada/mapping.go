package lazada

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type remoteID string

func (id *remoteID) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 || string(raw) == "null" {
		*id = ""
		return nil
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		*id = remoteID(value)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return err
	}
	*id = remoteID(number.String())
	return nil
}

type remoteSKU struct {
	ID        remoteID `json:"SkuId"`
	SellerSKU string   `json:"SellerSku"`
	Status    string   `json:"Status"`
}
type remoteProduct struct {
	ID     remoteID    `json:"item_id"`
	Status string      `json:"status"`
	SKUs   []remoteSKU `json:"skus"`
}
type remotePage struct {
	Data *struct {
		Total    int             `json:"total_products"`
		Products []remoteProduct `json:"products"`
	} `json:"data"`
}
type mappingRow struct{ ProductID, SKUID, SellerSKU, Status, ProductStatus string }
type MappingCandidate struct {
	ProductID     string `json:"product_id"`
	SKUID         string `json:"sku_id"`
	SellerSKU     string `json:"seller_sku"`
	CoreProductID string `json:"core_product_id,omitempty"`
	CoreVariantID string `json:"core_variant_id,omitempty"`
	RemoteStatus  string `json:"remote_status"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
}
type MappingReport struct {
	Fingerprint string             `json:"fingerprint"`
	Products    int                `json:"products"`
	SKUs        int                `json:"skus"`
	Eligible    int                `json:"eligible"`
	Imported    int                `json:"imported"`
	Issues      []MappingCandidate `json:"issues"`
	Candidates  []MappingCandidate `json:"candidates"`
}

// The import compares a fresh complete remote scan with the preview fingerprint. A partial scan is refused.
func (c *Client) readCatalog(ctx context.Context, token string) ([]mappingRow, int, error) {
	const pageSize = 50
	rows := make([]mappingRow, 0)
	seenProducts := map[string]bool{}
	for offset := 0; offset <= 5000; offset += pageSize {
		var page remotePage
		if err := c.Get(ctx, "/products/get", token, url.Values{"filter": {"all"}, "limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(offset)}}, &page); err != nil {
			return nil, 0, err
		}
		if page.Data == nil || page.Data.Products == nil {
			return nil, 0, fmt.Errorf("Lazada catalog response is incomplete")
		}
		if page.Data.Total < 0 || page.Data.Total > 5050 || page.Data.Total > 0 && len(page.Data.Products) == 0 && offset < page.Data.Total {
			return nil, 0, fmt.Errorf("Lazada catalog pagination is incomplete")
		}
		for _, product := range page.Data.Products {
			id := string(product.ID)
			if id == "" || seenProducts[id] {
				return nil, 0, fmt.Errorf("Lazada product identity is missing or repeated")
			}
			seenProducts[id] = true
			for _, sku := range product.SKUs {
				rows = append(rows, mappingRow{ProductID: id, SKUID: string(sku.ID), SellerSKU: sku.SellerSKU, Status: sku.Status, ProductStatus: product.Status})
			}
		}
		if len(page.Data.Products) < pageSize {
			if page.Data.Total > 0 && len(seenProducts) < page.Data.Total {
				return nil, 0, fmt.Errorf("Lazada catalog pagination ended early")
			}
			return rows, len(seenProducts), nil
		}
		if offset == 5000 {
			return nil, 0, fmt.Errorf("Lazada catalog exceeds safe offset range")
		}
	}
	return nil, 0, fmt.Errorf("Lazada catalog pagination exceeded limit")
}

func fingerprint(rows []mappingRow) string {
	copyRows := append([]mappingRow(nil), rows...)
	sort.Slice(copyRows, func(i, j int) bool {
		if copyRows[i].ProductID != copyRows[j].ProductID {
			return copyRows[i].ProductID < copyRows[j].ProductID
		}
		return copyRows[i].SKUID < copyRows[j].SKUID
	})
	encoded, _ := json.Marshal(copyRows)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func (r *Repository) PreviewMappings(ctx context.Context, channelID string, client *Client) (MappingReport, error) {
	return r.mapCatalog(ctx, channelID, client, "", false)
}
func (r *Repository) ImportMappings(ctx context.Context, channelID string, client *Client, expected string) (MappingReport, error) {
	if len(expected) != 64 {
		return MappingReport{}, fmt.Errorf("mapping preview fingerprint is required")
	}
	return r.mapCatalog(ctx, channelID, client, expected, true)
}
func (r *Repository) mapCatalog(ctx context.Context, channelID string, client *Client, expected string, commit bool) (MappingReport, error) {
	if r == nil || r.pool == nil || client == nil {
		return MappingReport{}, ErrNotConnected
	}
	token, err := r.AccessToken(ctx, channelID, client)
	if err != nil {
		return MappingReport{}, err
	}
	remote, productCount, err := client.readCatalog(ctx, token)
	if err != nil {
		return MappingReport{}, err
	}
	report := MappingReport{Fingerprint: fingerprint(remote), Products: productCount, SKUs: len(remote), Issues: []MappingCandidate{}, Candidates: []MappingCandidate{}}
	if commit && report.Fingerprint != expected {
		return report, fmt.Errorf("Lazada catalog changed after preview")
	}
	var tx pgx.Tx
	if commit {
		tx, err = r.pool.Begin(ctx)
		if err != nil {
			return report, err
		}
		defer tx.Rollback(context.Background())
	}
	query := func(sql string, args ...any) pgx.Row {
		if commit {
			return tx.QueryRow(ctx, sql, args...)
		}
		return r.pool.QueryRow(ctx, sql, args...)
	}
	var seller, country, code, environment, state, shopID string
	identitySQL := `SELECT l.seller_id,l.country,c.code,c.environment,l.status,c.shop_id::text FROM lazada_connections l JOIN channels c ON c.id=l.channel_id WHERE l.channel_id=$1::uuid`
	if commit {
		identitySQL += " FOR UPDATE OF l,c"
	}
	if err = query(identitySQL, channelID).Scan(&seller, &country, &code, &environment, &state, &shopID); err != nil {
		return report, err
	}
	if seller == "" || country != "vn" || code != "lazada" || environment != "production" || state != "connected" {
		return report, ErrNotConnected
	}
	counts := map[string]int{}
	ids := map[string]int{}
	for _, row := range remote {
		counts[row.SellerSKU]++
		ids[row.SKUID]++
	}
	for _, row := range remote {
		candidate := MappingCandidate{ProductID: row.ProductID, SKUID: row.SKUID, SellerSKU: row.SellerSKU, RemoteStatus: row.ProductStatus + "/" + row.Status, Status: "eligible"}
		switch {
		case row.SKUID == "" || row.ProductID == "":
			candidate.Reason = "missing_remote_identity"
		case row.SellerSKU == "" || row.SellerSKU != strings.TrimSpace(row.SellerSKU):
			candidate.Reason = "missing_or_invalid_sku"
		case counts[row.SellerSKU] > 1 || ids[row.SKUID] > 1:
			candidate.Reason = "duplicate_remote_sku"
		}
		if candidate.Reason == "" {
			q := listingidentity.QueryRowFunc(func(_ context.Context, sql string, args ...any) pgx.Row { return query(sql, args...) })
			rel, imported, e := listingidentity.PreserveImported(ctx, q, listingidentity.Request{ShopID: shopID, ChannelID: channelID, ExternalProductID: row.ProductID, ExternalVariantID: row.SKUID, ObservedSKU: row.SellerSKU})
			// Preview can report a disputed alias. Keep imports atomic and
			// never allow the exact-SKU fallback to overwrite that alias.
			if !commit && errors.Is(e, listingidentity.ErrUnverified) {
				candidate.Reason = "mapping_conflict"
			} else if e != nil {
				return report, e
			} else if imported {
				candidate.CoreVariantID = rel.VariantID
				candidate.Status = "already_mapped"
				report.Candidates = append(report.Candidates, candidate)
				continue
			}
		}
		var coreStatus, currency string
		var active bool
		var price pgtype.Int8
		if candidate.Reason == "" {
			coreSQL := `SELECT v.id::text,p.id::text,p.status,p.currency,v.is_active,v.price_minor FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.sku=$1`
			if commit {
				coreSQL += ` FOR SHARE OF v,p`
			}
			err = query(coreSQL, row.SellerSKU).
				Scan(&candidate.CoreVariantID, &candidate.CoreProductID, &coreStatus, &currency, &active, &price)
			if errors.Is(err, pgx.ErrNoRows) {
				candidate.Reason = "core_sku_missing"
			} else if err != nil {
				return report, err
			} else if !active || coreStatus != "active" || currency != "VND" || !price.Valid {
				candidate.Reason = "core_variant_invalid"
			}
		}
		if candidate.Reason == "" {
			var variant, product, sku string
			err = query(`SELECT variant_id::text,COALESCE(external_product_id,''),external_sku FROM channel_listings WHERE channel_id=$1::uuid AND (external_variant_id=$2 OR external_sku=$3 OR variant_id=$4::uuid) LIMIT 1`, channelID, row.SKUID, row.SellerSKU, candidate.CoreVariantID).Scan(&variant, &product, &sku)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return report, err
			}
			if err == nil && (variant != candidate.CoreVariantID || product != row.ProductID || sku != row.SellerSKU) {
				candidate.Reason = "mapping_conflict"
			}
			if err == nil && candidate.Reason == "" {
				candidate.Status = "already_mapped"
			}
		}
		if candidate.Reason != "" {
			candidate.Status = "issue"
			report.Issues = append(report.Issues, candidate)
			if commit && row.SKUID != "" {
				_, err = tx.Exec(ctx, `INSERT INTO lazada_mapping_issues(channel_id,sku_id,product_id,seller_sku,reason) VALUES($1::uuid,$2,$3,$4,$5) ON CONFLICT(channel_id,sku_id) DO UPDATE SET reason=excluded.reason,observed_at=clock_timestamp()`, channelID, row.SKUID, row.ProductID, row.SellerSKU, candidate.Reason)
				if err != nil {
					return report, err
				}
			}
			continue
		}
		report.Eligible++
		report.Candidates = append(report.Candidates, candidate)
		if commit {
			_, err = tx.Exec(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,quantity_basis,external_verified_at)
				VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'ats',clock_timestamp()) ON CONFLICT DO NOTHING`, channelID, candidate.CoreVariantID, row.SellerSKU, row.ProductID, row.SKUID, strings.EqualFold(row.Status, "active") && strings.EqualFold(row.ProductStatus, "active"))
			if err != nil {
				return report, err
			}
			var listingID, variant, product, sku string
			err = tx.QueryRow(ctx, `SELECT id::text,variant_id::text,COALESCE(external_product_id,''),external_sku FROM channel_listings WHERE channel_id=$1::uuid AND external_variant_id=$2`, channelID, row.SKUID).Scan(&listingID, &variant, &product, &sku)
			if err != nil || variant != candidate.CoreVariantID || product != row.ProductID || sku != row.SellerSKU {
				return report, fmt.Errorf("Lazada mapping conflicted during import")
			}
			_, err = tx.Exec(ctx, `UPDATE channel_listings SET external_verified_at=clock_timestamp(),
				listed=CASE WHEN $3::boolean THEN true ELSE listed END,updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND external_variant_id=$2`, channelID, row.SKUID, strings.EqualFold(row.Status, "active") && strings.EqualFold(row.ProductStatus, "active"))
			if err != nil {
				return report, err
			}
			_, err = tx.Exec(ctx, `INSERT INTO lazada_listing_metadata(listing_id,channel_id,country,remote_product_status,remote_sku_status)
				VALUES($1::uuid,$2::uuid,$3,$4,$5) ON CONFLICT(listing_id) DO UPDATE SET
				remote_product_status=excluded.remote_product_status,remote_sku_status=excluded.remote_sku_status,last_synced_at=clock_timestamp()`, listingID, channelID, country, row.ProductStatus, row.Status)
			if err != nil {
				return report, err
			}
			_, err = tx.Exec(ctx, `DELETE FROM lazada_mapping_issues WHERE channel_id=$1::uuid AND sku_id=$2`, channelID, row.SKUID)
			if err != nil {
				return report, err
			}
			report.Imported++
		}
	}
	if commit {
		if err = tx.Commit(ctx); err != nil {
			return report, err
		}
	}
	return report, nil
}
