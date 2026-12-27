package lazada

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type orderHeader struct {
	ID                remoteID        `json:"order_id"`
	OrderNumber       remoteID        `json:"order_number"`
	UpdatedAt         string          `json:"updated_at"`
	CreatedAt         string          `json:"created_at"`
	Currency          string          `json:"currency"`
	CustomerFirstName string          `json:"customer_first_name"`
	CustomerLastName  string          `json:"customer_last_name"`
	CustomerPhone     string          `json:"customer_phone"`
	CustomerEmail     string          `json:"customer_email"`
	Email             string          `json:"email"`
	RecipientInfo     lazadaRecipient `json:"recipient_info"`
	AddressShipping   lazadaAddress   `json:"address_shipping"`
	BuyerNote         string          `json:"buyer_note"`
	DeliveryInfo      string          `json:"delivery_info"`
	ShippingType      string          `json:"shipping_type"`
}

type lazadaRecipient struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

type lazadaAddress struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	Phone2    string `json:"phone2"`
	Address   string `json:"address"`
	Address1  string `json:"address1"`
	Address2  string `json:"address2"`
	Address3  string `json:"address3"`
	Address4  string `json:"address4"`
	Address5  string `json:"address5"`
}
type orderItem struct {
	ID             remoteID   `json:"order_item_id"`
	OrderID        remoteID   `json:"order_id"`
	SKUID          remoteID   `json:"sku_id"`
	SellerSKU      string     `json:"sku"`
	ProductID      remoteID   `json:"product_id"`
	Status         string     `json:"status"`
	Name           string     `json:"name"`
	Currency       string     `json:"currency"`
	FBL            remoteFlag `json:"is_fbl"`
	BizGroup       remoteID   `json:"biz_group"`
	PackageID      string     `json:"package_id"`
	TrackingNumber string     `json:"tracking_code"`
	Digital        remoteFlag `json:"is_digital"`
	SOF            remoteFlag `json:"delivery_option_sof"`
}

type remoteFlag bool

func (flag *remoteFlag) UnmarshalJSON(raw []byte) error {
	switch strings.ToLower(strings.Trim(string(raw), `"`)) {
	case "", "null", "0", "false":
		*flag = false
	case "1", "true":
		*flag = true
	default:
		return fmt.Errorf("invalid Lazada flag")
	}
	return nil
}

type ordersPage struct {
	Data *struct {
		Total  int           `json:"countTotal"`
		Orders []orderHeader `json:"orders"`
	} `json:"data"`
}

type OrderPoller struct {
	Pool     *pgxpool.Pool
	Repo     *Repository
	Client   *Client
	Inbound  orders.InboundCommands
	Interval time.Duration
	// Optional follow-up after order ingestion has committed.
	AfterPoll func(context.Context, string)
}

func (p *OrderPoller) Run(ctx context.Context) error {
	if p == nil || p.Pool == nil || p.Repo == nil || p.Client == nil || p.Inbound == nil {
		return ErrNotConnected
	}
	interval := p.Interval
	if interval <= 0 {
		interval = config.DefaultOrderPollInterval
	}
	// Fast webhook handling remains separate; polling every 10 seconds exhausts test app quotas.
	if interval < time.Minute {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		_, _ = p.Step(ctx)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
func (p *OrderPoller) Step(ctx context.Context) (int, error) {
	rows, err := p.Pool.Query(ctx, `SELECT l.channel_id::text FROM lazada_connections l JOIN channels c ON c.id=l.channel_id
		WHERE c.code='lazada' AND c.status='connected' AND l.status='connected' ORDER BY l.channel_id`)
	if err != nil {
		return 0, err
	}
	channelIDs := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		channelIDs = append(channelIDs, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	processed := 0
	var pollErr error
	for _, id := range channelIDs {
		count, err := p.PollChannel(ctx, id)
		processed += count
		pollErr = errors.Join(pollErr, err)
	}
	return processed, pollErr
}

// RetryOrder re-reads one durable receipt after an operator resolves its SKU mapping.
// It shares the poller's advisory lock and the Core inbound idempotency boundary.
func (p *OrderPoller) RetryOrder(ctx context.Context, channelID, orderID string) error {
	return p.readOrder(ctx, channelID, orderID, true)
}

func (p *OrderPoller) readOrder(ctx context.Context, channelID, orderID string, requireReceipt bool) error {
	if p == nil || p.Pool == nil || p.Inbound == nil || orderID == "" || len(orderID) > 32 || strings.IndexFunc(orderID, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return ErrNotConnected
	}
	lock, err := p.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer lock.Release()
	var acquired bool
	if err = lock.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, "lazada-orders:"+channelID).Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		return fmt.Errorf("Lazada order poll is already running")
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = lock.Exec(releaseCtx, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, "lazada-orders:"+channelID)
	}()
	var shopID string
	err = p.Pool.QueryRow(ctx, `SELECT c.shop_id::text FROM lazada_connections l JOIN channels c ON c.id=l.channel_id
		WHERE c.id=$1::uuid AND c.code='lazada' AND c.status='connected' AND l.status='connected'
		AND (NOT $3 OR EXISTS (SELECT 1 FROM lazada_order_receipts r WHERE r.channel_id=c.id AND r.external_order_id=$2))`, channelID, orderID, requireReceipt).Scan(&shopID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotConnected
	}
	if err != nil {
		return err
	}
	token, err := p.Repo.AccessToken(ctx, channelID, p.Client)
	if err != nil {
		return err
	}
	return p.processOrder(ctx, channelID, shopID, token, orderHeader{ID: remoteID(orderID)})
}
func (p *OrderPoller) PollChannel(ctx context.Context, channelID string) (processed int, err error) {
	if p == nil || p.Pool == nil || p.Inbound == nil {
		return 0, ErrNotConnected
	}
	// Runs after rollback/commit, advisory unlock and pool release. Manual
	// polling and the background loop share the same reconnect recovery.
	defer func() {
		if err == nil && p.AfterPoll != nil {
			p.AfterPoll(ctx, channelID)
		}
		if err != nil {
			code := "POLL_FAILED"
			var apiErr *APIError
			if errors.As(err, &apiErr) {
				code = apiErr.Code
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = p.Pool.Exec(ctx, `UPDATE lazada_order_poll_checkpoints SET last_error_code=$2 WHERE channel_id=$1::uuid`, channelID, code)
		}
	}()
	lock, err := p.Pool.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer lock.Release()
	var acquired bool
	if err = lock.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, "lazada-orders:"+channelID).Scan(&acquired); err != nil {
		return 0, err
	}
	if !acquired {
		return 0, fmt.Errorf("Lazada order poll is already running")
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = lock.Exec(releaseCtx, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, "lazada-orders:"+channelID)
	}()
	var shopID string
	err = p.Pool.QueryRow(ctx, `SELECT c.shop_id::text FROM channels c JOIN lazada_connections l ON l.channel_id=c.id WHERE c.id=$1::uuid AND c.code='lazada' AND c.status='connected' AND l.status='connected' AND l.country='vn'`, channelID).Scan(&shopID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotConnected
	}
	if err != nil {
		return 0, err
	}
	token, err := p.Repo.AccessToken(ctx, channelID, p.Client)
	if err != nil {
		return 0, err
	}
	end := time.Now().UTC().Add(-time.Minute)
	var cursor time.Time
	err = p.Pool.QueryRow(ctx, `INSERT INTO lazada_order_poll_checkpoints(channel_id,cursor_at) VALUES($1::uuid,$2)
		ON CONFLICT(channel_id) DO UPDATE SET channel_id=excluded.channel_id RETURNING cursor_at`, channelID, end.Add(-15*time.Minute)).Scan(&cursor)
	if err != nil {
		return 0, err
	}
	start := cursor.Add(-5 * time.Minute)
	if minimum := end.Add(-30 * 24 * time.Hour); start.Before(minimum) {
		start = minimum
	}
	checkpoint := end
	sortDirection := "DESC"
	// Cover an overnight quota ban before catching up bounded historical windows.
	if recent := end.Add(-48 * time.Hour); start.Before(recent) {
		processed, err = p.pollOrderWindow(ctx, channelID, shopID, token, recent, end, "DESC")
		if err != nil {
			return processed, err
		}
		end = start.Add(6 * time.Hour)
		if end.Before(recent) {
			checkpoint = end
		} else {
			// Both windows now touch. Keeping the checkpoint at recent would
			// re-fetch the same 48 hours forever due to the five-minute overlap.
			end = recent
		}
		sortDirection = "ASC"
	}
	count, err := p.pollOrderWindow(ctx, channelID, shopID, token, start, end, sortDirection)
	processed += count
	if err != nil {
		return processed, err
	}
	// Some unpaid holds expire without a new order-list timestamp. Re-read a
	// bounded batch through the same idempotent cancellation path. Never infer
	// cancellation or restore inventory based on elapsed time alone.
	rows, err := p.Pool.Query(ctx, `SELECT external_order_id FROM lazada_order_receipts
 WHERE channel_id=$1::uuid AND native_status='unpaid' AND ingestion_status='processed'
 AND core_order_id IS NOT NULL AND last_remote_updated_at<clock_timestamp()-interval '30 minutes'
 AND last_seen_at<clock_timestamp()-interval '10 minutes' ORDER BY last_seen_at LIMIT 5`, channelID)
	if err != nil {
		return processed, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return processed, err
	}
	for _, id := range ids {
		if err = p.processOrder(ctx, channelID, shopID, token, orderHeader{ID: remoteID(id)}); err != nil {
			return processed, err
		}
		processed++
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return processed, err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `UPDATE lazada_order_poll_checkpoints SET cursor_at=$2,last_success_at=clock_timestamp(),last_error_code=NULL WHERE channel_id=$1::uuid`, channelID, checkpoint); err != nil {
		return processed, err
	}
	if _, err = tx.Exec(ctx, `UPDATE lazada_connections SET capabilities=jsonb_set(capabilities,'{orders_read}','true'::jsonb),updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND status='connected'`, channelID); err != nil {
		return processed, err
	}
	return processed, tx.Commit(ctx)
}

func (p *OrderPoller) pollOrderWindow(ctx context.Context, channelID, shopID, token string, start, end time.Time, sortDirection string) (processed int, err error) {
	seenOrders := make(map[string]bool)
	for offset := 0; offset <= 5000; offset += 100 {
		var page ordersPage
		err = p.Client.Get(ctx, "/orders/get", token, url.Values{"update_after": {start.Format(time.RFC3339)}, "update_before": {end.Format(time.RFC3339)}, "sort_by": {"updated_at"}, "sort_direction": {sortDirection}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}}, &page)
		if err != nil {
			return processed, err
		}
		if page.Data == nil || page.Data.Orders == nil {
			return processed, fmt.Errorf("Lazada order page response is incomplete")
		}
		if page.Data.Total < 0 || page.Data.Total > 5100 || len(page.Data.Orders) == 0 && offset < page.Data.Total {
			return processed, fmt.Errorf("Lazada order pagination is incomplete")
		}
		for _, header := range page.Data.Orders {
			if header.ID == "" || seenOrders[string(header.ID)] {
				return processed, fmt.Errorf("Lazada order identity missing or repeated during pagination")
			}
			seenOrders[string(header.ID)] = true
			if err = p.processOrder(ctx, channelID, shopID, token, header); err != nil {
				return processed, err
			}
			processed++
		}
		if len(page.Data.Orders) < 100 {
			if page.Data.Total != len(seenOrders) {
				return processed, fmt.Errorf("Lazada order pagination ended early")
			}
			break
		}
		if offset == 5000 {
			return processed, fmt.Errorf("Lazada order pagination exceeded safe offset range")
		}
	}
	return processed, nil
}

func (p *OrderPoller) processOrder(ctx context.Context, channelID, shopID, token string, header orderHeader) error {
	orderID := string(header.ID)
	// Explicit receipt reloads have no header timestamp and must always read back.
	if header.UpdatedAt != "" {
		updated, err := parseRemoteTime(header.UpdatedAt)
		if err != nil {
			return err
		}
		var unchanged bool
		if err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lazada_order_receipts r WHERE channel_id=$1::uuid AND external_order_id=$2
			AND last_remote_updated_at >= $3 AND ingestion_status IN ('processed','quarantined','needs_attention')
			AND (core_order_id IS NULL OR EXISTS(SELECT 1 FROM order_external_snapshots x WHERE x.order_id=r.core_order_id AND x.external_created_at IS NOT NULL)))`, channelID, orderID, updated).Scan(&unchanged); err != nil {
			return err
		}
		if unchanged {
			return nil
		}
	}
	var latest struct {
		Data orderHeader `json:"data"`
	}
	if err := p.Client.Get(ctx, "/order/get", token, url.Values{"order_id": {orderID}}, &latest); err != nil {
		return err
	}
	if latest.Data.ID != header.ID {
		return fmt.Errorf("Lazada order read-back identity mismatch")
	}
	var details struct {
		Data []orderItem `json:"data"`
	}
	if err := p.Client.Get(ctx, "/order/items/get", token, url.Values{"order_id": {orderID}}, &details); err != nil {
		return err
	}
	updated, err := parseRemoteTime(latest.Data.UpdatedAt)
	if err != nil {
		return err
	}
	status, reason := classifyItems(orderID, details.Data)
	if reason == "" {
		currency := strings.ToUpper(strings.TrimSpace(latest.Data.Currency))
		if currency == "" {
			currency = strings.ToUpper(strings.TrimSpace(header.Currency))
		}
		for _, item := range details.Data {
			itemCurrency := strings.ToUpper(strings.TrimSpace(item.Currency))
			if itemCurrency == "" {
				continue
			}
			if currency != "" && currency != itemCurrency {
				reason = "ORDER_CURRENCY_UNVERIFIED"
				break
			}
			currency = itemCurrency
		}
		if currency != "VND" {
			reason = "ORDER_CURRENCY_UNVERIFIED"
		}
		latest.Data.Currency = currency
	}
	current, err := p.saveReceipt(ctx, channelID, orderID, updated, status, reason, details.Data)
	if err != nil {
		return err
	}
	if !current {
		return nil
	}
	if reason != "" {
		return nil
	}
	var existing string
	err = p.Pool.QueryRow(ctx, `SELECT id::text FROM orders WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_id=$3`, shopID, channelID, orderID).Scan(&existing)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if status == "canceled" && existing == "" {
		return p.setReceipt(ctx, channelID, orderID, "needs_attention", "CANCELLED_BEFORE_IMPORT", "")
	}
	if existing == "" {
		create := makeOrderEvent(shopID, channelID, latest.Data, updated, details.Data, orders.InboundCreated, "")
		result, receiveErr := p.receive(ctx, create)
		if receiveErr != nil {
			return receiveErr
		}
		if err = p.setReceipt(ctx, channelID, orderID, result.Status, result.Reason, result.OrderID); err != nil {
			return err
		}
		if result.Status != orders.InboundProcessed {
			return nil
		}
		existing = result.OrderID
	}
	if status == "canceled" {
		event := makeOrderEvent(shopID, channelID, latest.Data, updated, details.Data, orders.InboundCancelled, "")
		result, err := p.receive(ctx, event)
		if err != nil {
			return err
		}
		return p.setReceipt(ctx, channelID, orderID, result.Status, result.Reason, result.OrderID)
	}
	stage := lifecycleForStatus(status)
	event := makeOrderEvent(shopID, channelID, latest.Data, updated, details.Data, orders.InboundUpdated, stage)
	result, err := p.receive(ctx, event)
	if err != nil {
		return err
	}
	return p.setReceipt(ctx, channelID, orderID, result.Status, result.Reason, result.OrderID)
}

func parseRemoteTime(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("Lazada order timestamp is invalid")
}
func classifyItems(orderID string, items []orderItem) (string, string) {
	if len(items) == 0 {
		return "", "ORDER_ITEMS_MISSING"
	}
	seen := map[string]bool{}
	status := ""
	for _, item := range items {
		if item.ID == "" || item.SKUID == "" || item.SellerSKU == "" || string(item.OrderID) != orderID || seen[string(item.ID)] {
			return "", "ORDER_ITEM_IDENTITY_INVALID"
		}
		seen[string(item.ID)] = true
		if bool(item.FBL) || item.BizGroup == "70020" || item.BizGroup == "70000" {
			return "", "PLATFORM_MANAGED_INVENTORY"
		}
		value := strings.ToLower(strings.TrimSpace(item.Status))
		if status != "" && status != value {
			return "mixed", "MIXED_ITEM_STATUSES"
		}
		status = value
	}
	switch status {
	case "unpaid", "pending", "repacked", "topack", "toship", "packed", "ready_to_ship", "shipped", "shipping", "delivered", "canceled":
		return status, ""
	}
	return status, "UNSUPPORTED_ITEM_STATUS"
}
func lifecycleForStatus(status string) string {
	switch status {
	case "packed", "ready_to_ship":
		return "packed"
	case "shipped", "shipping":
		return "shipped"
	case "delivered":
		return "delivered"
	}
	return ""
}
func makeOrderEvent(shopID, channelID string, header orderHeader, updated time.Time, items []orderItem, eventType, stage string) orders.CanonicalOrderEvent {
	status, _ := classifyItems(string(header.ID), items)
	items = append([]orderItem(nil), items...)
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	address := strings.TrimSpace(header.AddressShipping.Address)
	if address == "" {
		address = joinRemoteText(", ", header.AddressShipping.Address1, header.AddressShipping.Address2, header.AddressShipping.Address3, header.AddressShipping.Address4, header.AddressShipping.Address5)
	}
	customerEmail := header.CustomerEmail
	if customerEmail == "" {
		customerEmail = header.Email
	}
	recipientName := header.RecipientInfo.Name
	if recipientName == "" {
		recipientName = header.AddressShipping.Name
	}
	if recipientName == "" {
		recipientName = joinRemoteText(" ", header.AddressShipping.FirstName, header.AddressShipping.LastName)
	}
	recipientPhone := header.RecipientInfo.Phone
	if recipientPhone == "" {
		recipientPhone = header.AddressShipping.Phone
	}
	if recipientPhone == "" {
		recipientPhone = header.AddressShipping.Phone2
	}
	deliveryMethod := header.ShippingType
	if deliveryMethod == "" {
		deliveryMethod = header.DeliveryInfo
	}
	event := orders.CanonicalOrderEvent{ShopID: shopID, ChannelID: channelID, ExternalOrderID: string(header.ID), EventType: eventType, ExternalStatus: status, Source: "polling", EventTimestamp: updated, Currency: header.Currency, ExternalOrderNumber: string(header.OrderNumber), ExternalUpdatedAt: &updated, ExternalRevision: updated.Format(time.RFC3339Nano), LifecycleTarget: stage,
		CustomerName: limitText(joinRemoteText(" ", header.CustomerFirstName, header.CustomerLastName), 200), CustomerPhone: limitText(header.CustomerPhone, 64), CustomerEmail: limitText(customerEmail, 200),
		RecipientName: limitText(recipientName, 200), RecipientPhone: limitText(recipientPhone, 64), DeliveryAddress: limitText(address, 500), DeliveryNote: limitText(header.BuyerNote, 500), DeliveryMethod: limitText(deliveryMethod, 100)}
	if created, err := parseRemoteTime(header.CreatedAt); err == nil {
		event.ExternalCreatedAt = &created
	}
	if eventType == orders.InboundCancelled {
		event.Reason = "Lazada item status canceled"
	}
	for _, item := range items {
		event.Lines = append(event.Lines, orders.CanonicalOrderLine{ExternalLineID: string(item.ID), ExternalProductID: string(item.ProductID), ExternalListingID: item.SellerSKU, ExternalVariantID: string(item.SKUID), SKU: item.SellerSKU, ProductName: item.Name, Quantity: 1})
	}
	encoded, _ := json.Marshal(struct {
		Type           string
		Order          string
		Updated        string
		Created        *time.Time
		Items          []orderItem
		Customer       string
		Phone          string
		Email          string
		Recipient      string
		RecipientPhone string
		Address        string
		Note           string
		Method         string
	}{eventType, string(header.ID), event.ExternalRevision, event.ExternalCreatedAt, items, event.CustomerName, event.CustomerPhone, event.CustomerEmail, event.RecipientName, event.RecipientPhone, event.DeliveryAddress, event.DeliveryNote, event.DeliveryMethod})
	digest := sha256.Sum256(encoded)
	event.EventID = "lzd." + hex.EncodeToString(digest[:16])
	return event
}

func joinRemoteText(separator string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, separator)
}

func limitText(value string, maxBytes int) string {
	value = strings.TrimSpace(value)
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return strings.TrimSpace(value)
}

type canonicalAdapter struct{}

func (canonicalAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	var event orders.CanonicalOrderEvent
	if len(raw) == 0 || len(raw) > 256<<10 || json.Unmarshal(raw, &event) != nil || orders.ValidateCanonicalOrderEvent(event) != nil {
		return orders.CanonicalOrderEvent{}, orders.ErrValidation
	}
	return event, nil
}
func (p *OrderPoller) receive(ctx context.Context, event orders.CanonicalOrderEvent) (orders.InboundResult, error) {
	raw, err := json.Marshal(event)
	if err != nil {
		return orders.InboundResult{}, err
	}
	result, err := p.Inbound.Receive(ctx, canonicalAdapter{}, raw)
	// A malformed remote order needs review without stopping unrelated orders behind it.
	if errors.Is(err, orders.ErrValidation) {
		return orders.InboundResult{Status: orders.InboundQuarantined, Reason: "ORDER_DATA_INVALID"}, nil
	}
	return result, err
}
func (p *OrderPoller) saveReceipt(ctx context.Context, channelID, orderID string, updated time.Time, status, reason string, items []orderItem) (bool, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(context.Background())
	var accepted string
	err = tx.QueryRow(ctx, `INSERT INTO lazada_order_receipts(channel_id,external_order_id,native_status,ingestion_status,safe_error_code,last_remote_updated_at)
		VALUES($1::uuid,$2,$3,'received',NULLIF($4,''),$5)
		ON CONFLICT(channel_id,external_order_id) DO UPDATE SET native_status=excluded.native_status,last_seen_at=clock_timestamp(),last_remote_updated_at=excluded.last_remote_updated_at,attempt_count=lazada_order_receipts.attempt_count+1
		WHERE lazada_order_receipts.last_remote_updated_at IS NULL OR excluded.last_remote_updated_at>=lazada_order_receipts.last_remote_updated_at
		RETURNING external_order_id`, channelID, orderID, status, reason, updated).Scan(&accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, item := range items {
		command, execErr := tx.Exec(ctx, `INSERT INTO lazada_order_item_snapshots(channel_id,external_order_id,external_order_item_id,sku_id,seller_sku,native_status,package_id,tracking_number)
			VALUES($1::uuid,$2,$3,$4,$5,$6,NULLIF($7,''),NULLIF($8,'')) ON CONFLICT(channel_id,external_order_item_id) DO UPDATE SET native_status=excluded.native_status,
			package_id=CASE WHEN lower(excluded.native_status) IN ('repacked','canceled') THEN NULL ELSE COALESCE(excluded.package_id,lazada_order_item_snapshots.package_id) END,
			tracking_number=CASE WHEN lower(excluded.native_status) IN ('repacked','canceled') THEN NULL ELSE COALESCE(excluded.tracking_number,lazada_order_item_snapshots.tracking_number) END,
			observed_at=clock_timestamp()
			WHERE lazada_order_item_snapshots.external_order_id=excluded.external_order_id AND lazada_order_item_snapshots.sku_id=excluded.sku_id AND lazada_order_item_snapshots.seller_sku=excluded.seller_sku`, channelID, orderID, string(item.ID), string(item.SKUID), item.SellerSKU, item.Status, item.PackageID, item.TrackingNumber)
		err = execErr
		if err != nil {
			return false, err
		}
		if command.RowsAffected() != 1 {
			return false, fmt.Errorf("Lazada order item identity changed")
		}
	}
	if reason != "" {
		_, err = tx.Exec(ctx, `UPDATE lazada_order_receipts SET ingestion_status='needs_attention',safe_error_code=$3 WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, orderID, reason)
		if err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
func (p *OrderPoller) setReceipt(ctx context.Context, channelID, orderID, status, code, coreOrderID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE lazada_order_receipts SET ingestion_status=$3,safe_error_code=NULLIF($4,''),core_order_id=COALESCE(NULLIF($5,'')::uuid,core_order_id),last_seen_at=clock_timestamp() WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, orderID, status, code, coreOrderID)
	return err
}

func (r *Repository) Orders(ctx context.Context, channelID string) ([]map[string]any, error) {
	rows, err := r.pool.Query(ctx, `SELECT r.external_order_id,COALESCE(r.core_order_id::text,''),r.native_status,r.ingestion_status,COALESCE(r.safe_error_code,''),r.last_seen_at,
		COALESCE(o.status,''),COALESCE(o.fulfillment_status,''),
		COALESCE((SELECT jsonb_agg(jsonb_build_object('order_item_id',i.external_order_item_id,'sku_id',i.sku_id,'seller_sku',i.seller_sku,'native_status',i.native_status,'package_id',COALESCE(i.package_id,''),'tracking_number',COALESCE(i.tracking_number,'')) ORDER BY i.external_order_item_id)
		FROM lazada_order_item_snapshots i WHERE i.channel_id=r.channel_id AND i.external_order_id=r.external_order_id),'[]'::jsonb)
		FROM lazada_order_receipts r LEFT JOIN orders o ON o.id=r.core_order_id
		WHERE r.channel_id=$1::uuid ORDER BY r.last_seen_at DESC LIMIT 100`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var external, core, native, state, code, coreStatus, fulfillment string
		var seen time.Time
		var items []byte
		if err = rows.Scan(&external, &core, &native, &state, &code, &seen, &coreStatus, &fulfillment, &items); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"external_order_id": external, "core_order_id": core, "core_status": coreStatus, "core_fulfillment_status": fulfillment, "native_status": native, "ingestion_status": state, "safe_error_code": code, "last_seen_at": seen, "items": json.RawMessage(items)})
	}
	return result, rows.Err()
}

var _ interface {
	PollChannel(context.Context, string) (int, error)
} = (*OrderPoller)(nil)
