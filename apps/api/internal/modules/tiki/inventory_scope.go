package tiki

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// VerifyInventoryScope records a verified zero baseline. It never changes remote stock,
// Core balances or allocation membership and cannot authorize an unverified warehouse.
func (r *Repository) VerifyInventoryScope(ctx context.Context, client *Client, channel, listing, warehouse, actor string) error {
	if !uuidPattern.MatchString(listing) || !numericID.MatchString(warehouse) || !uuidPattern.MatchString(actor) {
		return ErrInvalid
	}
	return r.withToken(ctx, channel, client, func(tx pgx.Tx, token, _ string) error {
		var product, sku, tikiSKU, state string
		var generation int64
		if err := tx.QueryRow(ctx, `SELECT l.external_product_id,l.external_sku,m.tiki_sku,l.allocation_state,t.generation FROM channel_listings l
   JOIN product_variants v ON v.id=l.variant_id JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN tiki_connections t ON t.channel_id=l.channel_id
   WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND listing_identity_verified(l.id) AND m.seller_sku=l.external_sku AND l.external_product_id=m.remote_product_id
   AND l.external_verified_at IS NOT NULL FOR UPDATE OF l FOR SHARE OF v,m`, listing, channel).Scan(&product, &sku, &tikiSKU, &state, &generation); err != nil {
			return err
		}
		if state != "excluded" {
			return ErrConflict
		}
		var unresolved bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tiki_inventory_write_intents WHERE listing_id=$1::uuid AND state IN ('sending','unknown'))`, listing).Scan(&unresolved); err != nil {
			return err
		}
		if unresolved {
			return ErrConflict
		}
		if err := client.verifyWarehouse(ctx, token, warehouse); err != nil {
			return err
		}
		p, err := client.product(ctx, token, product, r.cfg.ExpectedSellerID)
		if err != nil {
			return err
		}
		if p.OriginalSKU != sku || p.SKU != tikiSKU || p.Active == nil || *p.Active != 0 && *p.Active != 1 {
			return ErrIdentity
		}
		quantity, _, err := sellerStock(p, warehouse)
		if err != nil || quantity != 0 {
			return ErrConflict
		}
		var inv inventoryObservation
		if json.Unmarshal(p.Inventory, &inv) != nil {
			return ErrInvalid
		}
		var seller Seller
		if err := client.get(ctx, "/integration/v2/sellers/me", token, nil, &seller); err != nil {
			return err
		}
		if err := seller.validate(r.cfg.ExpectedSellerID); err != nil {
			return err
		}
		registered := false
		for _, model := range seller.OperationModels {
			if model == inv.InventoryType {
				registered = true
			}
		}
		if !registered {
			return ErrInvalid
		}
		if _, err = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET warehouse_id=$2,scope_generation=$3,scope_verified_at=clock_timestamp(),stock_baseline=0,stock_baseline_at=clock_timestamp(),active=$4,inventory_type=$5,remote_inventory=$6,observed_at=clock_timestamp() WHERE listing_id=$1::uuid`, listing, warehouse, generation, *p.Active, inv.InventoryType, p.Inventory); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE channel_listings SET quantity_basis='ats',listed=$2::boolean,reported_quantity=CASE WHEN $2::boolean THEN 0 ELSE NULL END,
 pushed_quantity=CASE WHEN $2::boolean THEN pushed_quantity ELSE NULL END,pushed_on_hand=CASE WHEN $2::boolean THEN pushed_on_hand ELSE NULL END,
 reported_on_hand=CASE WHEN $2::boolean THEN reported_on_hand ELSE NULL END,target_quantity=CASE WHEN $2::boolean THEN target_quantity ELSE NULL END,reported_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, listing, *p.Active == 1); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE tiki_mapping_issues SET resolved_at=clock_timestamp() WHERE channel_id=$1::uuid AND remote_product_id=$2 AND reason IN ('verification_lost','remote_inactive')`, channel, product); err != nil {
			return err
		}
		pubState := "draft"
		if *p.Active == 1 {
			pubState = "published"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO channel_product_publications(channel_id,product_id,publication_state,mapping_state,catalog_sync_state,inventory_sync_state,product_version,remote_product_id)
    SELECT $1::uuid,v.product_id,$3,'mapped','verified','not_synced',p.shopify_sync_version,$4 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id WHERE l.id=$2::uuid
    ON CONFLICT(channel_id,product_id) DO UPDATE SET publication_state=excluded.publication_state,mapping_state='mapped',remote_product_id=excluded.remote_product_id,updated_at=clock_timestamp()`, channel, listing, pubState, product); err != nil {
			return err
		}
		details, _ := json.Marshal(map[string]any{"listing_id": listing, "warehouse_id": warehouse, "generation": generation, "observed_quantity": "0", "source": "tiki_live"})
		_, err = tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action,details) VALUES($1::uuid,$2::uuid,'inventory_scope_verify',$3::jsonb)`, channel, actor, details)
		return err
	})
}

func (h Handler) VerifyInventoryScope(w http.ResponseWriter, req *http.Request) {
	actor, allowed := h.admin(w, req)
	if !allowed {
		return
	}
	channel, ok := h.channel(w, req)
	if !ok {
		return
	}
	var input struct {
		WarehouseID string `json:"warehouse_id"`
		Confirm     bool   `json:"confirm"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || !input.Confirm {
		h.fail(w, ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	if err := h.Repo.VerifyInventoryScope(ctx, h.Client, channel, chi.URLParam(req, "listingId"), input.WarehouseID, actor); err != nil {
		h.fail(w, err)
		return
	}
	h.write(w, map[string]string{"status": "verified", "source": "tiki_live"})
}
