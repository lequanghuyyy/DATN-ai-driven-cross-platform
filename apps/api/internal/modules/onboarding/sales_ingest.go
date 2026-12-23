package onboarding

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"strconv"
	"time"
)

// SalesCollection is signed by a configured trusted server-side evidence
// producer, never by a browser. Digests bind complete order pagination and an
// inventory readback to the same scope/window; no inference from non-test.
type SalesCollection struct {
	ActorID             string          `json:"actor_id"`
	ShopID              string          `json:"shop_id"`
	ChannelID           string          `json:"channel_id"`
	AccountKey          string          `json:"account_key"`
	Environment         string          `json:"environment"`
	Generation          int64           `json:"generation"`
	MappingKey          string          `json:"mapping_key"`
	From                time.Time       `json:"covered_from"`
	To                  time.Time       `json:"covered_to"`
	Available           *int64          `json:"observed_available"`
	OrdersComplete      bool            `json:"orders_complete"`
	SourceSeparated     bool            `json:"source_separated"`
	OrderReadDigest     string          `json:"order_read_digest"`
	InventoryReadDigest string          `json:"inventory_read_digest"`
	Orders              []OrderEvidence `json:"orders"`
}
type SalesCollectionReceipt struct {
	Digest     string         `json:"evidence_digest"`
	RecordedAt time.Time      `json:"recorded_at"`
	Orders     []OrderReceipt `json:"orders"`
}

func (s *SalesFeedService) IngestSigned(ctx context.Context, actor string, raw []byte, signature string, key []byte) (SalesCollectionReceipt, error) {
	out := SalesCollectionReceipt{Orders: []OrderReceipt{}}
	if len(key) < 32 || len(raw) == 0 || len(raw) > 1048576 {
		return out, ErrSessionInvalid
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(raw)
	sig, e := hex.DecodeString(signature)
	if e != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return out, ErrSessionForbidden
	}
	var in SalesCollection
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&in); e != nil {
		return out, ErrSessionInvalid
	}
	var tail any
	if dec.Decode(&tail) != io.EOF {
		return out, ErrSessionInvalid
	}
	if in.ActorID != actor || !validActorShop(actor, in.ShopID) || !sessionUUID.MatchString(in.ChannelID) || !sessionUUID.MatchString(in.MappingKey) || !sessionDigest.MatchString(in.OrderReadDigest) || !sessionDigest.MatchString(in.InventoryReadDigest) || !in.To.After(in.From) || in.To.Sub(in.From) > 2*time.Hour || in.Available == nil || *in.Available < 0 || len(in.Orders) > 50 {
		return out, ErrSessionInvalid
	}
	sum := sha256.Sum256(raw)
	out.Digest = hex.EncodeToString(sum[:])
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, in.ShopID, true); e != nil {
		return out, e
	}
	// Serialize identical signed submissions and preserve the first durable
	// receipt. Permission is checked before replay, including revoked actors.
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "sales-collection:"+out.Digest); e != nil {
		return out, e
	}
	var prior []byte
	e = tx.QueryRow(ctx, `SELECT receipt FROM sales_collection_receipts WHERE evidence_digest=$1`, out.Digest).Scan(&prior)
	if e == nil {
		if e = json.Unmarshal(prior, &out); e != nil {
			return out, e
		}
		return out, tx.Commit(ctx)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&out.RecordedAt); e != nil {
		return out, e
	}
	if in.To.After(out.RecordedAt) || out.RecordedAt.Sub(in.To) > 2*time.Hour {
		return out, ErrSessionInvalid
	}
	var mappingChannel, account, env string
	var generation int64
	e = tx.QueryRow(ctx, `SELECT channel_id::text,account_key,environment,generation FROM sales_mapping_versions WHERE id=$1::uuid AND shop_id=$2::uuid`, in.MappingKey, in.ShopID).Scan(&mappingChannel, &account, &env, &generation)
	if e != nil || mappingChannel != in.ChannelID || account != in.AccountKey || env != in.Environment || generation != in.Generation {
		return out, ErrConnectionChanged
	}
	// The same proof is safe to retry; window union and inbox delivery keys are
	// stable. Only one transaction records both order origins and read evidence.
	separated := in.SourceSeparated
	complete := in.OrdersComplete
	intake := NewOrderIntake(s.pool)
	for i, o := range in.Orders {
		if !o.LinesComplete || len(o.Lines) == 0 || o.ExpectedLineCount != len(o.Lines) {
			complete = false
		}
		if o.SalesOrigin == "" {
			o.SalesOrigin = "unknown"
		}
		if o.SalesOrigin == "unknown" {
			separated = false
		}
		d := OrderDelivery{ShopID: in.ShopID, ChannelID: in.ChannelID, AccountKey: in.AccountKey, Environment: in.Environment, Generation: in.Generation, Source: "polling", DeliveryKey: "sales:" + out.Digest + ":" + strconv.Itoa(i), Order: o}
		d, e = normalizeOrder(d)
		if e != nil {
			return out, e
		}
		receipt, err := intake.receiveTx(ctx, tx, d)
		if err != nil {
			return out, err
		}
		out.Orders = append(out.Orders, receipt)
	}
	quota := "available"
	if *in.Available == 0 {
		quota = "exhausted"
	}
	w := SalesWindow{MappingKey: in.MappingKey, From: in.From, To: in.To, Quota: quota, OrdersComplete: complete, Separated: separated}
	if e = s.recordWindowTx(ctx, tx, actor, in.ShopID, w, out.Digest); e != nil {
		return out, e
	}
	body, e := json.Marshal(out)
	if e != nil {
		return out, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO sales_collection_receipts(evidence_digest,actor_id,shop_id,channel_id,mapping_key,order_read_digest,inventory_read_digest,receipt) VALUES($1,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8::jsonb)`, out.Digest, actor, in.ShopID, in.ChannelID, in.MappingKey, in.OrderReadDigest, in.InventoryReadDigest, body)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
