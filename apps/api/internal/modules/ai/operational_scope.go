package ai

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// nil preserves the historical/demo policy. An empty non-nil scope means no eligible SKUs.
type operationalScope map[string]*linkedSKU
type linkedSKU struct {
	row        dbgen.AIOperationalListingsRow
	ids, codes []string
	channels   []StockModeChannel
	mapped     time.Time // when the last listing was linked
	since      time.Time // when the first one was
	reason     string
}

// sellers counts the places that sell this SKU's stock: its listings, and the shop counter when it sells it too.
func (v *linkedSKU) sellers() int {
	if v.row.WithCounter {
		return len(v.ids) + 1
	}
	return len(v.ids)
}

// divisible: there are at least two sellers to divide the stock between, and no more listings than the rule supports.
func (v *linkedSKU) divisible() bool {
	return len(v.ids) > 0 && v.sellers() >= 2 && len(v.ids) <= SKUMaxListings
}

func (s *Service) operational(ctx context.Context) (operationalScope, error) {
	if !s.operationalScope || s.hmDemo {
		return nil, nil
	}
	rows, err := s.repo.queries.AIOperationalListings(ctx, pgtype.Timestamptz{Time: skuCutoff(s.now()), Valid: true})
	if err != nil {
		return nil, err
	}
	return indexListings(rows), nil
}

func indexListings(rows []dbgen.AIOperationalListingsRow) operationalScope {
	idx := operationalScope{}
	for _, r := range rows {
		v := idx[r.VariantID]
		if v == nil {
			v = &linkedSKU{row: r}
			idx[r.VariantID] = v
		}
		if !r.Linked {
			v.reason = SKUBlockScopeChange
			continue
		}
		v.ids = append(v.ids, r.ListingID)
		v.codes = append(v.codes, r.Code)
		v.channels = append(v.channels, StockModeChannel{ListingID: r.ListingID, Channel: r.Code, QuotaNow: r.Quota})
		if r.MappedAt.Time.After(v.mapped) {
			v.mapped = r.MappedAt.Time
		}
		if v.since.IsZero() || r.MappedAt.Time.Before(v.since) {
			v.since = r.MappedAt.Time
		}
		if r.Environment != "production" {
			v.reason = "test_channels"
		}
		if v.reason == "" && (!r.Verified || !r.Observed || !r.Separated.Valid || !r.Separated.Bool) {
			v.reason = "unverified_sales"
		}
	}
	for k, v := range idx {
		sort.Strings(v.ids)
		sort.Strings(v.codes)
		if len(v.ids) == 0 {
			delete(idx, k)
		} else if !uniqueStrings(v.codes) {
			v.reason = SKUBlockDuplicateChannel
		}
	}
	return idx
}

func (v *linkedSKU) matches(ids, codes []string, period time.Time) bool {
	return v != nil && v.reason == "" && !period.Before(v.mapped) && sameStrings(v.ids, ids) && sameStrings(v.codes, onlineCodes(codes))
}

func (idx operationalScope) ids(stock, eligible bool) []string {
	if idx == nil {
		return nil
	}
	ids := []string{}
	for id, v := range idx {
		if stock && !v.divisible() || eligible && v.reason != "" {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idx[ids[i]].row.SKU < idx[ids[j]].row.SKU })
	return ids
}

func (s *Service) candidates(ctx context.Context, stock bool) ([]string, operationalScope, error) {
	idx, err := s.operational(ctx)
	if err != nil {
		return nil, nil, err
	}
	if idx == nil {
		ids, e := s.repo.queries.SKUForecastCandidates(ctx)
		return ids, nil, e
	}
	return idx.ids(stock, true), idx, nil
}

// checkOperational returns the linked SKU, or nil when this deployment has no operational scope.
func (s *Service) checkOperational(ctx context.Context, id string, period time.Time, stock bool) (*linkedSKU, error) {
	idx, err := s.operational(ctx)
	if err != nil || idx == nil {
		return nil, err
	}
	v := idx[id]
	if v == nil || v.reason != "" || period.Before(v.mapped) || stock && !v.divisible() {
		return nil, ErrSKUStale
	}
	return v, nil
}

// Merge unavailable linked variants before slicing the current period. Never
// copy a stale decision ID, totals or approval fields into a placeholder.
func (idx operationalScope) currentForecasts(rows []dbgen.ListSKUForecastsRow, offset, limit int) []dbgen.ListSKUForecastsRow {
	byID := map[string]dbgen.ListSKUForecastsRow{}
	for _, r := range rows {
		byID[r.VariantID] = r
	}
	out := []dbgen.ListSKUForecastsRow{}
	for _, id := range idx.ids(false, false) {
		v, r := idx[id], byID[id]
		if !v.matches(r.ListingIds, r.ChannelCodes, r.PeriodStart.Time) {
			r = dbgen.ListSKUForecastsRow{VariantID: id, SKU: v.row.SKU, Status: "insufficient_history", LowConfidence: true}
		}
		out = append(out, r)
	}
	return out[min(offset, len(out)):min(offset+limit, len(out))]
}

func (idx operationalScope) currentModes(rows []dbgen.ListSKUModeDecisionsRow, offset, limit int) []dbgen.ListSKUModeDecisionsRow {
	out := []dbgen.ListSKUModeDecisionsRow{}
	seen := map[string]bool{}
	for _, r := range rows {
		if idx[r.VariantID].matches(r.ListingIds, r.ChannelCodes, r.PeriodStart.Time) {
			seen[r.VariantID] = true
			out = append(out, r)
		}
	}
	for _, id := range idx.ids(true, false) {
		if seen[id] {
			continue
		}
		v := idx[id]
		r := v.row
		reason := v.reason
		if reason == "" {
			reason = SKUBlockScopeChange
		}
		out = append(out, dbgen.ListSKUModeDecisionsRow{VariantID: id, SKU: r.SKU, ProductName: r.ProductName, Size: r.Size, Color: r.Color, Reason: reason, CurrentMode: r.StockMode, RecommendedMode: r.StockMode})
	}
	return out[min(offset, len(out)):min(offset+limit, len(out))]
}
