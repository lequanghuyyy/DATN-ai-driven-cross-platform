package ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Development only. Production listings additionally require the shop's
// existing explicit scenario SKU allowlist and confirmation for this replay.
func (s *Service) WithRestockSimulations(productionSKUs []string) *Service {
	s.replayEnabled = true
	s.replayProductionSKUs = slices.Clone(productionSKUs)
	return s
}

type replayLink struct {
	Listing, Channel, Code, Environment, Identity string
	Verified                                      bool
}

type replaySnapshot struct {
	SKU      string
	Target   string
	Links    []replayLink
	Forecast SKUForecastResult
	Daily    map[string][]float64
}

type replayChannel struct {
	Code        string `json:"code"`
	Environment string `json:"environment"`
	Units       int    `json:"units"`
}

type replayOption struct {
	ID         string          `json:"id,omitempty"`
	VariantID  string          `json:"variant_id"`
	SKU        string          `json:"sku"`
	Target     string          `json:"target"`
	Expected   float64         `json:"expected"`
	ExpiresAt  time.Time       `json:"expires_at"`
	Channels   []replayChannel `json:"channels"`
	Production bool            `json:"production"`
	Blocked    string          `json:"blocked,omitempty"`
}

func (r replaySnapshot) option(variantID, id string, expires time.Time) replayOption {
	o := replayOption{ID: id, VariantID: variantID, SKU: r.SKU, Target: r.Target, Expected: r.Forecast.Expected, ExpiresAt: expires, Channels: []replayChannel{}}
	for _, l := range r.Links {
		o.Production = o.Production || l.Environment == "production"
		o.Channels = append(o.Channels, replayChannel{l.Code, l.Environment, int(sumFloats(r.Daily[l.Code]))})
	}
	return o
}

func replayManager(ctx context.Context, db dbgen.DBTX, actor string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM onboarding_shop_memberships m JOIN users u ON u.id=m.user_id
        WHERE u.id=$1::uuid AND u.is_active AND u.role='ADMIN' AND m.can_manage
        AND m.revoked_at IS NULL AND (SELECT count(*) FROM shops)=1)`, actor).Scan(&ok)
	return ok, err
}

// Bind all listings, including test channels, to the exact connection and
// mapping shown at activation. Never omit a real channel from a mixed SKU.
// Preview and activation require current targets. At receipt time the Core
// balance has advanced and PlanRestock checks RestockReady instead.
func replayLinks(ctx context.Context, db dbgen.DBTX, ids []string, requireCurrentStock bool) (map[string][]replayLink, error) {
	rows, err := db.Query(ctx, `SELECT l.variant_id::text,l.id::text,c.id::text,c.code,c.environment,
        jsonb_build_array(c.shop_id,onboarding_current_generation(c.id),l.external_product_id,
            l.external_variant_id,l.external_sku,l.external_inventory_item_id,l.external_location_id)::text,
        COALESCE(l.listed AND l.allocation_state='participating' AND c.status='connected'
            AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
            AND l.external_product_id<>'' AND l.external_variant_id<>''
            AND p.status='active' AND p.is_active AND v.is_active
            AND (NOT $2::boolean OR (
                l.target_quantity>=0 AND l.target_quantity=l.reported_quantity AND l.reported_at IS NOT NULL
                AND l.target_quantity=l.pushed_quantity AND l.pushed_version=l.target_version
                AND l.target_version=b.version AND l.target_version>0
                AND COALESCE(l.target_allocation_revision,0)=COALESCE(a.current_revision,0)
                AND (COALESCE(a.core_version,0)=0 OR l.target_version=a.core_version)
            )),false)
        FROM channel_listings l JOIN channels c ON c.id=l.channel_id
        JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
        LEFT JOIN inventory_balances b ON b.variant_id=v.id
        LEFT JOIN variant_allocation_state a ON a.variant_id=v.id
        WHERE l.variant_id=ANY($1::text[]::uuid[]) AND l.allocation_state IN ('participating','joining','leaving')
        ORDER BY l.variant_id,CASE c.code WHEN 'shopify' THEN 1 WHEN 'woocommerce' THEN 2
            WHEN 'lazada' THEN 3 WHEN 'tiki' THEN 4 ELSE 5 END,c.code,l.id`, ids, requireCurrentStock)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]replayLink{}
	for rows.Next() {
		var id string
		var l replayLink
		if err := rows.Scan(&id, &l.Listing, &l.Channel, &l.Code, &l.Environment, &l.Identity, &l.Verified); err != nil {
			return nil, err
		}
		out[id] = append(out[id], l)
	}
	return out, rows.Err()
}

// The picker and AI-02 must agree on the complete set of sellers.
func (s *Service) replayChannelBlock(sku string, links []replayLink) string {
	if len(links) < 2 || len(links) > SKUMaxListings {
		return "Cần từ 2 đến 4 kênh cùng tham gia phân bổ."
	}
	seen := map[string]bool{}
	for _, l := range links {
		if !l.Verified || seen[l.Code] || l.Code == counterChannel {
			return "Cần xác minh liên kết và hoàn tất đồng bộ tất cả kênh."
		}
		seen[l.Code] = true
		switch l.Environment {
		case "simulated", "sandbox", "development":
		case "production":
			if !slices.Contains(s.replayProductionSKUs, sku) || (l.Code != "tiki" && l.Code != "lazada") {
				return "SKU có kênh thật và chưa được cấp quyền chạy thử trên kênh đó."
			}
		default:
			return "Môi trường kênh chưa được hỗ trợ."
		}
	}
	return ""
}

func (s *Service) replayBlock(r replaySnapshot) string {
	if reason := s.replayChannelBlock(r.SKU, r.Links); reason != "" {
		return reason
	}
	if !usableStockForecast(&r.Forecast) {
		return "Dự báo chưa đủ điều kiện phân bổ."
	}
	for _, l := range r.Links {
		if l.Environment == "production" && !isStockModeRelease(&r.Forecast) {
			return "Kênh thật cần dự báo LightGBM đã xác minh."
		}
	}
	return ""
}

// H&M has daily totals, not marketplace identities. Smooth weighted round
// robin preserves every day's integer total and carries rounding across days.
// Use the existing H&M simulator's 60/40 for two sellers.
func replayDaily(links []replayLink, points []SKUHistoryPoint) map[string][]float64 {
	weights := map[int][]int{2: {60, 40}, 3: {50, 30, 20}, 4: {40, 30, 20, 10}}[len(links)]
	daily := map[string][]float64{}
	balances := make([]int, len(links))
	for _, l := range links {
		daily[l.Code] = make([]float64, skuLookback)
	}
	for i, p := range points[:skuLookback] {
		for unit := 0; unit < int(p.Sold); unit++ {
			best := 0
			for j, w := range weights {
				balances[j] += w
				if balances[j] > balances[best] {
					best = j
				}
			}
			daily[links[best].Code][i]++
			balances[best] -= 100
		}
	}
	return daily
}

// Keep an expiring, server-owned preview. Replaying the entire catalogue
// neither switches on AI-02 nor changes any previously enabled simulation.
func (s *Service) previewReplays(ctx context.Context, sim *skuSimulation, links map[string][]replayLink) error {
	actor, ok := auth.PrincipalFromContext(ctx)
	if !ok || actor.Role != auth.RoleAdmin || !s.replayEnabled || !s.restockEnabled || len(sim.Period.Items) == 0 {
		return nil
	}
	allowed, err := replayManager(ctx, s.repo.db, actor.ID)
	if err != nil || !allowed {
		return err
	}
	generated, err := time.Parse(time.RFC3339, sim.GeneratedAt)
	if err != nil {
		return err
	}
	expires := generated.Add(24 * time.Hour)
	sim.Restock = map[string]replayOption{}
	selected, _ := s.selection(ctx, FeatureStockMode)
	for _, row := range sim.Period.Items {
		r := replaySnapshot{SKU: row.SKU, Target: sim.Period.Date, Links: links[row.VariantID], Forecast: *row.SKUForecastResult}
		reason := s.replayBlock(r)
		if selected != StockModeRestock && selected != StockModeAuto {
			reason = "Chọn tự áp dụng khi nhập hàng trong Cài đặt AI."
		}
		var id string
		if reason == "" {
			r.Daily = replayDaily(r.Links, sim.Histories[row.VariantID].Points)
			err := s.repo.db.QueryRow(ctx, `INSERT INTO ai_restock_simulations(variant_id,actor_id,snapshot,generated_at,expires_at)
                VALUES ($1::uuid,$2::uuid,$3::jsonb,$4,$5)
                ON CONFLICT (variant_id,actor_id) WHERE enabled_after_version IS NULL DO UPDATE SET
                    id=gen_random_uuid(),snapshot=excluded.snapshot,generated_at=excluded.generated_at,expires_at=excluded.expires_at
                RETURNING id::text`, row.VariantID, actor.ID, r, generated, expires).Scan(&id)
			if err != nil {
				return err
			}
		}
		option := r.option(row.VariantID, id, expires)
		option.Blocked = reason
		sim.Restock[row.VariantID] = option
	}
	return nil
}

// Only the selected SKU's approved snapshot may replace the demand input.
// Unrelated or old receipts are ineligible even if dispatch was delayed.
func (s *Service) activeReplay(ctx context.Context, tx pgx.Tx, variant string, lock bool) (string, *replaySnapshot, error) {
	if !s.replayEnabled || !s.restockEnabled {
		return "", nil, nil
	}
	query := `SELECT r.id::text,r.actor_id::text,r.snapshot FROM ai_restock_simulations r
        JOIN product_variants v ON v.id=r.variant_id AND v.sku=r.snapshot->>'SKU'
        WHERE r.variant_id=$1::uuid AND r.enabled_after_version IS NOT NULL AND r.expires_at>$2
        AND EXISTS (SELECT FROM sync_events e WHERE e.variant_id=r.variant_id AND e.version>r.enabled_after_version
            AND (e.source,e.operation) IN (('receiving','received'),('adjust','adjusted'))
            AND (e.after->>'on_hand')::bigint > (e.before->>'on_hand')::bigint)`
	if lock {
		query += " FOR SHARE OF r"
	}
	var id, actor string
	var data []byte
	err := tx.QueryRow(ctx, query, variant, s.now()).Scan(&id, &actor, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	var r replaySnapshot
	if err = json.Unmarshal(data, &r); err != nil {
		return "", nil, err
	}
	allowed, err := replayManager(ctx, tx, actor)
	if err != nil || !allowed || s.replayBlock(r) != "" {
		return "", nil, err
	}
	links, err := replayLinks(ctx, tx, []string{variant}, false)
	if err != nil || !slices.Equal(r.Links, links[variant]) {
		return "", nil, err
	}
	return id, &r, nil
}

// Read-only display in the current seller catalogue. A newer plan, including
// a manual one, supersedes the demo result. Never issue an approval token.
func (s *Service) replayDecisions(ctx context.Context, start time.Time, ids []string) (map[string]dbgen.ListSKUModeDecisionsRow, error) {
	if !s.replayEnabled {
		return nil, nil
	}
	rows, err := s.repo.db.Query(ctx, `SELECT variant_id::text,id::text,status,created_at,
            restock_replay->>'mode',restock_replay->'detail'
        FROM (SELECT DISTINCT ON(p.variant_id) p.variant_id,p.id,p.status,p.created_at,p.restock_replay
            FROM allocation_plans p WHERE p.variant_id=ANY($1::text[]::uuid[])
            ORDER BY p.variant_id,p.created_at DESC,p.id DESC) latest
        WHERE restock_replay->>'period'=$2`, ids, start.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]dbgen.ListSKUModeDecisionsRow{}
	for rows.Next() {
		r := dbgen.ListSKUModeDecisionsRow{Reason: StockModeReasonRule, AppliedBy: "auto"}
		if err := rows.Scan(&r.VariantID, &r.PlanID, &r.PlanStatus, &r.AppliedAt, &r.RecommendedMode, &r.Detail); err != nil {
			return nil, err
		}
		r.UpdatedAt = r.AppliedAt
		out[r.VariantID] = r
	}
	return out, rows.Err()
}
