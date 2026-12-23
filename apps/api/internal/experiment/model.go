package experiment

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// OrderResult is one row of orders.jsonl: the channel's decision AND the Core's decision about
// the same order, side by side. The whole point of the oversell experiment is that these two
// can disagree, and a record that stored only one of them could not show it.
type OrderResult struct {
	Sequence               int    `json:"sequence"`
	Source                 string `json:"source"`
	ChannelCode            string `json:"channel_code,omitempty"`
	ExternalOrderID        string `json:"external_order_id,omitempty"`
	ExternalListingID      string `json:"external_listing_id,omitempty"`
	VariantID              string `json:"variant_id,omitempty"`
	SKU                    string `json:"sku,omitempty"`
	Quantity               int64  `json:"quantity"`
	ChannelPublished       *int64 `json:"channel_published,omitempty"`
	ChannelAvailableBefore *int64 `json:"channel_available_before,omitempty"`
	ChannelAccepted        *bool  `json:"channel_accepted,omitempty"`
	RefusalReason          string `json:"refusal_reason,omitempty"`
	CoreStatus             string `json:"core_status,omitempty"`
	CoreReason             string `json:"core_reason,omitempty"`
	OrderID                string `json:"order_id,omitempty"`
	OversellQuantity       int64  `json:"oversell_quantity"`
	LatencyMS              int64  `json:"latency_ms,omitempty"`
	AcceptedAt             string `json:"accepted_at,omitempty"`
	CoreDecidedAt          string `json:"core_decided_at,omitempty"`
}

// channelStock is one listing's view of what the channel holds: the last quantity the poller
// published to it, and how much it has accepted since that publication. Available is derived,
// not stored, so the two numbers a reader can see always add up.
type channelStock struct {
	channelID    string
	channelCode  string
	externalSKU  string
	published    int64
	accepted     int64
	lastPushedAt *time.Time
}

func (s *channelStock) available() int64 { return s.published - s.accepted }

type decision struct {
	accepted        bool
	reason          string
	published       int64
	availableBefore int64
}

// channelModel is a deliberately simple marketplace stand-in: it publishes a quantity, accepts
// orders against it up to that quantity, and never checks the Core's stock. That last part is
// the point. A real platform does not call the shop's database before confirming a sale; it
// sells what it was told, which is exactly how a stale publication becomes an oversell.
type channelModel struct {
	mu     sync.Mutex
	stocks map[string]*channelStock
	db     *database
}

func newChannelModel(db *database) *channelModel {
	return &channelModel{stocks: make(map[string]*channelStock), db: db}
}

// observe folds a committed poll result into the model. A listing whose pushed_at moved is a NEW
// publication: the channel replaces its published quantity and forgets what it had accepted,
// because a fresh stock number is a fresh shelf.
func (m *channelModel) observe(ctx context.Context, variantID string) error {
	listings, err := m.db.listingsForVariant(ctx, variantID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	for _, listing := range listings {
		stock, ok := m.stocks[listing.ExternalSKU]
		if !ok {
			stock = &channelStock{channelID: listing.ChannelID, channelCode: listing.ChannelCode, externalSKU: listing.ExternalSKU}
			m.stocks[listing.ExternalSKU] = stock
		}
		if listing.PushedAt != nil && (stock.lastPushedAt == nil || listing.PushedAt.After(*stock.lastPushedAt)) {
			stock.published = quantityOf(listing.PushedQuantity, listing.ReportedQuantity)
			stock.accepted = 0
			stock.lastPushedAt = listing.PushedAt
		}
	}
	m.mu.Unlock()
	return m.persistAll(ctx)
}

func quantityOf(values ...*int64) int64 {
	for _, value := range values {
		if value != nil {
			return *value
		}
	}
	return 0
}

// accept lets the channel take or refuse an order without asking the Core.
func (m *channelModel) accept(ctx context.Context, externalSKU string, quantity int64) (decision, error) {
	m.mu.Lock()
	stock, ok := m.stocks[externalSKU]
	if !ok {
		m.mu.Unlock()
		return decision{accepted: false, reason: "channel has no publication for this listing"}, nil
	}
	d := stock.take(quantity)
	m.mu.Unlock()
	if err := m.persistAll(ctx); err != nil {
		return d, err
	}
	return d, nil
}

// take is shared by the durable simulator and logical-time replay. The caller
// owns the stock or holds the channelModel lock.
func (stock *channelStock) take(quantity int64) decision {
	d := decision{published: stock.published, availableBefore: stock.available()}
	if d.availableBefore >= quantity {
		stock.accepted += quantity
		d.accepted = true
	} else {
		d.reason = fmt.Sprintf("channel only holds %d available but the order asks for %d", d.availableBefore, quantity)
	}
	return d
}

// lookup returns a copy of one listing's state for evidence without exposing the map.
func (m *channelModel) lookup(externalSKU string) *channelStock {
	m.mu.Lock()
	defer m.mu.Unlock()
	stock, ok := m.stocks[externalSKU]
	if !ok {
		return nil
	}
	copied := *stock
	return &copied
}

type channelRow struct {
	ChannelCode       string `json:"channel_code"`
	ExternalSKU       string `json:"external_sku"`
	PublishedQuantity int64  `json:"published_quantity"`
	AcceptedSince     int64  `json:"accepted_since_publish"`
	AvailableQuantity int64  `json:"available_quantity"`
	LastPushedAt      string `json:"last_pushed_at,omitempty"`
	ObservedAt        string `json:"observed_at"`
}

func (m *channelModel) rows(observedAt time.Time) []channelRow {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.stocks))
	for key := range m.stocks {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]channelRow, 0, len(keys))
	for _, key := range keys {
		stock := m.stocks[key]
		row := channelRow{
			ChannelCode: stock.channelCode, ExternalSKU: stock.externalSKU,
			PublishedQuantity: stock.published, AcceptedSince: stock.accepted,
			AvailableQuantity: stock.available(), ObservedAt: observedAt.UTC().Format(time.RFC3339Nano),
		}
		if stock.lastPushedAt != nil {
			row.LastPushedAt = stock.lastPushedAt.UTC().Format(time.RFC3339Nano)
		}
		rows = append(rows, row)
	}
	return rows
}

func (m *channelModel) persistAll(ctx context.Context) error {
	m.mu.Lock()
	type persistRow struct {
		channelID string
		row       channelRow
	}
	toWrite := make([]persistRow, 0, len(m.stocks))
	for _, stock := range m.stocks {
		row := channelRow{
			ChannelCode: stock.channelCode, ExternalSKU: stock.externalSKU,
			PublishedQuantity: stock.published, AcceptedSince: stock.accepted,
			AvailableQuantity: stock.available(),
		}
		toWrite = append(toWrite, persistRow{channelID: stock.channelID, row: row})
	}
	m.mu.Unlock()
	for _, item := range toWrite {
		_, err := m.db.pool.Exec(ctx, `INSERT INTO experiment_channel_stock
			(channel_id, channel_code, published_quantity, accepted_since_publish, available_quantity, last_pushed_at, updated_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, clock_timestamp())
			ON CONFLICT (channel_id) DO UPDATE SET channel_code = EXCLUDED.channel_code,
			    published_quantity = EXCLUDED.published_quantity,
			    accepted_since_publish = EXCLUDED.accepted_since_publish,
			    available_quantity = EXCLUDED.available_quantity,
			    last_pushed_at = EXCLUDED.last_pushed_at,
			    updated_at = clock_timestamp()`,
			item.channelID, item.row.ChannelCode, item.row.PublishedQuantity, item.row.AcceptedSince, item.row.AvailableQuantity, nullableTime(item.row.LastPushedAt))
		if err != nil {
			return err
		}
	}
	return nil
}

// experimentOrderStmt persists one channel order's two decisions. It is written even when the
// Core confirmed the order, because "the channel accepted and the Core agreed" is the row that
// gives the oversell count its denominator.
func (m *channelModel) recordOrder(ctx context.Context, runID string, result OrderResult) error {
	_, err := m.db.pool.Exec(ctx, `INSERT INTO experiment_channel_orders
		(run_id, sequence, source, channel_id, channel_code, external_order_id, external_listing_id,
		 variant_id, sku, quantity, channel_published, channel_available_before, channel_accepted,
		 refusal_reason, core_status, core_reason, order_id, oversell_quantity, latency_ms, accepted_at, core_decided_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
		ON CONFLICT (run_id, sequence) DO NOTHING`,
		runID, result.Sequence, result.Source, nullableText(result.ChannelCode == "" || result.Source == "core-pos", m.channelIDFor(result.ExternalListingID)), nullableText(result.ChannelCode == "", result.ChannelCode),
		nullableText(result.ExternalOrderID == "", result.ExternalOrderID), nullableText(result.ExternalListingID == "", result.ExternalListingID),
		nullableText(result.VariantID == "", result.VariantID), nullableText(result.SKU == "", result.SKU), result.Quantity,
		result.ChannelPublished, result.ChannelAvailableBefore, result.ChannelAccepted,
		nullableText(result.RefusalReason == "", result.RefusalReason), nullableText(result.CoreStatus == "", result.CoreStatus),
		nullableText(result.CoreReason == "", result.CoreReason), nullableText(result.OrderID == "", result.OrderID),
		result.OversellQuantity, nullableInt(result.LatencyMS), nullableText(result.AcceptedAt == "", result.AcceptedAt), nullableText(result.CoreDecidedAt == "", result.CoreDecidedAt))
	return err
}

func (m *channelModel) channelIDFor(externalSKU string) string {
	if externalSKU == "" {
		return ""
	}
	if stock := m.lookup(externalSKU); stock != nil {
		return stock.channelID
	}
	return ""
}

func nullableText(empty bool, value string) any {
	if empty || value == "" {
		return nil
	}
	return value
}

func nullableInt(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func nullableTime(value string) any {
	if value == "" {
		return nil
	}
	return value
}
