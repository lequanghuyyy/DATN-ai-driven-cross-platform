package publicationworkflows

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
)

type PublicationSettings struct {
	ExpectedProductVersion int64    `json:"expected_product_version"`
	VariantIDs             []string `json:"variant_ids"`
	ChannelIDs             []string `json:"channel_ids"`
	Reservations           []struct {
		VariantID string `json:"variant_id"`
		Revision  int64  `json:"pos_revision"`
		Quantity  *int64 `json:"quantity"`
	} `json:"reservations"`
}

func (h Handler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	var input PublicationSettings
	if decodeWorkflowJSON(r, &input) != nil {
		h.writeError(w, ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	if err := h.Service.SaveSettings(ctx, chi.URLParam(r, "productId"), input); err != nil {
		h.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) SaveSettings(ctx context.Context, product string, in PublicationSettings) error {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !validProductID(principal.ID) {
		return ErrActorRequired
	}
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	if !validProductID(product) || in.ExpectedProductVersion < 1 || len(in.VariantIDs) == 0 || len(in.VariantIDs) > 100 || len(in.ChannelIDs) > 3 || len(in.ChannelIDs)+len(in.Reservations) == 0 || len(in.Reservations) > len(in.VariantIDs) {
		return ErrInvalid
	}
	selected := map[string]bool{}
	for _, id := range in.VariantIDs {
		if !validProductID(id) || selected[id] {
			return ErrInvalid
		}
		selected[id] = true
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var version int64
	if err = tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1 AND status='active' FOR UPDATE`, product).Scan(&version); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if version != in.ExpectedProductVersion {
		return ErrStaleProductVersion
	}
	var pending bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM channel_publication_workflows WHERE product_id=$1 AND state IN ('queued','preparing','publishing','allocating'))`, product).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrConflict
	}
	tag, err := tx.Exec(ctx, `SELECT id FROM product_variants WHERE product_id=$1 AND is_active AND id=ANY($2::uuid[]) ORDER BY id FOR UPDATE`, product, in.VariantIDs)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(in.VariantIDs)) {
		return ErrInvalid
	}
	for _, channel := range in.ChannelIDs {
		if !validProductID(channel) {
			return ErrInvalid
		}
		if err = saveSelection(ctx, tx, product, channel, in.VariantIDs, principal.ID); err != nil {
			return err
		}
	}
	sort.Slice(in.Reservations, func(i, j int) bool { return in.Reservations[i].VariantID < in.Reservations[j].VariantID })
	repo := posquota.NewRepository(tx)
	for _, item := range in.Reservations {
		if !selected[item.VariantID] || item.Quantity == nil || *item.Quantity < 0 || item.Revision < 1 {
			return ErrInvalid
		}
		delete(selected, item.VariantID)
		err = repo.ReserveBeforePublication(ctx, item.VariantID, item.Revision, *item.Quantity, principal.ID)
		if errors.Is(err, posquota.ErrRevisionConflict) || errors.Is(err, posquota.ErrOnlineBudgetConflict) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Called with the product locked. Never reinterpret a queued job, overwrite an
// existing listing, or let a later catalogue sync expand a selected subset.
func saveSelection(ctx context.Context, tx pgx.Tx, product, channel string, ids []string, actor string) error {
	var valid, unchanged, started, full bool
	err := tx.QueryRow(ctx, `SELECT
        EXISTS(SELECT FROM channels WHERE id=$2 AND code IN ('shopify','woocommerce','lazada','tiki','ebay'))
        AND (SELECT count(*) FROM product_variants WHERE product_id=$1 AND is_active AND id=ANY($3::uuid[]))=cardinality($3),
        NOT EXISTS(SELECT FROM product_variants v WHERE v.product_id=$1 AND publication_selected($2,$1,v.id) IS DISTINCT FROM (v.id=ANY($3))),
        EXISTS(SELECT FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id WHERE l.channel_id=$2 AND v.product_id=$1)
        OR EXISTS(SELECT FROM channel_publication_requests WHERE product_id=$1 AND channel_id=$2 AND state<>'preflight_failed')
        OR EXISTS(SELECT FROM shopify_product_sync_jobs WHERE product_id=$1 AND channel_id=$2)
        OR EXISTS(SELECT FROM woocommerce_product_sync_jobs WHERE product_id=$1 AND channel_id=$2)
        OR EXISTS(SELECT FROM ebay_product_sync_jobs WHERE product_id=$1 AND channel_id=$2)
        OR EXISTS(SELECT FROM lazada_product_publish_jobs WHERE product_id=$1 AND channel_id=$2)
        OR EXISTS(SELECT FROM channel_product_publications WHERE product_id=$1 AND channel_id=$2 AND remote_product_id IS NOT NULL)
        OR EXISTS(SELECT FROM woocommerce_product_publications WHERE product_id=$1 AND channel_id=$2 AND remote_product_id IS NOT NULL)
        OR EXISTS(SELECT FROM lazada_product_publications WHERE product_id=$1 AND channel_id=$2 AND NULLIF(remote_item_id,'') IS NOT NULL),
        (SELECT count(*) FROM product_variants WHERE product_id=$1)=cardinality($3)`, product, channel, ids).Scan(&valid, &unchanged, &started, &full)
	if err != nil {
		return err
	}
	if !valid {
		return ErrInvalid
	}
	if unchanged {
		return nil
	}
	if started {
		return ErrConflict
	}
	if full {
		_, err = tx.Exec(ctx, `DELETE FROM publication_variant_selections WHERE product_id=$1 AND channel_id=$2`, product, channel)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO publication_variant_selections(product_id,channel_id,variant_ids,actor_user_id)
            VALUES($1,$2,$3,$4) ON CONFLICT(product_id,channel_id) DO UPDATE SET variant_ids=EXCLUDED.variant_ids,
            actor_user_id=EXCLUDED.actor_user_id,updated_at=clock_timestamp()`, product, channel, ids, actor)
	}
	return err
}
