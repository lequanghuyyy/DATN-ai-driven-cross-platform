package ai

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

func (s *Service) savedModes(ctx context.Context, start time.Time, scope operationalScope, limit, offset int) ([]StockModeItem, error) {
	valid := scope.ids(true, true)
	count, skip := limit, offset
	if scope != nil {
		count, skip = len(valid), 0
	}
	rows, err := s.repo.queries.ListSKUModeDecisions(ctx, dbgen.ListSKUModeDecisionsParams{ScopeIds: valid, PeriodStart: pgtype.Timestamptz{Time: start.UTC(), Valid: true}, RowLimit: int32(count), RowOffset: int32(skip)})
	if err != nil {
		return nil, err
	}
	items := make([]StockModeItem, 0, len(rows))
	for _, r := range rows {
		if scope == nil || scope[r.VariantID].matches(r.ListingIds, r.ChannelCodes, start) {
			items = append(items, stockModeItem(r))
		}
	}
	if scope != nil {
		items = items[min(offset, len(items)):min(offset+limit, len(items))]
	}
	return items, nil
}

func (s *Service) catalogModes(ctx context.Context, start time.Time, scope operationalScope, limit, offset int) ([]StockModeItem, error) {
	page, err := s.repo.queries.StockModeCatalog(ctx, dbgen.StockModeCatalogParams{Operational: scope != nil, Cutoff: pgtype.Timestamptz{Time: start.UTC(), Valid: true}, RowLimit: int32(limit), RowOffset: int32(offset)})
	if err != nil || len(page) == 0 {
		return nil, err
	}
	ids := make([]string, len(page))
	for i, row := range page {
		ids[i] = row.VariantID
	}
	rows, err := s.repo.queries.ListSKUModeDecisions(ctx, dbgen.ListSKUModeDecisionsParams{ScopeIds: ids, PeriodStart: pgtype.Timestamptz{Time: start.UTC(), Valid: true}, RowLimit: int32(len(ids))})
	if err != nil {
		return nil, err
	}
	decisions := map[string]dbgen.ListSKUModeDecisionsRow{}
	for _, r := range rows {
		decisions[r.VariantID] = r
	}
	replays, err := s.replayDecisions(ctx, start, ids)
	if err != nil {
		return nil, err
	}
	items := make([]StockModeItem, 0, len(page))
	for _, v := range page {
		var channels []StockModeChannel
		if err = json.Unmarshal(v.Channels, &channels); err != nil {
			return nil, err
		}
		r := decisions[v.VariantID]
		reason := scope.catalogReason(v, channels, r)
		var item StockModeItem
		if reason == "" {
			item = stockModeItem(r)
			if item.PlanID == "" && !item.stockStillHolds(v) {
				reason = "stock_changed"
			}
		}
		if reason != "" {
			// Missing or stale advice has no decision ID, plan or approval token.
			mode := v.StockMode
			if len(channels) == 1 && v.WithCounter { // one listing says nothing by itself, see skuInputs.currentMode
				mode = StockModeShared
				if v.PosDedicated {
					mode = StockModeSplit
				}
			}
			item = StockModeItem{VariantID: v.VariantID, SKU: v.SKU, ProductName: v.ProductName, Color: v.Color, Size: v.Size,
				CurrentMode: mode, RecommendedMode: mode, Reason: reason, Status: "in_effect",
				StockModeDetail: StockModeDetail{Stock: v.Online, Channels: channels}}
		}
		if replay, ok := replays[v.VariantID]; ok {
			replay.SKU, replay.ProductName, replay.Color, replay.Size = v.SKU, v.ProductName, v.Color, v.Size
			replay.CurrentMode = v.StockMode
			item = stockModeItem(replay)
		}
		item.ProductID, item.MasterSKU, item.POSReserved = v.ProductID, v.MasterSKU, v.PosReserved
		items = append(items, item)
	}
	return items, nil
}

// stockStillHolds: the stock the advice divided, and the counter's quota it saw, are still what they were.
func (item *StockModeItem) stockStillHolds(v dbgen.StockModeCatalogRow) bool {
	stock := v.Online
	var quota *int64
	if v.PosDedicated {
		quota = &v.PosReserved
	}
	if c := item.Counter; c != nil {
		if (c.QuotaNow == nil) != (quota == nil) || quota != nil && *c.QuotaNow != *quota {
			return false
		}
		if quota != nil && c.ManagedBy == counterByAdvice {
			stock += *quota
		}
	} else if quota != nil {
		return item.Stock == v.Online // advice stored before the counter was a seller knew only the online stock
	}
	return item.Stock == stock
}

func (idx operationalScope) catalogReason(v dbgen.StockModeCatalogRow, channels []StockModeChannel, r dbgen.ListSKUModeDecisionsRow) string {
	switch {
	case v.Status == "draft":
		return "draft"
	case v.Status != "active" || !v.IsActive:
		return "inactive"
	case v.PosPending:
		return "pos_pending"
	case len(channels) == 0:
		return "no_listing"
	case len(channels) == 1 && !v.WithCounter:
		return StockModeReasonSingle
	case len(channels) > SKUMaxListings:
		return StockModeReasonTooMany
	}
	if idx != nil {
		linked := idx[v.VariantID]
		if linked == nil {
			return "not_in_sync"
		}
		if linked.reason != "" {
			return linked.reason
		}
		if r.ID != "" && !linked.matches(r.ListingIds, r.ChannelCodes, r.PeriodStart.Time) {
			return SKUBlockScopeChange
		}
	}
	if r.ID == "" {
		return "not_calculated"
	}
	ids := make([]string, len(channels))
	for i, c := range channels {
		ids[i] = c.ListingID
	}
	if !sameStrings(ids, r.ListingIds) {
		return SKUBlockScopeChange
	}
	return ""
}
