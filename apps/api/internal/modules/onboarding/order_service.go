package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type OrderIntake struct {
	pool           *pgxpool.Pool
	historicalOnly bool
}

func NewOrderIntake(pool *pgxpool.Pool) *OrderIntake { return &OrderIntake{pool: pool} }

// Historical identities remain fenced after the optional onboarding UI/worker is
// disabled. Other live orders retain the legacy path when that flag is off.
func NewHistoricalOrderIntake(pool *pgxpool.Pool) *OrderIntake {
	return &OrderIntake{pool: pool, historicalOnly: true}
}

// Credential epochs never enter AccountKey. A channel is permanently bound to a
// verified remote account/environment at first use; seller replacement needs a
// new channel rather than silently rebinding orders already in Core.
func orderSource(ctx context.Context, tx pgx.Tx, shop, channel string) (connectionSnapshot, string, error) {
	if _, e := tx.Exec(ctx, `LOCK TABLE shops IN SHARE MODE`); e != nil {
		return connectionSnapshot{}, "", e
	}
	var tenant bool
	if e := tx.QueryRow(ctx, `SELECT count(*)=1 AND count(*) FILTER(WHERE id=$1::uuid)=1 FROM shops`, shop).Scan(&tenant); e != nil {
		return connectionSnapshot{}, "", e
	}
	if !tenant {
		return connectionSnapshot{}, "", ErrSingleShop
	}
	c, e := captureOrderIngressConnection(ctx, tx, shop, channel)
	if e != nil {
		return c, "", e
	}
	return c, c.Identity, nil
}
func orderAccount(ctx context.Context, tx pgx.Tx, d OrderDelivery) (string, error) {
	c, key, e := orderSource(ctx, tx, d.ShopID, d.ChannelID)
	if e != nil {
		return "", e
	}
	if c.Generation != d.Generation || c.Environment != d.Environment || key != d.AccountKey {
		return "", ErrOrderIdentity
	}
	var boundKey, boundEnvironment string
	err := tx.QueryRow(ctx, `SELECT account_key,environment FROM external_order_accounts WHERE channel_id=$1::uuid`, d.ChannelID).Scan(&boundKey, &boundEnvironment)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err == nil && (boundKey != key || boundEnvironment != d.Environment) {
		return "", ErrOrderIdentity
	}
	_, e = tx.Exec(ctx, `INSERT INTO external_order_accounts(shop_id,channel_id,platform,environment,account_key) VALUES($1::uuid,$2::uuid,$3,$4,$5) ON CONFLICT(shop_id,channel_id,environment) DO NOTHING`, d.ShopID, d.ChannelID, c.Platform, d.Environment, key)
	if e != nil {
		return "", e
	}
	var id, stored, platform string
	e = tx.QueryRow(ctx, `SELECT id::text,account_key,platform FROM external_order_accounts WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND environment=$3 FOR UPDATE`, d.ShopID, d.ChannelID, d.Environment).Scan(&id, &stored, &platform)
	if e != nil {
		return "", e
	}
	if stored != key || platform != c.Platform {
		return "", ErrOrderIdentity
	}
	return id, nil
}
func lockOrder(ctx context.Context, tx pgx.Tx, d OrderDelivery) error {
	return dbgen.New(tx).LockExternalOrderIdentity(ctx, dbgen.LockExternalOrderIdentityParams{ShopID: d.ShopID, ChannelID: d.ChannelID, ExternalOrderID: d.Order.ExternalOrderID})
}
func (s *OrderIntake) Receive(ctx context.Context, d OrderDelivery) (OrderReceipt, error) {
	d, e := normalizeOrder(d)
	if e != nil {
		return OrderReceipt{}, e
	}
	if s == nil || s.pool == nil {
		return OrderReceipt{}, ErrSessionUnavailable
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return OrderReceipt{}, e
	}
	defer rollbackSession(tx)
	r, e := s.receiveTx(ctx, tx, d)
	if e != nil {
		return r, e
	}
	return r, tx.Commit(ctx)
}

type scopedLine struct {
	line                OrderLineEvidence
	key, state, variant string
}

func classifyOrder(ctx context.Context, tx pgx.Tx, d OrderDelivery) ([]scopedLine, string, string, error) {
	lines := make([]scopedLine, 0, len(d.Order.Lines))
	old, newCount, unknown := 0, 0, 0
	unverifiedCatalog := false
	seen := map[string]bool{}
	for i, l := range d.Order.Lines {
		v := scopedLine{line: l, key: l.ID, state: "UNKNOWN"}
		if v.key == "" || seen[v.key] {
			v.key = fmt.Sprintf("unknown:%d:%s", i, sessionHash(l)[:16])
			unknown++
		} else if l.SourceMetadata["catalog_link_state"] == "UNVERIFIED" {
			// A SellerSku match cannot prove a missing historical catalog link.
			// Keep the native item identity and all lines, but do not infer a Core
			// variant or classify this observation as live/ready for takeover.
			seen[v.key] = true
			v.key = "native:" + l.ID
			unknown++
			unverifiedCatalog = true
		} else {
			seen[v.key] = true
			v.key = "native:" + l.ID
			var count int
			e := tx.QueryRow(ctx, `SELECT count(*),COALESCE(min(l.variant_id::text),'') FROM channel_listings l
 WHERE l.channel_id=$1::uuid AND l.listed AND l.allocation_state IN ('participating','leaving')
 AND ($2<>'' OR $3<>'') AND ($2='' OR l.external_sku=$2) AND ($3='' OR l.external_variant_id=$3)`, d.ChannelID, l.ListingID, l.VariantID).Scan(&count, &v.variant)
			if e != nil {
				return nil, "", "", e
			}
			if count == 1 {
				v.state = "OLD"
				old++
			} else if l.ListingID != "" || l.VariantID != "" {
				v.state = "NEW"
				v.variant = ""
				newCount++
			} else {
				unknown++
			}
		}
		lines = append(lines, v)
	}
	if unverifiedCatalog {
		return lines, "RECONCILE", "CATALOG_LINK_UNVERIFIED", nil
	}
	if !d.Order.LinesComplete || len(lines) == 0 || unknown > 0 {
		return lines, "RECONCILE", "LINES_UNVERIFIED", nil
	}
	if old > 0 && newCount > 0 {
		return lines, "RECONCILE", "MIXED_SCOPE_ORDER", nil
	}
	if newCount > 0 {
		return lines, "STAGED", "UNADOPTED_SCOPE", nil
	}
	return lines, "LIVE", "", nil
}

func (s *OrderIntake) receiveTx(ctx context.Context, tx pgx.Tx, d OrderDelivery) (OrderReceipt, error) {
	r := OrderReceipt{}
	if e := lockOrder(ctx, tx, d); e != nil {
		return r, e
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return r, e
	}
	// The account row serializes inbox commits and capture low/high watermarks.
	_, e = tx.Exec(ctx, `INSERT INTO external_order_registry(account_id,external_order_id) VALUES($1::uuid,$2) ON CONFLICT(account_id,external_order_id) DO NOTHING`, account, d.Order.ExternalOrderID)
	if e != nil {
		return r, e
	}
	var latestID string
	e = tx.QueryRow(ctx, `SELECT id::text,COALESCE(core_order_id::text,''),COALESCE(latest_observation_id::text,'') FROM external_order_registry WHERE account_id=$1::uuid AND external_order_id=$2 FOR UPDATE`, account, d.Order.ExternalOrderID).Scan(&r.RegistryID, &r.CoreOrderID, &latestID)
	if e != nil {
		return r, e
	}
	// Existing Core identity is resolved under the SAME inbound advisory lock.
	var core string
	e = tx.QueryRow(ctx, `SELECT id::text FROM orders WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_id=$3`, d.ShopID, d.ChannelID, d.Order.ExternalOrderID).Scan(&core)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return r, e
	}
	coreReason := ""
	if core != "" {
		coreReason, e = coreAccountReason(ctx, tx, account, core, d)
		if e != nil {
			return r, e
		}
		if coreReason != "" {
			_, e = tx.Exec(ctx, `INSERT INTO external_order_core_link_reviews(registry_id,prior_core_order_id,reason) VALUES($1::uuid,$2::uuid,$3) ON CONFLICT DO NOTHING`, r.RegistryID, core, coreReason)
			if e != nil {
				return r, e
			}
			if _, e = tx.Exec(ctx, `UPDATE external_order_registry SET core_order_id=NULL WHERE id=$1::uuid`, r.RegistryID); e != nil {
				return r, e
			}
			r.CoreOrderID = ""
		} else {
			if r.CoreOrderID != "" && r.CoreOrderID != core {
				return r, ErrOrderIdentity
			}
			if _, e = tx.Exec(ctx, `UPDATE external_order_registry SET core_order_id=$2::uuid WHERE id=$1::uuid`, r.RegistryID, core); e != nil {
				return r, e
			}
			r.CoreOrderID = core
		}
	}
	lines, disposition, reason, e := classifyOrder(ctx, tx, d)
	if e != nil {
		return r, e
	}
	if coreReason != "" {
		disposition, reason = "RECONCILE", coreReason
	}
	content := orderPayload(d.Order)
	fp := sessionHash(d.Order)
	_, e = tx.Exec(ctx, `INSERT INTO external_order_observations(registry_id,fingerprint,external_revision,source_at,connection_generation,complete,payload)
 VALUES($1::uuid,$2,$3,$4,$5,$6,$7) ON CONFLICT(registry_id,fingerprint) DO NOTHING`, r.RegistryID, fp, d.Order.Revision, d.Order.SourceAt, d.Generation, d.Order.LinesComplete, content)
	if e != nil {
		return r, e
	}
	e = tx.QueryRow(ctx, `SELECT id::text FROM external_order_observations WHERE registry_id=$1::uuid AND fingerprint=$2`, r.RegistryID, fp).Scan(&r.ObservationID)
	if e != nil {
		return r, e
	}
	for _, l := range lines {
		payload, _ := json.Marshal(l.line)
		_, e = tx.Exec(ctx, `INSERT INTO external_order_history_lines(observation_id,line_key,external_line_id,external_revision,fingerprint,source_at,scope_state,mapped_variant_id,payload)
 VALUES($1::uuid,$2,NULLIF($3,''),$4,$5,$6,$7,NULLIF($8,'')::uuid,$9) ON CONFLICT(observation_id,line_key) DO NOTHING`, r.ObservationID, l.key, l.line.ID, l.line.Revision, sessionHash(l.line), d.Order.SourceAt, l.state, l.variant, payload)
		if e != nil {
			return r, e
		}
	}
	_, e = tx.Exec(ctx, `INSERT INTO external_order_deliveries(account_id,registry_id,observation_id,source,delivery_key,fingerprint,connection_generation) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7) ON CONFLICT(account_id,source,delivery_key) DO NOTHING`, account, r.RegistryID, r.ObservationID, d.Source, d.DeliveryKey, fp, d.Generation)
	if e != nil {
		return r, e
	}
	var previousFP, previousObservation string
	e = tx.QueryRow(ctx, `SELECT id::text,sequence,fingerprint,observation_id::text FROM external_order_deliveries WHERE account_id=$1::uuid AND source=$2 AND delivery_key=$3`, account, d.Source, d.DeliveryKey).Scan(&r.DeliveryID, &r.Sequence, &previousFP, &previousObservation)
	if e != nil {
		return r, e
	}
	keepNativeDetail := false
	if previousFP != fp || previousObservation != r.ObservationID {
		disposition, reason = "RECONCILE", "DELIVERY_CONFLICT"
	} else if latestID != "" && latestID != r.ObservationID {
		var raw []byte
		if e = tx.QueryRow(ctx, `SELECT payload FROM external_order_observations WHERE id=$1::uuid`, latestID).Scan(&raw); e != nil {
			return r, e
		}
		var latest OrderEvidence
		if e = json.Unmarshal(raw, &latest); e != nil {
			return r, e
		}
		order := compareOrder(d.Order, latest)
		if order == 0 && r.CoreOrderID != "" {
			if orderEvidenceRefines(d.Order, latest) {
				order = 1
			} else if orderEvidenceRefines(latest, d.Order) {
				keepNativeDetail = true
				r.Duplicate = true
			}
		}
		if order < 0 {
			r.Stale = true
			disposition, reason = "STAGED", "STALE_OBSERVATION"
		} else if order == 0 && !keepNativeDetail {
			disposition, reason = "RECONCILE", "AMBIGUOUS_REVISION"
		} else if lineRevisionConflict(d.Order, latest) {
			disposition, reason = "RECONCILE", "LINE_REVISION_CONFLICT"
		}
	} else if latestID == r.ObservationID {
		r.Duplicate = true
	}
	if reason == "DELIVERY_CONFLICT" || reason == "AMBIGUOUS_REVISION" || reason == "LINE_REVISION_CONFLICT" {
		_, e = tx.Exec(ctx, `INSERT INTO external_order_intake_conflicts(registry_id,observation_id,reason) VALUES($1::uuid,$2::uuid,$3) ON CONFLICT DO NOTHING`, r.RegistryID, r.ObservationID, reason)
		if e != nil {
			return r, e
		}
		_, e = tx.Exec(ctx, `UPDATE external_order_registry SET disposition='RECONCILE',safe_reason=$2 WHERE id=$1::uuid`, r.RegistryID, reason)
	} else if !r.Stale && !keepNativeDetail {
		// Unresolved conflicts are never cleared by replaying a convenient delivery.
		var conflict bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM external_order_intake_conflicts WHERE registry_id=$1::uuid)`, r.RegistryID).Scan(&conflict); e != nil {
			return r, e
		}
		if conflict {
			disposition, reason = "RECONCILE", "UNRESOLVED_CONFLICT"
		}
		_, e = tx.Exec(ctx, `UPDATE external_order_registry SET latest_observation_id=$2::uuid,disposition=$3,safe_reason=NULLIF($4,'') WHERE id=$1::uuid`, r.RegistryID, r.ObservationID, disposition, reason)
	}
	if e != nil {
		return r, e
	}
	if keepNativeDetail {
		// Retaining a richer observation never resolves a previously recorded
		// contradiction. A convenient lean replay must preserve that fence too.
		var conflict bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM external_order_intake_conflicts WHERE registry_id=$1::uuid)`, r.RegistryID).Scan(&conflict); e != nil {
			return r, e
		}
		if conflict {
			disposition, reason = "RECONCILE", "UNRESOLVED_CONFLICT"
		}
	}
	// Ownership remains the primary blocker even when this replay is also old.
	if coreReason != "" {
		_, e = tx.Exec(ctx, `UPDATE external_order_registry SET disposition='RECONCILE',safe_reason=$2 WHERE id=$1::uuid`, r.RegistryID, coreReason)
		if e != nil {
			return r, e
		}
		disposition, reason = "RECONCILE", coreReason
	}
	r.Disposition, r.Reason = disposition, reason
	return r, nil
}

// Evidence returns only normalized source fields for an explicitly authorized
// shop; no raw receipt, buyer data or credentials are exposed.
func (s *OrderIntake) Evidence(ctx context.Context, actor, shop, registry string) (OrderReceipt, OrderEvidence, error) {
	var r OrderReceipt
	var o OrderEvidence
	if !validActorShop(actor, shop) || !sessionUUID.MatchString(registry) {
		return r, o, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return r, o, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, shop, false); e != nil {
		return r, o, e
	}
	v, e := dbgen.New(tx).GetExternalOrderEvidence(ctx, dbgen.GetExternalOrderEvidenceParams{RegistryID: sessionPGID(registry), ShopID: sessionPGID(shop)})
	if errors.Is(e, pgx.ErrNoRows) {
		return r, o, ErrSessionNotFound
	}
	if e != nil {
		return r, o, e
	}
	r = OrderReceipt{RegistryID: v.RegistryID, CoreOrderID: v.CoreOrderID, Disposition: v.Disposition, Reason: v.SafeReason}
	if len(v.Payload) > 0 {
		e = json.Unmarshal(v.Payload, &o)
	}
	if e != nil {
		return r, o, e
	}
	return r, o, tx.Commit(ctx)
}

func normalizedSource(source string) string {
	if source == "polling" {
		return source
	}
	if source == "queue" {
		return source
	}
	return "webhook"
}
func safeDeliveryKey(key string) string {
	if sessionKey.MatchString(key) {
		return key
	}
	return "event:" + sessionHash(key)
}
func unknownStatus(status string) bool {
	return strings.TrimSpace(status) == "" || strings.EqualFold(status, "unknown")
}
