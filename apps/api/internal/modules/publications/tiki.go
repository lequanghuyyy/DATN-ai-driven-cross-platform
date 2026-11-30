package publications

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

func (s *Service) WithTikiConfig(cfg config.TikiConfig) *Service {
	s.tikiEnabled, s.tikiSeller, s.tikiCredentials = cfg.Enabled, cfg.ExpectedSellerID, tiki.CredentialFingerprint(cfg)
	return s
}

func (s *Service) tikiPreflight(ctx context.Context, q queryer, productID string, input ActionInput, result Preview) (Preview, error) {
	result.Supported, result.Ready = false, false
	var shops int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM shops`).Scan(&shops); err != nil {
		return Preview{}, err
	}
	if shops != 1 {
		return Preview{}, ErrInvalid
	}
	var connected bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c
		JOIN tiki_connections t ON t.channel_id=c.id AND t.shop_id=c.shop_id
		WHERE c.id=$1::uuid AND c.code='tiki' AND c.environment='production' AND c.status='connected'
		AND t.status='connected' AND t.seller_id=$2 AND t.credential_fingerprint=$3
		AND (SELECT count(*) FROM shops)=1)`, input.ChannelID, s.tikiSeller, s.tikiCredentials).Scan(&connected); err != nil {
		return Preview{}, err
	}
	if !s.tikiEnabled || !connected {
		result.addIssue("TIKI_CONNECTION_NOT_VERIFIED", "Cần một Core shop và kết nối Tiki đúng seller/credentials/environment hiện hành.", "channel_id")
	}
	spec := input.TikiSpec
	if spec == nil {
		var raw []byte
		err := q.QueryRow(ctx, `SELECT configuration->'tiki_spec' FROM channel_product_publications
			WHERE channel_id=$1::uuid AND product_id=$2::uuid`, input.ChannelID, productID).Scan(&raw)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Preview{}, err
		}
		if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &spec) != nil {
			return Preview{}, ErrInvalid
		}
	}
	if !tiki.ValidPublicationSpec(spec) {
		return Preview{}, ErrInvalid
	}
	core := tiki.PublicationProjection{Variants: []tiki.PublicationVariant{}}
	if err := q.QueryRow(ctx, `SELECT name,COALESCE(description,''),currency FROM products WHERE id=$1::uuid`, productID).
		Scan(&core.Name, &core.Description, &core.Currency); err != nil {
		return Preview{}, err
	}
	rows, err := q.Query(ctx, `SELECT v.sku,
		CASE WHEN cp.override_amount IS NOT NULL AND cp.currency<>p.currency THEN ''
			ELSE COALESCE(cp.override_amount::text,v.price_minor::text,'') END,
		CASE WHEN cp.override_amount IS NOT NULL THEN 'channel_override' ELSE 'core' END
		FROM product_variants v JOIN products p ON p.id=v.product_id
		LEFT JOIN channel_variant_prices cp ON cp.channel_id=$2::uuid AND cp.variant_id=v.id
		WHERE v.product_id=$1::uuid AND v.is_active ORDER BY v.sku,v.id`, productID, input.ChannelID)
	if err != nil {
		return Preview{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var variant tiki.PublicationVariant
		if err := rows.Scan(&variant.SKU, &variant.Price, &variant.Source); err != nil {
			return Preview{}, err
		}
		// PostgreSQL numeric scale is not a fractional price when all decimal places are zero.
		variant.Price = normalizeTikiPrice(variant.Price)
		core.Variants = append(core.Variants, variant)
	}
	if err := rows.Err(); err != nil {
		return Preview{}, err
	}
	result.TikiProduct = &core
	for _, issue := range tiki.PublicationIssues(spec, core, string(input.Operation)) {
		result.addIssue(issue.Code, issue.Message, issue.Field)
	}
	return result, nil
}

func normalizeTikiPrice(value string) string {
	for i := 0; i < len(value); i++ {
		if value[i] != '.' {
			continue
		}
		for _, digit := range value[i+1:] {
			if digit != '0' {
				return value
			}
		}
		return value[:i]
	}
	return value
}
