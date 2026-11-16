package lazada

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

func validPushSignature(key, secret string, body []byte, authorization string) bool {
	if key == "" || secret == "" {
		return false
	}
	signature, err := hex.DecodeString(strings.TrimSpace(authorization))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(key))
	_, _ = mac.Write(body)
	return hmac.Equal(signature, mac.Sum(nil))
}

func (h Handler) ReceivePush(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.OrderPoller == nil || h.OrderPoller.Pool == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if !validPushSignature(h.Config.AppKey, h.Config.AppSecret, body, r.Header.Get("Authorization")) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var message struct {
		SellerID    remoteID `json:"seller_id"`
		MessageType *int     `json:"message_type"`
		Site        string   `json:"site"`
		Data        struct {
			OrderID remoteID `json:"trade_order_id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &message) != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	// Signed verification messages and other subscribed message types require no order import.
	if message.MessageType == nil || *message.MessageType != 0 || message.Site != "lazada_vn" || !numericRemoteID(string(message.SellerID)) || !numericRemoteID(string(message.Data.OrderID)) {
		w.WriteHeader(http.StatusOK)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	_, err = h.OrderPoller.Pool.Exec(ctx, `INSERT INTO lazada_push_orders(seller_id,external_order_id) VALUES($1,$2)
		ON CONFLICT(seller_id,external_order_id) DO UPDATE SET revision=lazada_push_orders.revision+1,next_attempt_at=clock_timestamp()`, string(message.SellerID), string(message.Data.OrderID))
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// RunPushWorker retries durable notifications; a revision prevents an in-flight update from being lost.
func (p *OrderPoller) RunPushWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		p.processPush(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (p *OrderPoller) processPush(ctx context.Context) {
	var seller, order string
	var revision int64
	err := p.Pool.QueryRow(ctx, `UPDATE lazada_push_orders SET lease_until=clock_timestamp()+interval '2 minutes'
		WHERE (seller_id,external_order_id)=(SELECT seller_id,external_order_id FROM lazada_push_orders
		WHERE next_attempt_at<=clock_timestamp() AND (lease_until IS NULL OR lease_until<clock_timestamp())
		ORDER BY next_attempt_at FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING seller_id,external_order_id,revision`).Scan(&seller, &order, &revision)
	if err != nil {
		return
	}
	workCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	rows, err := p.Pool.Query(workCtx, `SELECT l.channel_id::text FROM lazada_connections l JOIN channels c ON c.id=l.channel_id
		WHERE l.seller_id=$1 AND l.country='vn' AND l.status='connected' AND c.code='lazada' AND c.status='connected'`, seller)
	var ids []string
	if err == nil {
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				break
			}
			ids = append(ids, id)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
	}
	if err == nil && len(ids) == 0 {
		err = ErrNotConnected
	}
	if err == nil {
		for _, id := range ids {
			if err = p.readOrder(workCtx, id, order, false); err != nil {
				break
			}
		}
	}
	cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if err == nil {
		result, deleteErr := p.Pool.Exec(cleanup, `DELETE FROM lazada_push_orders WHERE seller_id=$1 AND external_order_id=$2 AND revision=$3`, seller, order, revision)
		if deleteErr == nil && result.RowsAffected() == 0 {
			_, _ = p.Pool.Exec(cleanup, `UPDATE lazada_push_orders SET lease_until=NULL WHERE seller_id=$1 AND external_order_id=$2 AND revision<>$3`, seller, order, revision)
		}
		return
	}
	delay := time.Minute
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.Code == "SellerCallLimit" || apiErr.Code == "ApiCallLimit") {
		delay = 15 * time.Minute
	}
	_, _ = p.Pool.Exec(cleanup, `UPDATE lazada_push_orders SET lease_until=NULL,next_attempt_at=CASE WHEN revision=$3 THEN clock_timestamp()+($4 * interval '1 second') ELSE clock_timestamp() END WHERE seller_id=$1 AND external_order_id=$2`, seller, order, revision, int(delay.Seconds()))
}
