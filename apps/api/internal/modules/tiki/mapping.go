package tiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

type MappingCandidate struct {
	ProductID     string `json:"product_id"`
	TikiSKU       string `json:"tiki_sku"`
	SellerSKU     string `json:"seller_sku"`
	CoreVariantID string `json:"core_variant_id,omitempty"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
}
type MappingReport struct {
	Fingerprint string             `json:"fingerprint"`
	Eligible    int                `json:"eligible"`
	Imported    int                `json:"imported"`
	Candidates  []MappingCandidate `json:"candidates"`
	Issues      []MappingCandidate `json:"issues"`
}
type coreVariant struct {
	ID, SKU string
	Active  bool
}
type existingListing struct {
	ID, VariantID, ProductID, SKU, TikiSKU string
	Verified                               bool
}

func mappingReport(products []Product, core []coreVariant, existing []existingListing) MappingReport {
	report := MappingReport{Candidates: []MappingCandidate{}, Issues: []MappingCandidate{}}
	skus := map[string]int{}
	tikiSKUs := map[string]int{}
	existingProducts := map[string]int{}
	variants := map[string][]coreVariant{}
	seen := map[string]bool{}
	byProduct, bySKU, byVariant := map[string]existingListing{}, map[string]existingListing{}, map[string]existingListing{}
	for _, l := range existing {
		existingProducts[l.ProductID]++
		byProduct[l.ProductID], bySKU[l.SKU], byVariant[l.VariantID] = l, l, l
	}
	for _, p := range products {
		skus[p.OriginalSKU]++
		tikiSKUs[p.SKU]++
	}
	for _, v := range core {
		variants[v.SKU] = append(variants[v.SKU], v)
	}
	for _, p := range products {
		id := string(p.ProductID)
		seen[id] = true
		c := MappingCandidate{ProductID: id, TikiSKU: p.SKU, SellerSKU: p.OriginalSKU, Status: "eligible"}
		switch {
		case p.OriginalSKU == "" || p.OriginalSKU != strings.TrimSpace(p.OriginalSKU) || len(p.OriginalSKU) > 128:
			c.Reason = "missing_or_invalid_sku"
		case skus[p.OriginalSKU] != 1:
			c.Reason = "duplicate_remote_sku"
		case tikiSKUs[p.SKU] != 1 || existingProducts[id] > 1:
			c.Reason = "mapping_conflict"
		case len(variants[p.OriginalSKU]) == 0:
			c.Reason = "core_sku_missing"
		case len(variants[p.OriginalSKU]) != 1:
			c.Reason = "duplicate_core_sku"
		default:
			v := variants[p.OriginalSKU][0]
			c.CoreVariantID = v.ID
			if !v.Active {
				c.Reason = "core_variant_inactive"
			}
		}
		for _, l := range []existingListing{byProduct[id], bySKU[p.OriginalSKU], byVariant[c.CoreVariantID]} {
			if l.ID == "" {
				continue
			}
			if l.ProductID != id || l.SKU != p.OriginalSKU || l.VariantID != c.CoreVariantID || l.TikiSKU != p.SKU {
				c.Reason = "mapping_conflict"
			} else {
				c.Status = "already_mapped"
			}
		}
		if c.Reason != "" {
			c.Status = "issue"
			report.Issues = append(report.Issues, c)
		} else {
			report.Eligible++
			report.Candidates = append(report.Candidates, c)
		}
	}
	for _, l := range existing {
		if !seen[l.ProductID] {
			report.Issues = append(report.Issues, MappingCandidate{ProductID: l.ProductID, SellerSKU: l.SKU, CoreVariantID: l.VariantID, Status: "issue", Reason: "remote_product_missing"})
		}
	}
	sort.Slice(report.Candidates, func(i, j int) bool { return report.Candidates[i].ProductID < report.Candidates[j].ProductID })
	sort.Slice(report.Issues, func(i, j int) bool { return report.Issues[i].ProductID < report.Issues[j].ProductID })
	return report
}

func (r *Repository) Mappings(ctx context.Context, channel string, client *Client, expected, actor string, commit bool) (MappingReport, error) {
	var report MappingReport
	if commit && len(expected) != 64 {
		return report, ErrConflict
	}
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, token, shop string) error {
		products, err := client.catalog(ctx, token)
		if err != nil {
			return err
		}
		skus := make([]string, 0, len(products))
		byID := map[string]Product{}
		for _, p := range products {
			skus = append(skus, p.OriginalSKU)
			byID[string(p.ProductID)] = p
		}
		rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku,(v.is_active AND p.status='active') FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.sku=ANY($1::text[]) FOR SHARE OF v,p`, skus)
		if err != nil {
			return err
		}
		core := []coreVariant{}
		for rows.Next() {
			var v coreVariant
			if err = rows.Scan(&v.ID, &v.SKU, &v.Active); err != nil {
				rows.Close()
				return err
			}
			core = append(core, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT l.id::text,l.variant_id::text,COALESCE(l.external_product_id,''),l.external_sku,COALESCE(m.tiki_sku,''),l.external_verified_at IS NOT NULL
			FROM channel_listings l LEFT JOIN tiki_listing_metadata m ON m.listing_id=l.id AND m.channel_id=l.channel_id
			WHERE l.channel_id=$1::uuid LIMIT 10001 FOR UPDATE OF l`, channel)
		if err != nil {
			return err
		}
		existing := []existingListing{}
		for rows.Next() {
			var l existingListing
			if err = rows.Scan(&l.ID, &l.VariantID, &l.ProductID, &l.SKU, &l.TikiSKU, &l.Verified); err != nil {
				rows.Close()
				return err
			}
			existing = append(existing, l)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if len(existing) > 10000 {
			return ErrInvalid
		}
		report = mappingReport(products, core, existing)
		payload, _ := json.Marshal(struct {
			Channel, Shop      string
			Candidates, Issues []MappingCandidate
		}{channel, shop, report.Candidates, report.Issues})
		sum := sha256.Sum256(payload)
		report.Fingerprint = hex.EncodeToString(sum[:])
		if !commit {
			return nil
		}
		if report.Fingerprint != expected {
			return ErrConflict
		}
		for _, issue := range report.Issues {
			if _, err = tx.Exec(ctx, `UPDATE channel_listings SET external_verified_at=NULL,updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND (external_product_id=$2 OR external_sku=$3)`, channel, issue.ProductID, issue.SellerSKU); err != nil {
				return err
			}
		}
		for _, candidate := range report.Candidates {
			p := byID[candidate.ProductID]
			// findBy confirms the original SKU still identifies exactly this remote product.
			found, err := client.findSKU(ctx, token, candidate.SellerSKU)
			if err != nil {
				return err
			}
			if len(found) != 1 || string(found[0].ProductID) != candidate.ProductID || found[0].SKU != candidate.TikiSKU {
				return ErrIdentity
			}
			var listing string
			err = tx.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,quantity_basis,external_verified_at,allocation_state)
				VALUES($1::uuid,$2::uuid,$3,$4,$4,$5,'ats',clock_timestamp(),'excluded')
				ON CONFLICT(channel_id,variant_id) DO UPDATE SET external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
				WHERE channel_listings.external_product_id=excluded.external_product_id AND channel_listings.external_variant_id=excluded.external_variant_id AND channel_listings.external_sku=excluded.external_sku
				RETURNING id::text`, channel, candidate.CoreVariantID, candidate.SellerSKU, candidate.ProductID, p.Active != nil && *p.Active == 1).Scan(&listing)
			if err != nil {
				return err
			}
			var inventory struct {
				Type string `json:"inventory_type"`
			}
			if len(p.Inventory) > 0 && json.Unmarshal(p.Inventory, &inventory) != nil {
				return ErrInvalid
			}
			metadata := map[string]json.RawMessage{}
			if len(p.Inventory) > 0 && string(p.Inventory) != "null" {
				if json.Unmarshal(p.Inventory, &metadata) != nil {
					return ErrInvalid
				}
			}
			observation, err := json.Marshal(p.Observation)
			if err != nil || p.Observation == nil {
				return ErrInvalid
			}
			metadata["observation"] = observation
			remoteInventory, err := json.Marshal(metadata)
			if err != nil {
				return err
			}
			command, err := tx.Exec(ctx, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,active,inventory_type,remote_inventory)
				VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8) ON CONFLICT(listing_id) DO UPDATE SET
				active=excluded.active,inventory_type=excluded.inventory_type,remote_inventory=excluded.remote_inventory,observed_at=clock_timestamp()
				WHERE tiki_listing_metadata.tiki_sku=excluded.tiki_sku`, listing, channel, candidate.ProductID, candidate.TikiSKU, candidate.SellerSKU, p.Active, inventory.Type, remoteInventory)
			if err != nil {
				return err
			}
			if command.RowsAffected() != 1 {
				return ErrConflict
			}
			report.Imported++
		}
		if _, err = tx.Exec(ctx, `UPDATE tiki_connections SET products_read_verified_at=clock_timestamp(),updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel); err != nil {
			return err
		}
		return audit(ctx, tx, channel, actor, "mapping_import")
	})
	return report, err
}
