package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type fulfillmentResult struct {
	Result struct {
		Success bool `json:"success"`
		Data    struct {
			PackOrders []struct {
				OrderID remoteID `json:"order_id"`
				Items   []struct {
					ID             remoteID `json:"order_item_id"`
					Code           string   `json:"item_err_code"`
					PackageID      string   `json:"package_id"`
					TrackingNumber string   `json:"tracking_number"`
				} `json:"order_item_list"`
			} `json:"pack_order_list"`
			Packages []struct {
				PackageID string `json:"package_id"`
				Code      string `json:"item_err_code"`
			} `json:"packages"`
		} `json:"data"`
	} `json:"result"`
}

type shipmentProviders struct {
	Result struct {
		Success bool `json:"success"`
		Data    struct {
			PlatformDefault remoteID `json:"platform_default"`
			Providers       []struct {
				Code remoteID `json:"shipment_provider_code"`
				ID   remoteID `json:"shipment_provider_id"`
				Name string   `json:"name"`
			} `json:"shipment_providers"`
		} `json:"data"`
	} `json:"result"`
}

type fulfillmentItem struct {
	ID             string `json:"order_item_id"`
	Status         string `json:"native_status"`
	PackageID      string `json:"package_id"`
	TrackingNumber string `json:"tracking_number"`
}

type providerOption struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type fulfillmentView struct {
	WriteEnabled    bool              `json:"write_enabled"`
	SellerDelivery  bool              `json:"seller_delivery"`
	Items           []fulfillmentItem `json:"items"`
	PlatformDefault bool              `json:"platform_default"`
	Providers       []providerOption  `json:"providers"`
	PackAttempt     string            `json:"pack_attempt"`
	ReadyAttempt    string            `json:"ready_attempt"`
	DeliveryAttempt string            `json:"delivery_attempt"`
}

func numericRemoteID(value string) bool {
	if value == "" || len(value) > 32 {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func (h Handler) Fulfillment(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	view, code := h.fulfillmentView(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "orderId"))
	if code != "" {
		h.fail(w, http.StatusConflict, code)
		return
	}
	h.write(w, view)
}

func (h Handler) FulfillOrder(w http.ResponseWriter, req *http.Request) {
	if !h.Config.Enabled || !h.Config.WriteEnabled || !h.Config.OrderWriteEnabled {
		h.fail(w, http.StatusForbidden, "ORDER_WRITE_DISABLED")
		return
	}
	action := chi.URLParam(req, "action")
	if action != "pack" && action != "ready_to_ship" && action != "confirm_delivery" {
		h.fail(w, http.StatusBadRequest, "INVALID_ACTION")
		return
	}
	var input struct {
		ProviderCode      string `json:"provider_code"`
		DeliveryConfirmed bool   `json:"delivery_confirmed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024)).Decode(&input); err != nil {
		h.fail(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	if len(input.ProviderCode) > 64 {
		h.fail(w, http.StatusBadRequest, "INVALID_PROVIDER")
		return
	}
	if action == "confirm_delivery" && !input.DeliveryConfirmed {
		h.fail(w, http.StatusBadRequest, "DELIVERY_CONFIRMATION_REQUIRED")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 45*time.Second)
	defer cancel()
	code := h.fulfillOrder(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "orderId"), action, input.ProviderCode)
	if code != "" {
		h.fail(w, http.StatusConflict, code)
		return
	}
	h.write(w, map[string]string{"status": "submitted_to_lazada"})
}

func (h Handler) linkedOrder(ctx context.Context, channelID, orderID string) (string, error) {
	if !numericRemoteID(orderID) {
		return "", ErrNotConnected
	}
	var shopID string
	err := h.OrderPoller.Pool.QueryRow(ctx, `SELECT c.shop_id::text FROM lazada_order_receipts r
		JOIN lazada_connections l ON l.channel_id=r.channel_id JOIN channels c ON c.id=l.channel_id
		JOIN orders o ON o.id=r.core_order_id
		WHERE r.channel_id=$1::uuid AND r.external_order_id=$2 AND c.code='lazada' AND c.status='connected'
		AND l.status='connected' AND l.country='vn' AND o.channel_id=r.channel_id AND o.external_id=r.external_order_id
		AND o.status <> 'cancelled' AND r.ingestion_status='processed'
 AND NOT EXISTS(SELECT 1 FROM order_items oi JOIN channel_listings cl ON cl.channel_id=o.channel_id AND cl.variant_id=oi.variant_id JOIN product_variants v ON v.id=oi.variant_id
 WHERE oi.order_id=o.id
 AND (cl.external_sku<>v.sku OR EXISTS(SELECT 1 FROM onboarding_catalog_identities i WHERE i.listing_id=cl.id))
 AND (NOT listing_identity_verified(cl.id) OR NOT onboarding_variant_write_allowed(cl.channel_id,cl.variant_id) OR NOT cl.listed))`, channelID, orderID).Scan(&shopID)
	return shopID, err
}

func (h Handler) remoteFulfillmentItems(ctx context.Context, channelID, orderID string) ([]orderItem, string) {
	if h.OrderPoller == nil || h.OrderPoller.Pool == nil || h.Client == nil || h.Repo == nil {
		return nil, "ORDER_IMPORT_UNAVAILABLE"
	}
	if _, err := h.linkedOrder(ctx, channelID, orderID); err != nil {
		return nil, "ORDER_NOT_LINKED"
	}
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		return nil, "TOKEN_UNAVAILABLE"
	}
	var response struct {
		Data []orderItem `json:"data"`
	}
	if err = h.Client.Get(ctx, "/order/items/get", token, url.Values{"order_id": {orderID}}, &response); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			return nil, "REMOTE_READ_FAILED_" + apiErr.Code
		}
		return nil, "REMOTE_READ_FAILED"
	}
	_, reason := classifyItems(orderID, response.Data)
	if reason != "" && reason != "MIXED_ITEM_STATUSES" {
		return nil, reason
	}
	rows, err := h.OrderPoller.Pool.Query(ctx, `SELECT external_order_item_id,sku_id,seller_sku,native_status,COALESCE(package_id,''),COALESCE(tracking_number,'')
		FROM lazada_order_item_snapshots WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, orderID)
	if err != nil {
		return nil, "SNAPSHOT_UNAVAILABLE"
	}
	defer rows.Close()
	known := map[string]orderItem{}
	for rows.Next() {
		var item orderItem
		if rows.Scan(&item.ID, &item.SKUID, &item.SellerSKU, &item.Status, &item.PackageID, &item.TrackingNumber) != nil {
			return nil, "SNAPSHOT_UNAVAILABLE"
		}
		known[string(item.ID)] = item
	}
	if rows.Err() != nil || len(known) != len(response.Data) {
		return nil, "ITEM_SET_CHANGED"
	}
	for index := range response.Data {
		item := &response.Data[index]
		old, exists := known[string(item.ID)]
		if !exists || old.SKUID != item.SKUID || old.SellerSKU != item.SellerSKU {
			return nil, "ITEM_SET_CHANGED"
		}
		if item.PackageID == "" && strings.EqualFold(item.Status, "packed") {
			item.PackageID = old.PackageID
		}
		if item.TrackingNumber == "" {
			item.TrackingNumber = old.TrackingNumber
		}
		if bool(item.Digital) {
			return nil, "UNSUPPORTED_FULFILLMENT_TYPE"
		}
		if item.SOF != response.Data[0].SOF {
			return nil, "MIXED_FULFILLMENT_TYPES"
		}
	}
	return response.Data, ""
}

func (h Handler) providerOptions(ctx context.Context, token, orderID string, items []orderItem) (shipmentProviders, string) {
	orderNumber, err := strconv.ParseInt(orderID, 10, 64)
	if err != nil {
		return shipmentProviders{}, "INVALID_ORDER_ID"
	}
	itemNumbers := make([]int64, 0, len(items))
	for _, item := range items {
		id, err := strconv.ParseInt(string(item.ID), 10, 64)
		if err != nil {
			return shipmentProviders{}, "INVALID_ITEM_ID"
		}
		itemNumbers = append(itemNumbers, id)
	}
	payload, _ := json.Marshal(map[string]any{"orders": []any{map[string]any{"order_id": orderNumber, "order_item_ids": itemNumbers}}, "shipping_allocate_type": "TFS"})
	var response shipmentProviders
	if err = h.Client.Get(ctx, "/order/shipment/providers/get", token, url.Values{"getShipmentProvidersReq": {string(payload)}}, &response); err != nil || !response.Result.Success {
		return shipmentProviders{}, "PROVIDERS_UNAVAILABLE"
	}
	return response, ""
}

func (h Handler) fulfillmentView(ctx context.Context, channelID, orderID string) (fulfillmentView, string) {
	items, code := h.remoteFulfillmentItems(ctx, channelID, orderID)
	if code != "" {
		return fulfillmentView{}, code
	}
	view := fulfillmentView{WriteEnabled: h.Config.Enabled && h.Config.WriteEnabled && h.Config.OrderWriteEnabled, Items: make([]fulfillmentItem, 0, len(items)), Providers: []providerOption{}}
	view.SellerDelivery = bool(items[0].SOF)
	for _, item := range items {
		view.Items = append(view.Items, fulfillmentItem{string(item.ID), item.Status, item.PackageID, item.TrackingNumber})
	}
	rows, err := h.OrderPoller.Pool.Query(ctx, `SELECT action,state FROM lazada_order_fulfillment_attempts WHERE channel_id=$1::uuid AND external_order_id=$2`, channelID, orderID)
	if err != nil {
		return fulfillmentView{}, "ATTEMPT_UNAVAILABLE"
	}
	for rows.Next() {
		var action, state string
		if rows.Scan(&action, &state) != nil {
			rows.Close()
			return fulfillmentView{}, "ATTEMPT_UNAVAILABLE"
		}
		if action == "pack" {
			view.PackAttempt = state
		} else if action == "ready_to_ship" {
			view.ReadyAttempt = state
		} else if action == "confirm_delivery" {
			view.DeliveryAttempt = state
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return fulfillmentView{}, "ATTEMPT_UNAVAILABLE"
	}
	packable := len(items) > 0
	for _, item := range items {
		if !strings.EqualFold(item.Status, "pending") && !strings.EqualFold(item.Status, "repacked") {
			packable = false
			break
		}
	}
	if view.WriteEnabled && (view.PackAttempt == "" || view.PackAttempt == "needs_reconciliation") && packable {
		token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
		if err != nil {
			return fulfillmentView{}, "TOKEN_UNAVAILABLE"
		}
		providers, reason := h.providerOptions(ctx, token, orderID, items)
		if reason != "" {
			return fulfillmentView{}, reason
		}
		view.PlatformDefault = providers.Result.Data.PlatformDefault == "1"
		for _, provider := range providers.Result.Data.Providers {
			code := string(provider.Code)
			if code == "" {
				code = string(provider.ID)
			}
			if code != "" {
				view.Providers = append(view.Providers, providerOption{code, provider.Name})
			}
		}
	}
	return view, ""
}

func (h Handler) fulfillOrder(ctx context.Context, channelID, orderID, action, providerCode string) string {
	if action != "pack" && action != "ready_to_ship" && action != "confirm_delivery" {
		return "INVALID_ACTION"
	}
	if h.OrderPoller == nil || h.OrderPoller.Pool == nil || !numericRemoteID(orderID) {
		return "ORDER_IMPORT_UNAVAILABLE"
	}
	lock, err := h.OrderPoller.Pool.Acquire(ctx)
	if err != nil {
		return "LOCK_UNAVAILABLE"
	}
	defer lock.Release()
	var acquired bool
	if lock.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, "lazada-fulfill:"+channelID+":"+orderID).Scan(&acquired) != nil || !acquired {
		return "ORDER_BUSY"
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = lock.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, "lazada-fulfill:"+channelID+":"+orderID)
	}()
	items, code := h.remoteFulfillmentItems(ctx, channelID, orderID)
	if code != "" {
		return code
	}
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		return "TOKEN_UNAVAILABLE"
	}
	var path, param string
	var payload []byte
	if action == "pack" {
		itemIDs := make([]int64, 0, len(items))
		for _, item := range items {
			if !strings.EqualFold(item.Status, "pending") && !strings.EqualFold(item.Status, "repacked") {
				return "ITEM_NOT_PACKABLE"
			}
			id, err := strconv.ParseInt(string(item.ID), 10, 64)
			if err != nil {
				return "INVALID_ITEM_ID"
			}
			itemIDs = append(itemIDs, id)
		}
		providers, reason := h.providerOptions(ctx, token, orderID, items)
		if reason != "" {
			return reason
		}
		orderNumber, err := strconv.ParseInt(orderID, 10, 64)
		if err != nil {
			return "INVALID_ORDER_ID"
		}
		body := map[string]any{"pack_order_list": []any{map[string]any{"order_id": orderNumber, "order_item_list": itemIDs}}, "delivery_type": "dropship", "shipping_allocate_type": "TFS"}
		if providers.Result.Data.PlatformDefault != "1" {
			matched := false
			for _, provider := range providers.Result.Data.Providers {
				if providerCode != "" && (providerCode == string(provider.Code) || providerCode == string(provider.ID)) {
					matched = true
					if provider.ID != "" {
						body["shipment_provider_id"] = string(provider.ID)
					} else {
						body["shipment_provider_code"] = string(provider.Code)
					}
					break
				}
			}
			if !matched {
				return "PROVIDER_SELECTION_REQUIRED"
			}
		}
		payload, _ = json.Marshal(body)
		path = "/order/fulfill/pack"
		param = "packReq"
	} else {
		if action == "confirm_delivery" {
			if reason := validateDBSDelivery(items); reason != "" {
				return reason
			}
		}
		packages := map[string]bool{}
		for _, item := range items {
			if action == "ready_to_ship" && !strings.EqualFold(item.Status, "packed") {
				return "ITEM_NOT_READY_TO_SHIP"
			}
			if item.PackageID == "" {
				return "PACKAGE_ID_MISSING"
			}
			packages[item.PackageID] = true
		}
		if len(packages) > 20 {
			return "TOO_MANY_PACKAGES"
		}
		list := make([]map[string]string, 0, len(packages))
		for id := range packages {
			list = append(list, map[string]string{"package_id": id})
		}
		payload, _ = json.Marshal(map[string]any{"packages": list})
		path = "/order/package/rts"
		param = "readyToShipReq"
		if action == "confirm_delivery" {
			path = "/order/package/sof/delivered"
			param = "dbsDeliveryReq"
		}
	}
	// DBS confirmation has no idempotency key: never resend an uncertain or partial delivery.
	command, err := h.OrderPoller.Pool.Exec(ctx, `INSERT INTO lazada_order_fulfillment_attempts(channel_id,external_order_id,action,state)
		VALUES($1::uuid,$2,$3,'submitting') ON CONFLICT(channel_id,external_order_id,action) DO UPDATE SET state='submitting',updated_at=clock_timestamp()
		WHERE lazada_order_fulfillment_attempts.state='needs_reconciliation'
		AND lazada_order_fulfillment_attempts.action <> 'confirm_delivery'`, channelID, orderID, action)
	if err != nil {
		return "ATTEMPT_UNAVAILABLE"
	}
	if command.RowsAffected() != 1 {
		return "ATTEMPT_ALREADY_EXISTS"
	}
	var response fulfillmentResult
	// Pack/RTS retries require a fresh read that still satisfies the action's precondition.
	err = h.Client.call(ctx, h.Client.apiBase, http.MethodPost, path, token, url.Values{param: {string(payload)}}, &response)
	if err != nil {
		h.markFulfillmentAttempt(channelID, orderID, action, "needs_reconciliation")
		return "REMOTE_RESULT_UNKNOWN"
	}
	if !response.Result.Success {
		h.markFulfillmentAttempt(channelID, orderID, action, "needs_reconciliation")
		return "REMOTE_REJECTED"
	}
	if action == "pack" {
		if reason := validatePackResult(response, orderID, items); reason != "" {
			h.markFulfillmentAttempt(channelID, orderID, action, "needs_reconciliation")
			return reason
		}
		for _, result := range response.Result.Data.PackOrders[0].Items {
			_, err = h.OrderPoller.Pool.Exec(ctx, `UPDATE lazada_order_item_snapshots SET package_id=$4,tracking_number=NULLIF($5,'')
				WHERE channel_id=$1::uuid AND external_order_id=$2 AND external_order_item_id=$3`, channelID, orderID, string(result.ID), result.PackageID, result.TrackingNumber)
			if err != nil {
				h.markFulfillmentAttempt(channelID, orderID, action, "needs_reconciliation")
				return "PACK_SAVE_FAILED"
			}
		}
	} else {
		prefix := "RTS"
		if action == "confirm_delivery" {
			prefix = "DBS_DELIVERY"
		}
		if reason := validatePackageResult(response, items, prefix); reason != "" {
			h.markFulfillmentAttempt(channelID, orderID, action, "needs_reconciliation")
			return reason
		}
	}
	if !h.markFulfillmentAttempt(channelID, orderID, action, "succeeded") {
		return "ATTEMPT_SAVE_FAILED"
	}
	_, _ = h.OrderPoller.Pool.Exec(ctx, `UPDATE lazada_connections SET capabilities=jsonb_set(capabilities,'{fulfillment_write}','true'::jsonb),updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channelID)
	shopID, err := h.linkedOrder(ctx, channelID, orderID)
	if err == nil {
		_ = h.OrderPoller.processOrder(ctx, channelID, shopID, token, orderHeader{ID: remoteID(orderID)})
	}
	return ""
}

func validatePackResult(response fulfillmentResult, orderID string, items []orderItem) string {
	if len(response.Result.Data.PackOrders) != 1 || string(response.Result.Data.PackOrders[0].OrderID) != orderID || len(response.Result.Data.PackOrders[0].Items) != len(items) {
		return "PACK_RESULT_INCOMPLETE"
	}
	known := map[string]bool{}
	for _, item := range items {
		known[string(item.ID)] = true
	}
	for _, result := range response.Result.Data.PackOrders[0].Items {
		id := string(result.ID)
		if result.Code != "0" || result.PackageID == "" {
			return "PACK_ITEM_FAILED"
		}
		if !known[id] {
			return "PACK_RESULT_INCOMPLETE"
		}
		delete(known, id)
	}
	if len(known) != 0 {
		return "PACK_RESULT_INCOMPLETE"
	}
	return ""
}

func validateDBSDelivery(items []orderItem) string {
	if len(items) == 0 {
		return "ORDER_ITEMS_MISSING"
	}
	for _, item := range items {
		if !bool(item.SOF) || bool(item.Digital) || bool(item.FBL) {
			return "NOT_DBS_ORDER"
		}
		switch strings.ToLower(strings.TrimSpace(item.Status)) {
		case "ready_to_ship", "shipped", "shipping":
		default:
			return "ITEM_NOT_DELIVERABLE"
		}
	}
	return ""
}

func validatePackageResult(response fulfillmentResult, items []orderItem, prefix string) string {
	packages := map[string]bool{}
	for _, item := range items {
		packages[item.PackageID] = true
	}
	if len(response.Result.Data.Packages) != len(packages) {
		return prefix + "_RESULT_INCOMPLETE"
	}
	for _, result := range response.Result.Data.Packages {
		if result.Code != "0" {
			return prefix + "_PACKAGE_FAILED"
		}
		if !packages[result.PackageID] {
			return prefix + "_RESULT_INCOMPLETE"
		}
		delete(packages, result.PackageID)
	}
	return ""
}

func (h Handler) markFulfillmentAttempt(channelID, orderID, action, state string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := h.OrderPoller.Pool.Exec(ctx, `UPDATE lazada_order_fulfillment_attempts SET state=$4,updated_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND external_order_id=$2 AND action=$3`, channelID, orderID, action, state)
	return err == nil
}
