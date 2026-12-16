package onboarding

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SalesFeed is an observation export, never a forecast or an allocation command.
type SalesQuery struct {
	ShopID  string
	T, AsOf time.Time
}
type SalesMapping struct {
	ID, ListingID, ShopID, ChannelID, VariantID, AccountKey, Environment string
	ProductID, ExternalVariantID, SKU                                    string
	Generation                                                           int64
	Eligible                                                             bool
	RecordedAt                                                           time.Time
}
type SalesWindow struct {
	MappingKey, Quota         string
	From, To, KnownAt         time.Time
	OrdersComplete, Separated bool
}
type SalesRevision struct {
	RegistryID, ObservationID, ChannelID, AccountKey, Environment, Fingerprint string
	KnownAt                                                                    time.Time
	Generation                                                                 int64
	Conflict                                                                   bool
	Order                                                                      OrderEvidence
}
type SalesLine struct {
	RegistryID    string                `json:"registry_id"`
	ObservationID string                `json:"observation_id"`
	LineID        string                `json:"line_id"`
	MappingKey    string                `json:"mapping_key"`
	ListingID     string                `json:"listing_id"`
	VariantID     string                `json:"variant_id"`
	ChannelID     string                `json:"channel_id"`
	AccountKey    string                `json:"account_key"`
	Environment   string                `json:"environment"`
	SourceAt      time.Time             `json:"source_at"`
	KnownAt       time.Time             `json:"known_at"`
	Units         int64                 `json:"units"`
	Refunds       []OrderRefundEvidence `json:"refunds"`
	Reason        string                `json:"reason"`
}
type SalesCoverage struct {
	ChannelID      string `json:"channel_id"`
	MappingKey     string `json:"mapping_key"`
	State          string `json:"state"`
	CoveredSeconds int64  `json:"covered_seconds"`
}
type SalesFeed struct {
	PinnedMappings   []SalesMapping  `json:"pinned_mappings"`
	InventorySource  string          `json:"inventory_source"`
	Version          string          `json:"version"`
	ShopID           string          `json:"shop_id"`
	T                time.Time       `json:"period_start"`
	End              time.Time       `json:"period_end"`
	AsOf             time.Time       `json:"as_of"`
	LabelAvailableAt time.Time       `json:"label_available_at"`
	Phase            string          `json:"phase"`
	State            string          `json:"state"`
	Fallback         string          `json:"fallback"`
	ScopeDigest      string          `json:"scope_digest"`
	Digest           string          `json:"digest"`
	Units            *int64          `json:"units"`
	Lines            []SalesLine     `json:"lines"`
	Coverage         []SalesCoverage `json:"coverage"`
}

func buildSalesFeed(q SalesQuery, channels []string, maps []SalesMapping, windows []SalesWindow, revisions []SalesRevision) SalesFeed {
	end, cut := q.T.Add(24*time.Hour), q.AsOf
	closeAt := q.T.Add(48 * time.Hour)
	phase := "provisional"
	if !cut.Before(closeAt) {
		cut = closeAt
		phase = "final"
	}
	f := SalesFeed{Version: "octoflow-sales/1.0.1", ShopID: q.ShopID, T: q.T.UTC(), End: end.UTC(), AsOf: cut.UTC(), LabelAvailableAt: closeAt.UTC(), Phase: phase, State: "complete", Fallback: "keep_current_policy_no_training", Lines: []SalesLine{}, Coverage: []SalesCoverage{}}
	sort.Strings(channels)
	f.ScopeDigest = sessionHash(channels)
	quarantine := false
	for _, w := range windows {
		if !w.KnownAt.After(cut) && w.To.After(q.T) && w.From.Before(end) && !w.Separated {
			quarantine = true
		}
	}
	latest := map[string]SalesMapping{}
	for _, m := range maps {
		if m.ShopID == q.ShopID && !m.RecordedAt.After(q.T) {
			old, ok := latest[m.ListingID]
			if !ok || m.RecordedAt.After(old.RecordedAt) || m.RecordedAt.Equal(old.RecordedAt) && m.ID > old.ID {
				latest[m.ListingID] = m
			}
		}
	}
	pinned := []SalesMapping{}
	for _, m := range latest {
		if m.Eligible {
			pinned = append(pinned, m)
		}
	}
	sort.Slice(pinned, func(i, j int) bool { return pinned[i].ID < pinned[j].ID })
	f.ScopeDigest = sessionHash([]any{channels, pinned})
	f.PinnedMappings = pinned
	f.InventorySource = "core-single-physical-pool"
	for _, ch := range channels {
		count := 0
		for _, m := range pinned {
			if m.ChannelID != ch {
				continue
			}
			count++
			c := SalesCoverage{ChannelID: ch, MappingKey: m.ID, State: "complete"}
			cursor := q.T
			exhausted := false
			ws := []SalesWindow{}
			for _, w := range windows {
				if w.MappingKey == m.ID && !w.KnownAt.After(cut) && w.OrdersComplete && w.Separated && w.Quota != "unknown" && !w.To.After(w.KnownAt) && w.KnownAt.Sub(w.To) <= 2*time.Hour && w.To.After(w.From) && w.To.Sub(w.From) <= 2*time.Hour {
					ws = append(ws, w)
				}
			}
			sort.Slice(ws, func(i, j int) bool { return ws[i].From.Before(ws[j].From) })
			covered := time.Duration(0)
			for _, w := range ws {
				from, to := w.From, w.To
				if from.Before(q.T) {
					from = q.T
				}
				if to.After(end) {
					to = end
				}
				if !to.After(from) {
					continue
				}
				if from.After(cursor) {
					cursor = from
				}
				if to.After(cursor) {
					covered += to.Sub(cursor)
					cursor = to
				}
				exhausted = exhausted || w.Quota == "exhausted"
			}
			c.CoveredSeconds = int64(covered.Seconds())

			if covered < 24*time.Hour {
				c.State = "missing"
				f.State = "missing"
			} else if exhausted {
				c.State = "quota_limited"
				if f.State == "complete" {
					f.State = "quota_limited"
				}
			}
			// Any version transition within the target day invalidates the pinned pool,
			// including A -> B -> A, even if final strings happen to match.
			for _, next := range maps {
				if next.ListingID == m.ListingID && next.RecordedAt.After(q.T) && next.RecordedAt.Before(end) && !next.RecordedAt.After(cut) {
					c.State = "mapping_changed"
					f.State = "missing"
				}
			}
			f.Coverage = append(f.Coverage, c)
		}
		if count == 0 {
			f.Coverage = append(f.Coverage, SalesCoverage{ChannelID: ch, State: "mapping_unverified"})
			f.State = "missing"
		}
	}
	if len(channels) == 0 {
		f.State = "missing"
	}
	selected := map[string]SalesRevision{}
	conflicts := map[string]bool{}
	for _, r := range revisions {
		if r.KnownAt.After(cut) || r.Order.SourceAt.After(cut) {
			continue
		}
		old, ok := selected[r.RegistryID]
		cmp := compareOrder(r.Order, old.Order)
		if !ok || cmp > 0 {
			selected[r.RegistryID] = r
		}
		if ok && cmp == 0 && r.Fingerprint != old.Fingerprint {
			conflicts[r.RegistryID] = true
		}
		conflicts[r.RegistryID] = conflicts[r.RegistryID] || r.Conflict
	}
	keys := []string{}
	for k := range selected {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	total := int64(0)
	for _, key := range keys {
		r := selected[key]
		o := r.Order
		if o.CreatedAt == nil {
			f.State = "missing"
			continue
		}
		if o.CreatedAt.Before(q.T) || !o.CreatedAt.Before(end) {
			continue
		}
		unknown := o.SalesOrigin == "" || o.SalesOrigin == "unknown"
		if unknown {
			quarantine = true
		}
		// An incomplete latest order is evidence of missing demand even when
		// there are no line rows to iterate. It must never become a zero label.
		if conflicts[key] || !o.LinesComplete || len(o.Lines) == 0 || o.ExpectedLineCount != len(o.Lines) {
			f.State = "missing"
			f.Lines = append(f.Lines, SalesLine{RegistryID: key, ObservationID: r.ObservationID, ChannelID: r.ChannelID, AccountKey: r.AccountKey, Environment: r.Environment, SourceAt: o.SourceAt, KnownAt: r.KnownAt, Reason: "ORDER_LINES_INCOMPLETE"})
			continue
		}
		seen := map[string]bool{}
		for _, line := range o.Lines {
			row := SalesLine{RegistryID: key, ObservationID: r.ObservationID, LineID: line.ID, ChannelID: r.ChannelID, AccountKey: r.AccountKey, Environment: r.Environment, SourceAt: o.SourceAt, KnownAt: r.KnownAt, Refunds: o.Refunds}
			switch {
			case unknown:
				row.Reason = "SOURCE_NOT_SEPARATED"
			case o.SalesOrigin != "natural":
				row.Reason = "EXCLUDED_" + o.SalesOrigin
			case o.Test == nil:
				row.Reason = "TEST_FLAG_UNKNOWN"
			case *o.Test:
				row.Reason = "EXCLUDED_TEST"
			case r.Environment != "production":
				row.Reason = "EXCLUDED_ENVIRONMENT"
			case conflicts[key] || !o.LinesComplete || o.ExpectedLineCount != len(o.Lines) || line.ID == "" || seen[line.ID]:
				row.Reason = "LINE_EVIDENCE_MISSING"
			}
			if row.Reason == "" && (o.SourceMetadata["warehouse_code"] != "" || line.SourceMetadata["warehouse_code"] != "" || line.SourceMetadata["is_fbl"] == "true" || line.SourceMetadata["inventory_type"] != "" || o.SourceMetadata["fulfillment_type"] != "" && o.SourceMetadata["fulfillment_type"] != "seller") {
				row.Reason = "WAREHOUSE_SCOPE_UNVERIFIED"
			}
			seen[line.ID] = true
			matched := []SalesMapping{}
			for _, m := range pinned {
				if m.ChannelID == r.ChannelID && m.AccountKey == r.AccountKey && m.Environment == r.Environment && m.Generation == r.Generation && m.ExternalVariantID == line.VariantID && m.ExternalVariantID != "" && (line.ProductID == "" || line.ProductID == m.ProductID) && (line.SKU == "" || line.SKU == m.SKU) {
					matched = append(matched, m)
				}
			}
			if row.Reason == "" {
				if len(matched) != 1 {
					row.Reason = "MAPPING_UNVERIFIED"
				} else {
					m := matched[0]
					row.MappingKey = m.ID
					row.ListingID = m.ListingID
					row.VariantID = m.VariantID
				}
			}
			if row.Reason == "" {
				if line.Cancelled == nil || *line.Cancelled < 0 || *line.Cancelled > line.Quantity || line.Quantity <= 0 || line.Quantity > 1000000000 || (line.Status == "cancelled" || line.Status == "canceled") && *line.Cancelled != line.Quantity {
					row.Reason = "CANCELLATION_UNKNOWN"
				} else {
					switch line.Status {
					case "pending", "ready_to_ship", "processing", "on-hold", "shipped", "delivered", "complete", "cancelled", "canceled", "returned":
						row.Units = line.Quantity - *line.Cancelled
					default:
						row.Reason = "STATUS_UNKNOWN"
					}
				}
			}
			if row.Reason == "" {
				total += row.Units
			} else if row.Reason != "EXCLUDED_TEST" && row.Reason != "EXCLUDED_self_purchase" && row.Reason != "EXCLUDED_simulated" && row.Reason != "EXCLUDED_hm_seed" && row.Reason != "EXCLUDED_ENVIRONMENT" {
				if f.State != "quarantined_source" {
					f.State = "missing"
				}
			}
			f.Lines = append(f.Lines, row)
		}
	}
	if quarantine {
		f.State = "quarantined_source"
	}
	if f.State == "complete" {
		f.Units = &total
		f.Fallback = ""
	}
	f.Digest = sessionHash(f)
	return f
}

type SalesFeedService struct{ pool *pgxpool.Pool }

func NewSalesFeedService(p *pgxpool.Pool) *SalesFeedService { return &SalesFeedService{p} }
func (s *SalesFeedService) Export(ctx context.Context, actor string, q SalesQuery) (SalesFeed, error) {
	var zero SalesFeed
	if !validActorShop(actor, q.ShopID) || q.T.IsZero() || q.AsOf.Before(q.T) || q.AsOf.Sub(q.T) > 365*24*time.Hour {
		return zero, ErrSessionInvalid
	}
	cut := q.AsOf
	if cut.After(q.T.Add(48 * time.Hour)) {
		cut = q.T.Add(48 * time.Hour)
	}
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return zero, e
	}
	defer rollbackSession(tx)
	if _, e = unifiedAuthorize(ctx, tx, actor, q.ShopID, false); e != nil {
		return zero, e
	}
	var now time.Time
	if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
		return zero, e
	}
	if q.AsOf.After(now) {
		return zero, ErrSessionInvalid
	}
	channels := []string{}
	rs, e := tx.Query(ctx, `SELECT id::text FROM channels WHERE shop_id=$1::uuid AND code IN ('shopify','woocommerce','lazada','tiki') AND created_at<=$2 ORDER BY id`, q.ShopID, q.T)
	if e != nil {
		return zero, e
	}
	for rs.Next() {
		var id string
		if e = rs.Scan(&id); e != nil {
			rs.Close()
			return zero, e
		}
		channels = append(channels, id)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		return zero, e
	}
	maps := []SalesMapping{}
	rs, e = tx.Query(ctx, `SELECT id::text,listing_id::text,shop_id::text,channel_id::text,variant_id::text,account_key,environment,generation,external_product_id,external_variant_id,external_sku,eligible,recorded_at FROM sales_mapping_versions WHERE shop_id=$1::uuid AND recorded_at<=$2 ORDER BY recorded_at,id LIMIT 10001`, q.ShopID, cut)
	if e != nil {
		return zero, e
	}
	for rs.Next() {
		var m SalesMapping
		if e = rs.Scan(&m.ID, &m.ListingID, &m.ShopID, &m.ChannelID, &m.VariantID, &m.AccountKey, &m.Environment, &m.Generation, &m.ProductID, &m.ExternalVariantID, &m.SKU, &m.Eligible, &m.RecordedAt); e != nil {
			rs.Close()
			return zero, e
		}
		maps = append(maps, m)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		return zero, e
	}
	if len(maps) > 10000 {
		return zero, ErrSessionInvalid
	}
	windows := []SalesWindow{}
	rs, e = tx.Query(ctx, `SELECT w.mapping_key::text,w.quota_state,w.covered_from,w.covered_to,w.recorded_at,w.orders_complete,w.source_separated FROM sales_observation_windows w JOIN sales_mapping_versions m ON m.id=w.mapping_key WHERE m.shop_id=$1::uuid AND w.recorded_at<=$2 AND w.covered_to>$3 AND w.covered_from<$4 LIMIT 100001`, q.ShopID, cut, q.T, q.T.Add(24*time.Hour))
	if e != nil {
		return zero, e
	}
	for rs.Next() {
		var w SalesWindow
		if e = rs.Scan(&w.MappingKey, &w.Quota, &w.From, &w.To, &w.KnownAt, &w.OrdersComplete, &w.Separated); e != nil {
			rs.Close()
			return zero, e
		}
		windows = append(windows, w)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		return zero, e
	}
	if len(windows) > 100000 {
		return zero, ErrSessionInvalid
	}
	revisions := []SalesRevision{}
	rs, e = tx.Query(ctx, `SELECT r.id::text,o.id::text,a.channel_id::text,a.account_key,a.environment,o.connection_generation,o.fingerprint,o.received_at,o.payload,EXISTS(SELECT 1 FROM external_order_intake_conflicts c WHERE c.registry_id=r.id AND c.created_at<=$2) FROM external_order_registry r JOIN external_order_accounts a ON a.id=r.account_id JOIN external_order_observations o ON o.registry_id=r.id WHERE a.shop_id=$1::uuid AND o.received_at<=$2 LIMIT 100001`, q.ShopID, cut)
	if e != nil {
		return zero, e
	}
	for rs.Next() {
		var r SalesRevision
		var b []byte
		if e = rs.Scan(&r.RegistryID, &r.ObservationID, &r.ChannelID, &r.AccountKey, &r.Environment, &r.Generation, &r.Fingerprint, &r.KnownAt, &b, &r.Conflict); e != nil {
			rs.Close()
			return zero, e
		}
		if e = json.Unmarshal(b, &r.Order); e != nil {
			rs.Close()
			return zero, e
		}
		revisions = append(revisions, r)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		return zero, e
	}
	if len(revisions) > 100000 {
		return zero, ErrSessionInvalid
	}
	f := buildSalesFeed(q, channels, maps, windows, revisions)
	return f, tx.Commit(ctx)
}
