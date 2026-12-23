package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// installScanControl freezes the already operating roster atomically with
// explicit scan enrollment. It performs no native IO or business mutation.
func installScanControlTx(ctx context.Context, tx pgx.Tx, shop, scope string, c connectionSnapshot, accountKey string) error {
	tag, e := tx.Exec(ctx, `INSERT INTO onboarding_channel_controls(channel_id,scope_id,shop_id,environment,connection_generation,identity_hash,account_key)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7) ON CONFLICT(channel_id) DO NOTHING`, c.ChannelID, scope, shop, c.Environment, c.Generation, c.Hash, accountKey)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 1 {
		_, e = tx.Exec(ctx, `INSERT INTO onboarding_legacy_write_grants(listing_id,channel_id,variant_id,external_product_id,external_variant_id,external_sku)
 SELECT id,channel_id,variant_id,COALESCE(external_product_id,''),COALESCE(external_variant_id,''),external_sku FROM channel_listings
 WHERE channel_id=$1::uuid AND listed AND allocation_state IN ('participating','leaving') AND external_verified_at IS NOT NULL
 AND pushed_version>0 AND pushed_at IS NOT NULL`, c.ChannelID)
		if e != nil {
			return e
		}
	}
	tag, e = tx.Exec(ctx, `UPDATE onboarding_channel_controls SET scope_id=$2::uuid,connection_generation=$3,identity_hash=$4
 WHERE channel_id=$1::uuid AND shop_id=$5::uuid AND environment=$6 AND account_key=$7`, c.ChannelID, scope, c.Generation, c.Hash, shop, c.Environment, accountKey)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrOrderIdentity
	}
	return nil
}

// ProtectScan starts its run only after BeginCapture and before remote IO.
// Enrollment normally happened before the create ACK; lease-only 08 sessions
// are protected here before their first common-reader call as well.
func (s *SessionService) ProtectScan(ctx context.Context, l Lease, caps ReaderCapabilities) (string, error) {
	tx, e := s.leaseTx(ctx, l)
	if e != nil {
		return "", e
	}
	defer rollbackSession(tx)
	var accountKey string
	connection, e := captureConnection(ctx, tx, l.ShopID, l.ChannelID)
	if e != nil {
		return "", e
	}
	accountKey, e = stableOrderKey(ctx, tx, connection)
	if e != nil {
		return "", e
	}
	if e = installScanControlTx(ctx, tx, l.ShopID, l.ScopeID, connectionSnapshot{ChannelID: l.ChannelID, Environment: l.Environment, Generation: l.Generation, Hash: l.IdentityHash}, accountKey); e != nil {
		return "", e
	}
	var id string
	if e = tx.QueryRow(ctx, `SELECT COALESCE(current_source_run_id::text,'') FROM onboarding_scopes WHERE id=$1::uuid`, l.ScopeID).Scan(&id); e != nil {
		return "", e
	}
	if id == "" {
		raw, _ := json.Marshal(caps)
		e = tx.QueryRow(ctx, `INSERT INTO onboarding_source_runs(session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities)
  VALUES($1::uuid,$2::uuid,$3,$4,$5,$6) RETURNING id::text`, l.SessionID, l.ScopeID, l.Revision, l.Generation, l.IdentityHash, raw).Scan(&id)
		if e != nil {
			return "", e
		}
		if _, e = tx.Exec(ctx, `UPDATE onboarding_scopes SET current_source_run_id=$2::uuid WHERE id=$1::uuid`, l.ScopeID, id); e != nil {
			return "", e
		}
	}
	if caps.Catalog {
		var raw []byte
		if e = tx.QueryRow(ctx, `SELECT capabilities FROM onboarding_source_runs WHERE id=$1::uuid`, id).Scan(&raw); e != nil {
			return "", e
		}
		var previous ReaderCapabilities
		if json.Unmarshal(raw, &previous) != nil {
			return "", ErrSessionInvalid
		}
		if previous.Catalog && sessionHash(previous) != sessionHash(caps) {
			return "", &ReadFailure{Code: "SOURCE_CAPABILITIES_CHANGED"}
		}
		current, _ := json.Marshal(caps)
		if _, e = tx.Exec(ctx, `UPDATE onboarding_source_runs SET capabilities=$2 WHERE id=$1::uuid`, id, current); e != nil {
			return "", e
		}
	}
	return id, tx.Commit(ctx)
}

func validateVariant(v VariantSnapshot) (VariantSnapshot, error) {
	if !externalOrderID(v.ProductID) || !externalOrderID(v.VariantID) || len(v.SKU) > 128 || len(v.Title) > 1024 || v.Title == "" || len(v.Description) > 16384 || v.Status == "" || len(v.Status) > 64 || len(v.Attributes) > 64 || len(v.ImageURLs) > 8 || v.SourceAt.IsZero() || v.SourceAt.Year() < 2000 || v.SourceAt.After(time.Now().Add(5*time.Minute)) || v.Stock != nil && *v.Stock < 0 || v.Price != nil && !orderAmount(*v.Price) {
		return v, ErrSessionInvalid
	}
	v.SourceAt = v.SourceAt.UTC().Truncate(time.Microsecond)
	if v.Attributes == nil {
		v.Attributes = map[string]string{}
	}
	if v.RawAllowed == nil {
		v.RawAllowed = map[string]json.RawMessage{}
	}
	if v.ImageURLs == nil {
		v.ImageURLs = []string{}
	}
	if v.Images == nil {
		v.Images = []ImageObservation{}
	}
	v.ReasonCodes = []string{}
	if v.SKU == "" {
		v.ReasonCodes = append(v.ReasonCodes, "EXTERNAL_SKU_MISSING")
	}
	if v.Currency != "VND" {
		v.ReasonCodes = append(v.ReasonCodes, "CURRENCY_UNVERIFIED")
	}
	if v.Stock == nil {
		v.ReasonCodes = append(v.ReasonCodes, "STOCK_UNKNOWN")
	}
	v.RequiresReview = len(v.ReasonCodes) > 0
	for k, x := range v.Attributes {
		if len(k) > 64 || len(x) > 256 {
			return v, ErrSessionInvalid
		}
	}
	for _, u := range v.ImageURLs {
		if len(u) > 2048 {
			return v, ErrSessionInvalid
		}
	}
	if len(v.RawAllowed) > 16 {
		return v, ErrSessionInvalid
	}
	for key, raw := range v.RawAllowed {
		if len(raw) > 32768 || !json.Valid(raw) {
			return v, ErrSessionInvalid
		}
		switch key {
		case "id", "product_id", "variant_id", "sku", "title", "name", "description", "status", "currency", "price":
			var value string
			if json.Unmarshal(raw, &value) != nil {
				return v, ErrSessionInvalid
			}
			if key == "product_id" && value != v.ProductID || key == "variant_id" && value != v.VariantID || key == "sku" && value != v.SKU || key == "id" && value != v.ProductID && value != v.VariantID {
				return v, &ReadFailure{Code: "RAW_IDENTITY_MISMATCH"}
			}
		case "stock":
			var value *int64
			if json.Unmarshal(raw, &value) != nil {
				return v, ErrSessionInvalid
			}
		case "attributes":
			var value map[string]string
			if json.Unmarshal(raw, &value) != nil || len(value) > 64 {
				return v, ErrSessionInvalid
			}
		case "source_metadata":
			var value map[string]string
			if json.Unmarshal(raw, &value) != nil || value == nil || len(value) > 64 {
				return v, ErrSessionInvalid
			}
			for k, x := range value {
				if len(k) > 64 || len(x) > 256 {
					return v, ErrSessionInvalid
				}
				switch k {
				case "shop_gid", "vendor", "barcode", "selected_location_gid", "inventory_item_gid", "inventory_tracked":
				default:
					if !sourceLocationMetadataKey.MatchString(k) && !(value["source_platform"] == "woocommerce" && wooMetadataKey(k)) && !(value["source_platform"] == "lazada" && lazadaMetadataKey(k)) && !(value["source_platform"] == "tiki" && tikiMetadataKey(k)) {
						return v, ErrSessionInvalid
					}
				}
			}
		case "attribute_options":
			var value map[string][]string
			if json.Unmarshal(raw, &value) != nil || value == nil || len(value) > 64 {
				return v, ErrSessionInvalid
			}
			for k, options := range value {
				if k == "" || len(k) > 64 || len(options) > 64 {
					return v, ErrSessionInvalid
				}
				for _, x := range options {
					if len(x) > 256 {
						return v, ErrSessionInvalid
					}
				}
			}
		case "images":
			var value []string
			if json.Unmarshal(raw, &value) != nil || len(value) > 8 {
				return v, ErrSessionInvalid
			}
		default:
			if key != "source_inventory" || !validSourceInventory(raw) {
				return v, ErrSessionInvalid
			}
		}
	}
	v = wooReviewReasons(v)
	v = lazadaReviewReasons(v)
	v = tikiReviewReasons(v)
	return v, nil
}

func (s *SessionService) stageSourcePage(ctx context.Context, tx pgx.Tx, l Lease, p ScanPage) error {
	var run string
	if e := tx.QueryRow(ctx, `SELECT COALESCE(c.current_source_run_id::text,'') FROM onboarding_scopes c JOIN onboarding_source_runs r ON r.id=c.current_source_run_id
 WHERE c.id=$1::uuid AND r.session_id=$2::uuid AND r.scope_id=c.id AND r.session_revision=$3 AND r.connection_generation=$4 AND r.identity_hash=$5`, l.ScopeID, l.SessionID, l.Revision, l.Generation, l.IdentityHash).Scan(&run); e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrSessionStale
		}
		return e
	}
	if run != p.SourceRunID {
		return ErrSessionStale
	}
	if p.catalog != nil {
		cp := p.catalog.Page
		if p.catalog.RunID != run || !cp.PaginationVerified || len(cp.Variants) > 100 || p.Count != len(cp.Variants) || len(cp.NextCursor) > 1024 || len(cp.SnapshotToken) > 1024 || cp.More && (cp.NextCursor == "" || cp.NextCursor == cp.InputCursor) {
			return ErrSessionInvalid
		}
		var expected *int64
		var products *int64
		var seen int64
		var token *string
		var complete bool
		e := tx.QueryRow(ctx, `SELECT expected_total,expected_product_total,seen_count,snapshot_token,catalog_complete FROM onboarding_source_runs WHERE id=$1::uuid FOR UPDATE`, run).Scan(&expected, &products, &seen, &token, &complete)
		if e != nil {
			return e
		}
		if complete {
			return ErrSessionStale
		}
		if cp.Total != nil && *cp.Total < 0 || p.catalog.Caps.AuthoritativeCatalogTotal && cp.Total == nil {
			return ErrSessionInvalid
		}
		if expected != nil && (cp.Total == nil || *expected != *cp.Total) {
			return &ReadFailure{Code: "CATALOG_TOTAL_CHANGED"}
		}
		if products != nil && (cp.ProductTotal == nil || *products != *cp.ProductTotal) {
			return &ReadFailure{Code: "CATALOG_PRODUCT_TOTAL_CHANGED"}
		}
		if cp.ProductTotal != nil && *cp.ProductTotal < 0 {
			return ErrSessionInvalid
		}
		if products == nil {
			products = cp.ProductTotal
		}
		if token != nil && (cp.SnapshotToken == "" || *token != cp.SnapshotToken) || p.catalog.Caps.StableCatalogToken && cp.SnapshotToken == "" {
			return &ReadFailure{Code: "CATALOG_TOKEN_CHANGED"}
		}
		if cp.More {
			var repeated bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_catalog_pages WHERE run_id=$1::uuid AND input_cursor_hash=$2)`, run, sessionHash(cp.NextCursor)).Scan(&repeated); e != nil {
				return e
			}
			if repeated {
				return &ReadFailure{Code: "CATALOG_CURSOR_REPEATED"}
			}
		}
		payload, _ := json.Marshal(cp)
		if len(payload) > 4<<20 {
			return ErrSessionInvalid
		}
		for _, v := range cp.Variants {
			v, e = validateVariant(v)
			if e != nil {
				return e
			}
			normalized, _ := json.Marshal(v)
			raw, _ := json.Marshal(v.RawAllowed)
			if v.RawAllowed == nil {
				raw = []byte(`{}`)
			}
			images, _ := json.Marshal(v.Images)
			if v.Images == nil {
				images = []byte(`[]`)
			}
			var duplicate bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_variant_snapshots WHERE run_id=$1::uuid AND external_variant_id=$2)`, run, v.VariantID).Scan(&duplicate); e != nil {
				return e
			}
			if duplicate {
				return &ReadFailure{Code: "CATALOG_DUPLICATE_ID"}
			}
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_variant_snapshots(run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,observed_stock,observed_price,source_at,fingerprint)
    VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, run, v.ProductID, v.VariantID, v.SKU, v.Status, raw, normalized, images, v.Stock, v.Price, v.SourceAt, sessionHash(v))
			if e != nil {
				return e
			}
		}
		for _, family := range cp.Families {
			if !externalOrderID(family.ProductID) || family.ExpectedVariants < 0 || family.ExpectedVariants > 10000 {
				return ErrSessionInvalid
			}
			tag, err := tx.Exec(ctx, `INSERT INTO onboarding_catalog_families(run_id,external_product_id,expected_variants,complete) VALUES($1::uuid,$2,$3,$4)
 ON CONFLICT(run_id,external_product_id) DO UPDATE SET complete=onboarding_catalog_families.complete OR excluded.complete
 WHERE onboarding_catalog_families.expected_variants=excluded.expected_variants`, run, family.ProductID, family.ExpectedVariants, family.Complete)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return &ReadFailure{Code: "CATALOG_FAMILY_CHANGED"}
			}
		}
		if !cp.More {
			var missing bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_variant_snapshots v LEFT JOIN onboarding_catalog_families f ON f.run_id=v.run_id AND f.external_product_id=v.external_product_id
 WHERE v.run_id=$1::uuid AND (f.external_product_id IS NULL OR NOT f.complete)) OR EXISTS(SELECT 1 FROM onboarding_catalog_families f WHERE f.run_id=$1::uuid AND
 (NOT f.complete OR f.expected_variants<>(SELECT count(*) FROM onboarding_variant_snapshots v WHERE v.run_id=f.run_id AND v.external_product_id=f.external_product_id)))`, run).Scan(&missing); e != nil {
				return e
			}
			if missing {
				return &ReadFailure{Code: "CATALOG_VARIANT_PAGE_MISSING"}
			}
			if products != nil {
				var n int64
				if e = tx.QueryRow(ctx, `SELECT count(*) FROM onboarding_catalog_families WHERE run_id=$1::uuid`, run).Scan(&n); e != nil {
					return e
				}
				if n != *products {
					return &ReadFailure{Code: "CATALOG_PRODUCT_PAGE_MISSING"}
				}
			}
		}
		count := seen + int64(len(cp.Variants))
		if count > 100000 {
			return &ReadFailure{Code: "SOURCE_ITEM_LIMIT"}
		}
		if expected == nil {
			expected = cp.Total
		}
		if expected != nil && (count > *expected || !cp.More && count != *expected) {
			return &ReadFailure{Code: "CATALOG_PAGE_MISSING"}
		}
		if token == nil && cp.SnapshotToken != "" {
			token = &cp.SnapshotToken
		}
		_, e = tx.Exec(ctx, `INSERT INTO onboarding_catalog_pages(run_id,input_cursor_hash,output_cursor_hash,item_count,fingerprint) VALUES($1::uuid,$2,$3,$4,$5)`, run, sessionHash(cp.InputCursor), sessionHash(cp.NextCursor), len(cp.Variants), sessionHash(cp))
		if e != nil {
			return sessionDBError(e)
		}
		_, e = tx.Exec(ctx, `UPDATE onboarding_source_runs SET expected_total=$2,seen_count=$3,snapshot_token=$4,catalog_complete=$5,expected_product_total=$6 WHERE id=$1::uuid`, run, expected, count, token, !cp.More, products)
		if e != nil {
			return e
		}
	}
	if p.catalog != nil && !p.catalog.Page.More && l.ScanMode == "CATALOG_ONLY" {
		if _, e := tx.Exec(ctx, `UPDATE onboarding_source_runs SET status='PARTIAL',finished_at=clock_timestamp() WHERE id=$1::uuid`, run); e != nil {
			return e
		}
	}
	if p.orderCapture != nil {
		c := p.orderCapture
		actual, e := readOrderCapture(ctx, tx, l.SessionID, l.ScopeID)
		if e != nil {
			return e
		}
		if actual.ID != c.ID || actual.AccountID != c.AccountID || actual.Revision != c.Revision || actual.Cycle != c.Cycle {
			return ErrSessionStale
		}
		var walked bool
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_order_reader_pages WHERE capture_id=$1::uuid AND cycle=$2 AND terminal AND covered_from=$3 AND covered_to=$4)`, c.ID, c.Cycle, c.OverlapFrom, l.OrdersTo).Scan(&walked); e != nil {
			return e
		}
		if !walked {
			return &ReadFailure{Code: "ORDERS_COVERAGE_INCOMPLETE"}
		}
		var account string
		if e := tx.QueryRow(ctx, `SELECT id::text FROM external_order_accounts WHERE id=$1::uuid AND channel_id=$2::uuid FOR UPDATE`, c.AccountID, l.ChannelID).Scan(&account); e != nil {
			return e
		}
		var high int64
		if e := tx.QueryRow(ctx, `SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$1::uuid`, account).Scan(&high); e != nil {
			return e
		}
		unresolved, e := unresolvedOrderRegistries(ctx, tx, account)
		if e != nil {
			return e
		}
		pending, e := pendingOrderReceipts(ctx, tx, l.ChannelID)
		if e != nil {
			return e
		}
		if c.LatestRefetched && (high != c.ReadSequence || unresolved || pending) {
			return &ReadFailure{Code: "NEW_EVENTS_REQUIRE_CATCHUP", Retryable: true}
		}
		_, e = tx.Exec(ctx, `UPDATE onboarding_source_runs SET orders_complete=$2,orders_ready=$3,status=CASE WHEN catalog_complete AND $2 AND $3 THEN 'COMPLETE' ELSE 'PARTIAL' END,
   safe_error_code=CASE WHEN $3 THEN NULL ELSE $4 END,finished_at=clock_timestamp() WHERE id=$1::uuid`, run, c.PagesComplete, c.LatestRefetched, c.Reason)
		if e != nil {
			return e
		}
	}
	return nil
}

// FailSourceLease preserves successful sibling sources. Permission/connection
// loss remains fenced by leaseTx, and cannot be converted into a retry.
var sourceLocationMetadataKey = regexp.MustCompile(`^location:gid://shopify/Location/[1-9][0-9]*$`)

var sourceErrorCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func (s *SessionService) FailSourceLease(ctx context.Context, l Lease, code string, retryable bool) error {
	if !sourceErrorCode.MatchString(code) {
		return ErrSessionInvalid
	}
	tx, e := s.leaseTx(ctx, l)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	status := "BLOCKED"
	if retryable && l.Retries < 3 {
		status = "QUEUED"
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status=$2,retry_count=LEAST(retry_count+1,3),safe_error_code=$3,lease_owner=NULL,lease_token=NULL,lease_until=NULL,
 available_at=clock_timestamp()+interval '2 seconds' WHERE id=$1::uuid`, l.JobID, status, code)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_source_runs SET status=CASE WHEN seen_count>0 THEN 'PARTIAL' ELSE 'BLOCKED' END,safe_error_code=$2
 WHERE id=(SELECT current_source_run_id FROM onboarding_scopes WHERE id=$1::uuid)`, l.ScopeID, code)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status=CASE WHEN EXISTS(SELECT 1 FROM onboarding_jobs WHERE session_id=$1::uuid AND status IN ('QUEUED','RUNNING')) THEN 'SCANNING' ELSE 'BLOCKED' END,
 safe_error_code=$2,updated_at=clock_timestamp() WHERE id=$1::uuid`, l.SessionID, code)
	if e != nil {
		return e
	}
	if e = sessionAudit(ctx, tx, l.SessionID, l.ScopeID, l.ActorID, "SOURCE_FAILED", l.Revision, code); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

func (s *SessionService) RetrySource(ctx context.Context, actor, session, scope string, expectedRevision int64, keys ...string) error {
	if !sessionUUID.MatchString(actor) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(scope) || expectedRevision < 1 {
		return ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	var revision int64
	if e = tx.QueryRow(ctx, `SELECT revision FROM onboarding_sessions WHERE id=$1::uuid FOR UPDATE`, session).Scan(&revision); e != nil {
		return e
	}
	if _, e = captureOrderScope(ctx, tx, actor, session, scope); e != nil {
		return e
	}
	key := newSessionID()
	if len(keys) > 0 {
		key = keys[0]
	}
	if !sessionKey.MatchString(key) {
		return ErrSessionInvalid
	}
	fingerprint := sessionHash([]any{session, scope, expectedRevision})
	var previous string
	e = tx.QueryRow(ctx, `SELECT fingerprint FROM onboarding_source_retry_commands WHERE scope_id=$1::uuid AND actor_id=$2::uuid AND idempotency_key=$3`, scope, actor, key).Scan(&previous)
	if e == nil {
		if previous != fingerprint {
			return ErrSessionConflict
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if revision != expectedRevision {
		return ErrSessionStale
	}
	tag, e := tx.Exec(ctx, `UPDATE onboarding_jobs SET status='QUEUED',cursor_value='',processed_count=0,page_count=0,retry_count=0,safe_error_code=NULL,available_at=clock_timestamp()
 WHERE session_id=$1::uuid AND scope_id=$2::uuid AND status='BLOCKED'`, session, scope)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrSessionConflict
	}
	if _, e = tx.Exec(ctx, `UPDATE onboarding_scopes SET current_source_run_id=NULL WHERE id=$1::uuid`, scope); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status='SCANNING',safe_error_code=NULL WHERE id=$1::uuid`, session); e != nil {
		return e
	}
	if e = sessionAudit(ctx, tx, session, scope, actor, "SOURCE_RETRY", revision, ""); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO onboarding_source_retry_commands(scope_id,actor_id,idempotency_key,fingerprint) VALUES($1::uuid,$2::uuid,$3,$4)`, scope, actor, key, fingerprint); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

type SnapshotPage struct {
	RunID           string            `json:"run_id"`
	Complete        bool              `json:"complete"`
	Status          string            `json:"status"`
	Items           []json.RawMessage `json:"items"`
	NextAfter       string            `json:"next_after,omitempty"`
	ScopeID         string            `json:"scope_id"`
	Generation      string            `json:"connection_generation"`
	SessionRevision string            `json:"session_revision"`
	IdentityHash    string            `json:"identity_hash"`
	OrdersComplete  bool              `json:"orders_complete"`
	OrdersReady     bool              `json:"orders_ready"`
}

func (s *SessionService) Snapshots(ctx context.Context, actor, shop, session, scope, after string, limit int) (SnapshotPage, error) {
	var result SnapshotPage
	if !validActorShop(actor, shop) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(scope) || after != "" && !sessionUUID.MatchString(after) || limit < 1 || limit > 100 {
		return result, ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return result, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, shop, false); e != nil {
		return result, e
	}
	var generation, revision int64
	var stale bool
	result.ScopeID = scope
	e = tx.QueryRow(ctx, `SELECT COALESCE(c.current_source_run_id::text,''),COALESCE(r.catalog_complete,false),COALESCE(r.status,'SCANNING'),
 COALESCE(r.connection_generation,c.connection_generation),COALESCE(r.session_revision,s.revision),c.identity_hash,COALESCE(r.orders_complete,false),COALESCE(r.orders_ready,false),
 COALESCE(r.connection_generation,c.connection_generation)<>onboarding_current_generation(c.channel_id) OR ch.status<>'connected' OR COALESCE(r.session_revision,s.revision)<>s.revision
 FROM onboarding_scopes c JOIN onboarding_sessions s ON s.id=c.session_id JOIN channels ch ON ch.id=c.channel_id
 LEFT JOIN onboarding_source_runs r ON r.id=c.current_source_run_id WHERE c.id=$1::uuid AND c.session_id=$2::uuid AND c.shop_id=$3::uuid`, scope, session, shop).Scan(&result.RunID, &result.Complete, &result.Status, &generation, &revision, &result.IdentityHash, &result.OrdersComplete, &result.OrdersReady, &stale)
	if errors.Is(e, pgx.ErrNoRows) {
		return result, ErrSessionNotFound
	}
	if e != nil {
		return result, e
	}
	result.Generation = strconv.FormatInt(generation, 10)
	result.SessionRevision = strconv.FormatInt(revision, 10)
	if stale {
		result.Complete = false
		result.OrdersReady = false
		result.Status = "STALE"
	}
	result.Items = []json.RawMessage{}
	if result.RunID != "" {
		rows, err := tx.Query(ctx, `SELECT id::text,normalized,fingerprint,last_seen_at FROM onboarding_variant_snapshots WHERE run_id=$1::uuid AND id>COALESCE(NULLIF($2,'')::uuid,'00000000-0000-0000-0000-000000000000'::uuid) ORDER BY id LIMIT $3`, result.RunID, after, limit+1)
		if err != nil {
			return result, err
		}
		var last string
		for rows.Next() {
			var id string
			var raw []byte
			var fingerprint string
			var seen time.Time
			if e = rows.Scan(&id, &raw, &fingerprint, &seen); e != nil {
				rows.Close()
				return result, e
			}
			if len(result.Items) == limit {
				result.NextAfter = last
				break
			}
			var item map[string]any
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.UseNumber()
			if e = decoder.Decode(&item); e != nil {
				rows.Close()
				return result, e
			}
			item["snapshot_id"] = id
			item["run_id"] = result.RunID
			item["fingerprint"] = fingerprint
			item["last_seen_at"] = seen.UTC().Format(time.RFC3339Nano)
			raw, _ = json.Marshal(item)
			result.Items = append(result.Items, json.RawMessage(raw))
			last = id
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return result, e
		}
	}
	return result, tx.Commit(ctx)
}

func sourceFailure(err error) *ReadFailure {
	var f *ReadFailure
	if errors.As(err, &f) {
		if !sourceErrorCode.MatchString(f.Code) {
			copy := *f
			copy.Code = "READ_FAILED"
			return &copy
		}
		return f
	}
	if errors.Is(err, ErrSessionInvalid) {
		return &ReadFailure{Code: "INVALID_SOURCE_PAGE"}
	}
	if errors.Is(err, ErrSessionForbidden) {
		return &ReadFailure{Code: "PERMISSION_DENIED"}
	}
	if errors.Is(err, ErrConnectionChanged) {
		return &ReadFailure{Code: "CONNECTION_CHANGED"}
	}
	if errors.Is(err, ErrOrderIdentity) {
		return &ReadFailure{Code: "SOURCE_ACCOUNT_CHANGED"}
	}
	if errors.Is(err, ErrLeaseLost) || errors.Is(err, ErrSessionStale) {
		return &ReadFailure{Code: "SOURCE_REVISION_CHANGED"}
	}
	return &ReadFailure{Code: "READ_FAILED", Retryable: true}
}

func restartStagingForRevision(ctx context.Context, tx pgx.Tx, session string) error {
	var staged bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_source_runs WHERE session_id=$1::uuid)`, session).Scan(&staged); e != nil {
		return e
	}
	if !staged {
		return nil
	}
	if _, e := tx.Exec(ctx, `UPDATE onboarding_jobs SET status='QUEUED',cursor_value='',processed_count=0,page_count=0,lease_owner=NULL,lease_token=NULL,lease_until=NULL WHERE session_id=$1::uuid`, session); e != nil {
		return e
	}
	_, e := tx.Exec(ctx, `UPDATE onboarding_scopes SET current_source_run_id=NULL WHERE session_id=$1::uuid`, session)
	return e
}
