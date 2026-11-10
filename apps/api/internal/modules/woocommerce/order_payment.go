package woocommerce

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
)

var (
	ErrWooPaymentNotEligible  = errors.New("WooCommerce order is not eligible for manual payment confirmation")
	ErrWooPaymentBusy         = errors.New("WooCommerce order is being updated")
	ErrWooPaymentReplay       = errors.New("WooCommerce payment confirmation key conflicts with a previous request")
	ErrWooPaymentInvalid      = errors.New("invalid WooCommerce payment confirmation")
	ErrWooPaymentUnauthorized = errors.New("authenticated staff actor required")
	ErrWooPaymentReadback     = errors.New("WooCommerce payment confirmation did not pass read-back verification")
)

type WooOrderPaymentConfirmRequest struct {
	TransactionReference string `json:"transaction_reference"`
	Note                 string `json:"note,omitempty"`
}

type WooOrderPaymentConfirmation struct {
	OrderID              string    `json:"order_id"`
	WooCommerceStatus    string    `json:"woocommerce_status"`
	TransactionReference string    `json:"transaction_reference"`
	ConfirmedAt          time.Time `json:"confirmed_at"`
}

func (r WooOrderPaymentConfirmRequest) normalized() (WooOrderPaymentConfirmRequest, error) {
	r.TransactionReference = strings.TrimSpace(r.TransactionReference)
	r.Note = strings.TrimSpace(r.Note)
	if utf8.RuneCountInString(r.TransactionReference) < 1 || utf8.RuneCountInString(r.TransactionReference) > 128 ||
		utf8.RuneCountInString(r.Note) > 500 || hasControlRune(r.TransactionReference) || hasControlRune(r.Note) {
		return r, ErrWooPaymentInvalid
	}
	return r, nil
}

func hasControlRune(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func wooPaymentFingerprint(orderID, actorID, key string, input WooOrderPaymentConfirmRequest) string {
	encoded, _ := json.Marshal(struct {
		OrderID, ActorID, Key, TransactionReference, Note string
	}{orderID, actorID, key, input.TransactionReference, input.Note})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func (w *WooOrderLifecycleWorker) ConfirmPayment(ctx context.Context, orderID, key string, input WooOrderPaymentConfirmRequest) (WooOrderPaymentConfirmation, error) {
	if w == nil || w.Pool == nil || w.Client == nil || w.Client.origin == nil || !w.Config.Enabled || !w.Config.OrderWriteEnabled {
		return WooOrderPaymentConfirmation{}, ErrUnavailable
	}
	if !isUUID(orderID) || !validWooPaymentKey(key) {
		return WooOrderPaymentConfirmation{}, ErrWooPaymentInvalid
	}
	input, err := input.normalized()
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || !isUUID(principal.ID) {
		return WooOrderPaymentConfirmation{}, ErrWooPaymentUnauthorized
	}
	orderID, actorID := strings.ToLower(orderID), strings.ToLower(principal.ID)
	fingerprint := wooPaymentFingerprint(orderID, actorID, key, input)

	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	defer conn.Release()
	lockName := "order-lifecycle:" + orderID
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,202611))`, lockName).Scan(&locked); err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	if !locked {
		return WooOrderPaymentConfirmation{}, ErrWooPaymentBusy
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var unlocked bool
		_ = conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1,202611))`, lockName).Scan(&unlocked)
	}()

	if prior, exists, priorErr := w.existingWooPaymentConfirmation(ctx, orderID, key, fingerprint); priorErr != nil {
		return WooOrderPaymentConfirmation{}, priorErr
	} else if exists {
		return prior, nil
	}

	var externalID, coreStatus, channelStatus, connectionStatus, storeOrigin string
	err = w.Pool.QueryRow(ctx, `SELECT COALESCE(o.external_id,''),o.status,c.status,wc.connection_status,wc.store_origin
		FROM orders o JOIN channels c ON c.id=o.channel_id AND c.shop_id=o.shop_id
		JOIN woocommerce_connections wc ON wc.channel_id=c.id AND wc.shop_id=c.shop_id
		WHERE o.id=$1::uuid AND o.channel_code='woocommerce' AND c.code='woocommerce'`, orderID).
		Scan(&externalID, &coreStatus, &channelStatus, &connectionStatus, &storeOrigin)
	if errors.Is(err, pgx.ErrNoRows) {
		return WooOrderPaymentConfirmation{}, pgx.ErrNoRows
	}
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	if coreStatus == "cancelled" || channelStatus != "connected" || connectionStatus != "connected" ||
		storeOrigin != w.Client.origin.String() || !wooIDPattern.MatchString(externalID) {
		return WooOrderPaymentConfirmation{}, ErrWooPaymentNotEligible
	}
	remoteID, _ := strconv.ParseInt(externalID, 10, 64)
	remote, err := w.Client.GetOrder(ctx, remoteID)
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	if wooExternalAmount(remote.Total) == nil ||
		!strings.EqualFold(strings.TrimSpace(remote.Currency), "VND") {
		return WooOrderPaymentConfirmation{}, ErrWooPaymentNotEligible
	}

	if (remote.Status == "processing" || remote.Status == "completed") && !remote.DatePaidGMT.IsZero() && remote.TransactionID == input.TransactionReference &&
		wooOrderMetaValue(remote, "octoflow_payment_operation_id") == fingerprint {
		// Recover an upstream success if the local audit write failed after WooCommerce replied.
		if remote.Status != "processing" {
			if _, err = w.Client.UpdateOrderPaymentStatus(ctx, remoteID); err != nil {
				return WooOrderPaymentConfirmation{}, err
			}
		}
	} else {
		if (remote.Status != "pending" && remote.Status != "on-hold" && remote.Status != "processing" && remote.Status != "failed") || !remote.DatePaidGMT.IsZero() {
			return WooOrderPaymentConfirmation{}, ErrWooPaymentNotEligible
		}
		if _, err = w.Client.UpdateOrderPayment(ctx, remoteID, input.TransactionReference, []WooOrderMetaDataUpdate{{
			Key: "octoflow_payment_operation_id", Value: fingerprint,
		}}); err != nil {
			return WooOrderPaymentConfirmation{}, err
		}
	}

	verified, err := w.Client.GetOrder(ctx, remoteID)
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	if verified.Status != "processing" || verified.DatePaidGMT.IsZero() || verified.TransactionID != input.TransactionReference ||
		wooOrderMetaValue(verified, "octoflow_payment_operation_id") != fingerprint {
		return WooOrderPaymentConfirmation{}, ErrWooPaymentReadback
	}

	confirmedAt := time.Now().UTC()
	tx, err := w.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `INSERT INTO woocommerce_order_payment_confirmations
		(order_id,request_key,request_fingerprint,transaction_reference,note,actor_user_id,confirmed_at)
		VALUES($1::uuid,$2,$3,$4,$5,$6::uuid,$7)`, orderID, key, fingerprint, input.TransactionReference, input.Note, actorID, confirmedAt)
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO order_payment_observations
		(order_id,source,external_status,payment_method,currency,amount_paid,amount_due,transaction_reference,note,observed_at,actor_user_id,evidence_fingerprint)
		VALUES($1::uuid,'manual','paid',$2,$3,$4::numeric,0,$5,$6,$7,$8::uuid,$9)
		ON CONFLICT(order_id,evidence_fingerprint) DO NOTHING`, orderID, wooOrderPaymentMethod(verified), strings.ToUpper(strings.TrimSpace(verified.Currency)),
		strings.TrimSpace(verified.Total), input.TransactionReference, input.Note, confirmedAt, actorID, fingerprint)
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE woocommerce_order_lifecycle_jobs SET observed_status='processing',safe_error_code=NULL,
		verified_at=$2,updated_at=clock_timestamp()
		WHERE order_id=$1::uuid AND state='verified' AND safe_error_code='PAYMENT_NOT_CONFIRMED'`, orderID, confirmedAt)
	if err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WooOrderPaymentConfirmation{}, err
	}
	return WooOrderPaymentConfirmation{OrderID: orderID, WooCommerceStatus: verified.Status,
		TransactionReference: input.TransactionReference, ConfirmedAt: confirmedAt}, nil
}

func validWooPaymentKey(key string) bool {
	if len(key) == 0 || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("._:-", r)) {
			return false
		}
	}
	return true
}

func (w *WooOrderLifecycleWorker) existingWooPaymentConfirmation(ctx context.Context, orderID, key, fingerprint string) (WooOrderPaymentConfirmation, bool, error) {
	var result WooOrderPaymentConfirmation
	var savedOrderID, savedFingerprint string
	err := w.Pool.QueryRow(ctx, `SELECT order_id::text,request_fingerprint,transaction_reference,confirmed_at
		FROM woocommerce_order_payment_confirmations WHERE request_key=$1`, key).
		Scan(&savedOrderID, &savedFingerprint, &result.TransactionReference, &result.ConfirmedAt)
	if err == nil {
		if savedOrderID != orderID || strings.TrimSpace(savedFingerprint) != fingerprint {
			return WooOrderPaymentConfirmation{}, false, ErrWooPaymentReplay
		}
		result.OrderID, result.WooCommerceStatus = orderID, "processing"
		return result, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return WooOrderPaymentConfirmation{}, false, err
	}
	err = w.Pool.QueryRow(ctx, `SELECT request_fingerprint,transaction_reference,confirmed_at
		FROM woocommerce_order_payment_confirmations WHERE order_id=$1::uuid`, orderID).
		Scan(&savedFingerprint, &result.TransactionReference, &result.ConfirmedAt)
	if err == nil {
		if strings.TrimSpace(savedFingerprint) != fingerprint {
			return WooOrderPaymentConfirmation{}, false, ErrWooPaymentNotEligible
		}
		result.OrderID, result.WooCommerceStatus = orderID, "processing"
		return result, true, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return WooOrderPaymentConfirmation{}, false, nil
	}
	return WooOrderPaymentConfirmation{}, false, err
}
