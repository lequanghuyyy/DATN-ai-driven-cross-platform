package onboarding

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// This is a directory, never proof of stock or a grant to send inventory.
type ProductSetup struct {
	ProductID    string      `json:"product_id"`
	ShopID       string      `json:"shop_id"`
	MediaSession string      `json:"media_session"`
	MediaPreview string      `json:"media_preview"`
	HasImage     bool        `json:"has_image"`
	Links        []SetupLink `json:"links"`
}
type SetupLink struct {
	ListingID string   `json:"listing_id"`
	VariantID string   `json:"variant_id"`
	ChannelID string   `json:"channel_id"`
	Platform  string   `json:"platform"`
	Channel   string   `json:"channel"`
	SKU       string   `json:"external_sku"`
	Listed    bool     `json:"listed"`
	Current   bool     `json:"current"`
	SessionID string   `json:"session_id"`
	Mode      string   `json:"scan_mode"`
	Revision  string   `json:"revision"`
	Status    string   `json:"status"`
	Issues    []string `json:"issues"`
}

func (s *CatalogService) ProductSetup(ctx context.Context, actor, product string) (ProductSetup, error) {
	out := ProductSetup{ProductID: product, Links: []SetupLink{}}
	if !sessionUUID.MatchString(product) {
		return out, ErrSessionInvalid
	}
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	e = tx.QueryRow(ctx, `SELECT id::text FROM shops ORDER BY id LIMIT 1`).Scan(&out.ShopID)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionNotFound
	}
	if e != nil {
		return out, e
	}
	if e = authorizeSession(ctx, tx, actor, out.ShopID, true); e != nil {
		return out, e
	}
	e = tx.QueryRow(ctx, `SELECT p.session_id::text,p.id::text,EXISTS(SELECT 1 FROM product_media WHERE product_id=$1)
 FROM onboarding_catalog_identities i JOIN product_variants v ON v.id=i.variant_id
 JOIN onboarding_catalog_previews p ON p.id=i.preview_id JOIN onboarding_sessions se ON se.id=p.session_id
 WHERE v.product_id=$1 AND se.shop_id=$2 AND p.committed_at IS NOT NULL AND p.result IS NOT NULL
 ORDER BY p.committed_at,p.id LIMIT 1`, product, out.ShopID).Scan(&out.MediaSession, &out.MediaPreview, &out.HasImage)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, tx.Commit(ctx)
	}
	if e != nil {
		return out, e
	}
	rows, e := tx.Query(ctx, `SELECT l.id::text,v.id::text,c.id::text,c.code,c.name,COALESCE(l.external_sku,''),l.listed,
 COALESCE(c.status='connected' AND i.connection_generation=onboarding_current_generation(c.id)
 AND i.variant_id=v.id AND i.external_product_id=l.external_product_id AND i.external_variant_id=l.external_variant_id
 AND i.external_sku=l.external_sku AND i.channel_id=c.id,false),
 COALESCE(se.id::text,''),COALESCE(se.scan_mode,''),COALESCE(se.revision::text,''),COALESCE(se.status,''),
 COALESCE(fresh.listing_status,original.listing_status,''),COALESCE(fresh.normalized,original.normalized,'{}')->'raw_allowed'->'source_metadata',
 COALESCE(se.expires_at<=clock_timestamp(),false)
 FROM product_variants v JOIN channel_listings l ON l.variant_id=v.id JOIN channels c ON c.id=l.channel_id
 LEFT JOIN onboarding_catalog_identities i ON i.listing_id=l.id
 LEFT JOIN onboarding_variant_snapshots original ON original.id=i.snapshot_id
 LEFT JOIN onboarding_scopes sc ON sc.channel_id=c.id AND sc.shop_id=c.shop_id AND sc.released_at IS NULL
 LEFT JOIN onboarding_sessions se ON se.id=sc.session_id
 LEFT JOIN onboarding_variant_snapshots fresh ON fresh.run_id=sc.current_source_run_id AND fresh.external_product_id=l.external_product_id
 AND fresh.external_variant_id=l.external_variant_id AND fresh.original_sku=l.external_sku
 WHERE v.product_id=$1 AND c.shop_id=$2 ORDER BY v.sku,c.name,l.id`, product, out.ShopID)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		l := SetupLink{Issues: []string{}}
		var status string
		var m map[string]string
		var expired bool
		if e = rows.Scan(&l.ListingID, &l.VariantID, &l.ChannelID, &l.Platform, &l.Channel, &l.SKU, &l.Listed, &l.Current, &l.SessionID, &l.Mode, &l.Revision, &l.Status, &status, &m, &expired); e != nil {
			return out, e
		}
		if expired {
			l.Status = "EXPIRED"
		}
		if !l.Current {
			l.Issues = append(l.Issues, "IDENTITY")
		}
		if !contains([]string{"active", "enabled", "publish"}, strings.ToLower(status)) {
			l.Issues = append(l.Issues, "NOT_SELLING")
		}
		switch l.Platform {
		case "shopify":
			if m["inventory_tracked"] != "true" {
				l.Issues = append(l.Issues, "TRACK_STOCK")
			}
			if m["selected_location_gid"] == "" || m["inventory_item_gid"] == "" {
				l.Issues = append(l.Issues, "LOCATION")
			}
		case "woocommerce":
			if m["stock_mode"] != "managed" {
				l.Issues = append(l.Issues, "TRACK_STOCK")
			}
			if m["backorders"] != "no" {
				l.Issues = append(l.Issues, "BACKORDERS")
			}
		case "lazada":
			if m["warehouse_mode"] != "dropshipping" || m["fbl"] != "false" {
				l.Issues = append(l.Issues, "LOCATION")
			}
		}
		if s.Controller == nil || !s.Controller.Enabled(l.Platform) {
			l.Issues = append(l.Issues, "CONTROL_DISABLED")
		}
		out.Links = append(out.Links, l)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

func (h CatalogHandler) Setup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || p.Role != auth.RoleAdmin {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	service, ok := h.Service.(interface {
		ProductSetup(context.Context, string, string) (ProductSetup, error)
	})
	if !ok {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	out, e := service.ProductSetup(r.Context(), p.ID, chi.URLParam(r, "productID"))
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
