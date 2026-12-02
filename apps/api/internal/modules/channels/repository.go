package channels

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Repository is read-only by construction. A channel is a fact about the shop's topology;
// changing one is an integration task with its own transaction, not a field edit.
type Repository struct {
	db       dbgen.DBTX
	queries  *dbgen.Queries
	features RuntimeFeatures
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

// WithRuntimeFeatures supplies server-side write gates for capability and action summaries.
// It does not enable any write route; those routes retain their connector-specific checks.
func (r *Repository) WithRuntimeFeatures(features RuntimeFeatures) *Repository {
	if r != nil {
		r.features = features
	}
	return r
}

func (r *Repository) List(ctx context.Context, page ListParams) (ChannelList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return ChannelList{}, ErrInconsistent
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListChannelsParams{PageLimit: int32(limit)}
	if page.Cursor == "" {
		args.CursorCode = pgxText("")
		args.CursorID = pgxText("00000000-0000-0000-0000-000000000000")
	} else {
		code, id, err := cursor.DecodeString(page.Cursor)
		if err != nil {
			return ChannelList{}, err
		}
		args.CursorCode = pgxText(code)
		args.CursorID = pgxText(id)
	}
	rows, err := r.queries.ListChannels(ctx, args)
	if err != nil {
		return ChannelList{}, err
	}
	list := ChannelList{Channels: make([]Channel, 0, len(rows))}
	for _, row := range rows {
		list.Channels = append(list.Channels, toChannel(row))
	}
	if len(rows) == limit {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(last.Code, last.ID)
	}
	return list, nil
}

func (r *Repository) Get(ctx context.Context, channelID string) (Channel, error) {
	if r == nil || dbgen.Missing(r.db) {
		return Channel{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(channelID) {
		return Channel{}, ErrValidation
	}
	row, err := r.queries.GetChannel(ctx, strings.ToLower(channelID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	if err != nil {
		return Channel{}, err
	}
	return toChannel(dbgen.ListChannelsRow{
		ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type,
		Environment: row.Environment, Status: row.Status, LastSyncAt: row.LastSyncAt,
		LastError: row.LastError, MappingCount: row.MappingCount,
	}), nil
}

// Mappings is the reconciliation surface: every mapped SKU with what the core holds, what we
// last sent, and what the channel last reported.
func (r *Repository) Mappings(ctx context.Context, channelID string, page ListParams) (MappingList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return MappingList{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(channelID) {
		return MappingList{}, ErrValidation
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListChannelMappingsParams{ChannelID: strings.ToLower(channelID), PageLimit: int32(limit)}
	if page.Cursor == "" {
		args.CursorID = pgxText("")
		args.CursorExternalSKU = pgxText("")
	} else {
		sku, id, err := cursor.DecodeString(page.Cursor)
		if err != nil {
			return MappingList{}, err
		}
		args.CursorExternalSKU = pgxText(sku)
		args.CursorID = pgxText(id)
	}
	rows, err := r.queries.ListChannelMappings(ctx, args)
	if err != nil {
		return MappingList{}, err
	}
	list := MappingList{Mappings: make([]Mapping, 0, len(rows)), Issues: make([]MappingIssue, 0)}
	for _, row := range rows {
		// The query filters by channel_id in SQL, before LIMIT. It used to be filtered here,
		// after the page came back, with a `break` on the first foreign row — which is not a
		// filter but a truncation: channel #2's page could be filled with channel #1's rows
		// and the walk would stop before reaching a mapping channel #2 actually had.
		list.Mappings = append(list.Mappings, toMapping(row))
	}
	if len(rows) == limit {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(last.ExternalSKU, last.ID)
	}
	list.TotalCount, err = r.mappingCount(ctx, channelID)
	if err != nil {
		return MappingList{}, err
	}
	summary, err := r.queries.GetChannelProductSummary(ctx, strings.ToLower(channelID))
	if err != nil {
		return MappingList{}, err
	}
	list.Summary = ChannelProductSummary{
		ProductCount:        summary.ProductCount,
		VariantCount:        summary.VariantCount,
		MissingBalanceCount: summary.MissingBalanceCount,
		TotalReceived:       summary.TotalReceived,
		PendingInbound:      summary.PendingInbound,
		AwaitingShipment:    summary.AwaitingShipment,
		InTransit:           summary.InTransit,
		PendingReturn:       summary.PendingReturn,
	}
	if summary.MissingBalanceCount == 0 {
		list.Summary.TotalOnHand = &summary.TotalOnHand
		list.Summary.TotalReserved = &summary.TotalReserved
		list.Summary.TotalAvailableToSell = &summary.TotalAvailableToSell
	}
	if err := r.enrichMappings(ctx, channelID, list.Mappings); err != nil {
		return MappingList{}, err
	}
	list.IssueCount, err = r.mappingIssueCount(ctx, channelID)
	if err != nil {
		return MappingList{}, err
	}
	issues, nextIssueCursor, err := r.mappingIssues(ctx, channelID, page.IssueCursor, limit)
	if err != nil {
		return MappingList{}, err
	}
	list.Issues, list.NextIssueCursor = issues, nextIssueCursor
	return list, nil
}

func (r *Repository) mappingCount(ctx context.Context, channelID string) (int64, error) {
	var count int64
	err := r.db.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE channel_id=$1::uuid`, channelID).Scan(&count)
	return count, err
}

func (r *Repository) mappingIssueCount(ctx context.Context, channelID string) (int64, error) {
	var count int64
	err := r.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM shopify_mapping_issues WHERE channel_id=$1::uuid)+
		(SELECT count(*) FROM ebay_mapping_issues WHERE channel_id=$1::uuid)+
		(SELECT count(*) FROM woocommerce_mapping_issues WHERE channel_id=$1::uuid)+
		(SELECT count(*) FROM tiki_mapping_issues WHERE channel_id=$1::uuid AND resolved_at IS NULL)`, channelID).Scan(&count)
	return count, err
}

func (r *Repository) enrichMappings(ctx context.Context, channelID string, mappings []Mapping) error {
	if len(mappings) == 0 {
		return nil
	}
	ids := make([]string, 0, len(mappings))
	byID := make(map[string]*Mapping, len(mappings))
	for i := range mappings {
		ids = append(ids, mappings[i].ID)
		byID[mappings[i].ID] = &mappings[i]
	}
	rows, err := r.db.Query(ctx, `SELECT l.id::text,COALESCE(l.external_inventory_item_id,''),
		COALESCE((SELECT warehouse_id FROM tiki_listing_metadata WHERE listing_id=l.id),l.external_location_id,''),COALESCE((SELECT scope_generation=tc.generation AND scope_verified_at IS NOT NULL FROM tiki_listing_metadata tm JOIN tiki_connections tc ON tc.channel_id=tm.channel_id WHERE tm.listing_id=l.id),l.woocommerce_stock_managed,l.inventory_tracking_enabled),l.external_verified_at,
		COALESCE(i.reason,wi.reason,ti.reason,''),l.woocommerce_remote_revision,l.woocommerce_remote_observed_at
		FROM channel_listings l
		LEFT JOIN shopify_mapping_issues i ON i.channel_id=l.channel_id AND i.external_variant_id=l.external_variant_id
		LEFT JOIN woocommerce_mapping_issues wi ON wi.channel_id=l.channel_id AND wi.external_variant_id=l.external_variant_id
		LEFT JOIN tiki_mapping_issues ti ON ti.channel_id=l.channel_id AND ti.remote_product_id=l.external_product_id AND ti.resolved_at IS NULL
		WHERE l.channel_id=$1::uuid AND l.id::text=ANY($2::text[])`, channelID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, inventoryID, locationID, issueReason string
		var tracked pgtype.Bool
		var verified, remoteObserved pgtype.Timestamptz
		var remoteRevision pgtype.Int8
		if err := rows.Scan(&id, &inventoryID, &locationID, &tracked, &verified, &issueReason, &remoteRevision, &remoteObserved); err != nil {
			return err
		}
		mapping := byID[id]
		if mapping == nil {
			continue
		}
		mapping.ExternalInventoryItem = inventoryID
		mapping.ExternalLocation = locationID
		mapping.InventoryTracked = tracked.Valid && tracked.Bool
		if remoteRevision.Valid {
			value := remoteRevision.Int64
			mapping.WooRemoteRevision = &value
		}
		if remoteObserved.Valid {
			mapping.WooRemoteObservedAt = remoteObserved.Time.UTC().Format(time.RFC3339Nano)
		}
		mapping.MappingStatus = "unverified"
		if verified.Valid {
			mapping.LastVerifiedAt = verified.Time.UTC().Format(time.RFC3339Nano)
			mapping.MappingStatus = "verified"
		}
		if issueReason != "" {
			mapping.IssueReason = issueReason
			mapping.MappingStatus = "needs_attention"
			if issueReason == "stale_shopify_listing" {
				mapping.MappingStatus = "stale"
			}
		}
	}
	return rows.Err()
}

func (r *Repository) mappingIssues(ctx context.Context, channelID, issueCursor string, limit int) ([]MappingIssue, string, error) {
	var afterTime any
	afterID := ""
	if issueCursor != "" {
		encodedTime, id, err := cursor.DecodeOpaque(issueCursor)
		if err != nil {
			return nil, "", err
		}
		parsedTime, err := time.Parse(time.RFC3339Nano, encodedTime)
		if err != nil {
			return nil, "", cursor.ErrInvalid
		}
		afterTime, afterID = parsedTime.UTC(), id
	}
	rows, err := r.db.Query(ctx, `WITH issues AS (
		SELECT external_variant_id,external_product_id,COALESCE(sku,'') AS sku,product_title,reason,last_seen_at,''::text AS recovery
		FROM shopify_mapping_issues WHERE channel_id=$1::uuid
		UNION ALL
		SELECT inventory_item_sku AS external_variant_id,'' AS external_product_id,
			inventory_item_sku AS sku,'' AS product_title,reason,last_seen_at,''::text AS recovery
		FROM ebay_mapping_issues WHERE channel_id=$1::uuid
		UNION ALL
		SELECT remote_product_id,remote_product_id,seller_sku,'' AS product_title,reason,last_seen_at,recovery
		FROM tiki_mapping_issues WHERE channel_id=$1::uuid AND resolved_at IS NULL
	)
	SELECT external_variant_id,external_product_id,sku,product_title,reason,last_seen_at,recovery FROM issues
		WHERE ($2::timestamptz IS NULL OR (last_seen_at,external_variant_id)<($2::timestamptz,$3::text))
		ORDER BY last_seen_at DESC,external_variant_id DESC LIMIT $4`, channelID, afterTime, afterID, limit)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	issues := make([]MappingIssue, 0, limit)
	for rows.Next() {
		var issue MappingIssue
		var seen time.Time
		if err := rows.Scan(&issue.ExternalVariantID, &issue.ExternalProductID, &issue.SKU,
			&issue.ProductTitle, &issue.Reason, &seen, &issue.Recovery); err != nil {
			return nil, "", err
		}
		issue.LastSeenAt = seen.UTC().Format(time.RFC3339Nano)
		issues = append(issues, issue)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if len(issues) < limit {
		return issues, "", nil
	}
	last := issues[len(issues)-1]
	return issues, cursor.EncodeOpaque(last.LastSeenAt, last.ExternalVariantID), nil
}

func toChannel(row dbgen.ListChannelsRow) Channel {
	c := Channel{
		ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type,
		Environment: row.Environment, Status: row.Status, MappingCount: row.MappingCount,
	}
	if row.LastError.Valid {
		c.LastError = row.LastError.String
	}
	if row.LastSyncAt.Valid {
		c.LastSync = row.LastSyncAt.Time.UTC().Format(time.RFC3339Nano)
	}
	return c
}

func toMapping(row dbgen.ListChannelMappingsRow) Mapping {
	m := Mapping{
		ID: row.ID, ChannelID: row.ChannelID, VariantID: row.VariantID,
		ProductID: row.ProductID, ProductName: row.ProductName, ProductCategory: row.ProductCategory,
		ProductBrand: row.ProductBrand, ProductVariantCount: row.ProductVariantCount,
		Currency: strings.TrimSpace(row.Currency), VariantColor: row.VariantColor,
		ColorDescription: row.ColorDescription, VariantSize: row.VariantSize,
		TotalReceived: row.TotalReceived, PendingInbound: row.PendingInbound,
		AwaitingShipment: row.AwaitingShipment, InTransit: row.InTransit,
		UnitsSold30Days: row.UnitsSold30d, PendingReturn: row.PendingReturn,
		ExternalSKU: row.ExternalSKU, CanonicalSKU: row.CanonicalSKU,
		Listed: row.Listed, VariantIsActive: row.IsActive, PushedVersion: row.PushedVersion,
		TargetVersion: row.TargetVersion,
	}
	if row.ProductCode.Valid {
		productCode := row.ProductCode.String
		m.ProductCode = &productCode
	}
	if row.Barcode.Valid {
		barcode := row.Barcode.String
		m.Barcode = &barcode
	}
	m.PriceMinor = int8Ptr(row.PriceMinor)
	if row.ExternalProductID.Valid {
		m.ExternalProduct = row.ExternalProductID.String
	}
	if row.ExternalVariantID.Valid {
		m.ExternalVariant = row.ExternalVariantID.String
	}
	m.TargetQuantity = int8Ptr(row.TargetQuantity)
	if row.TargetAt.Valid {
		m.TargetAt = row.TargetAt.Time.UTC().Format(time.RFC3339Nano)
	}
	m.PushedOnHand = int8Ptr(row.PushedOnHand)
	m.ReportedOnHand = int8Ptr(row.ReportedOnHand)
	if row.ReportedAt.Valid {
		m.ReportedAt = row.ReportedAt.Time.UTC().Format(time.RFC3339Nano)
	}
	m.PushedQuantity = int8Ptr(row.PushedQuantity)
	m.ReportedQuantity = int8Ptr(row.ReportedQuantity)
	m.LegacyOnHand = int8Ptr(row.LegacyOnHand)
	// A row whose basis the database cannot have written is treated as legacy rather than
	// trusted into the ATS branch: the safe reading of an unknown is the one that cannot
	// present a gross number as a sellable one.
	m.QuantityBasis = row.QuantityBasis
	if m.QuantityBasis != BasisATS {
		m.QuantityBasis = BasisLegacy
	}
	m.CoreOnHand = int8Ptr(row.CoreOnHand)
	m.CoreReserved = int8Ptr(row.CoreReserved)
	m.CoreSafetyBuffer = int8Ptr(row.CoreSafetyBuffer)
	m.CoreVersion = int8Ptr(row.CoreVersion)
	if row.LatestSyncEvidenceID != 0 {
		m.LatestSyncStatus = row.LatestSyncStatus
		requested := row.LatestSyncRequestedAvailable
		m.LatestSyncRequestedAvailable = &requested
		coreVersion := row.LatestSyncCoreVersion
		m.LatestSyncCoreVersion = &coreVersion
		targetVersion := row.LatestSyncTargetVersion
		m.LatestSyncTargetVersion = &targetVersion
		acknowledged := row.LatestSyncMutationAcknowledged
		m.LatestSyncMutationAcknowledged = &acknowledged
		if row.LatestSyncVerifiedAt.Valid {
			m.LatestSyncVerifiedAt = row.LatestSyncVerifiedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if row.LatestSyncAttemptAt.Valid {
			m.LatestSyncAttemptAt = row.LatestSyncAttemptAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if row.LatestSyncErrorCode.Valid {
			m.LatestSyncErrorCode = row.LatestSyncErrorCode.String
		}
		m.LatestSyncRemoteAfter = int8Ptr(row.LatestSyncRemoteAfter)
	}
	m.SyncPending = row.SyncPending
	m.Drifted, m.PushState = classify(m)
	return m
}

// coreAvailableToSell is the core's own answer on the ATS basis: on_hand minus holds minus
// buffer, floored at zero exactly as the balance constraint floors it. It returns nil when any
// of the three is missing, because a listing whose variant has no balance row is a broken row
// and reporting it as zero would render it as a sold-out one.
func coreAvailableToSell(m Mapping) *int64 {
	if m.CoreOnHand == nil || m.CoreReserved == nil || m.CoreSafetyBuffer == nil {
		return nil
	}
	v := *m.CoreOnHand - *m.CoreReserved - *m.CoreSafetyBuffer
	if v < 0 {
		v = 0
	}
	return &v
}

func int8Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

// classify is the one definition of "is this listing in sync", in one place, on the server.
//
// It answers two independent questions and returns them separately, because a listing can be
// in three of the four interesting states at once:
//
//   - Drifted is whether the channel's own answer disagrees with the core or with what was
//     pushed to it. That is the fact a reconciliation acts on.
//   - PushState is whether the delivery is up to date. A listing that is late is not yet
//     wrong; a listing that is wrong may or may not also be late, and an operator fixes the
//     two with different actions.
//
// The comparison runs on the row's OWN BASIS, which is the point of quantity_basis existing.
// An ATS row is judged on available-to-sell: pushed_quantity against reported_quantity against
// the core's ATS. A legacy row is judged on gross on_hand: pushed_on_hand against
// reported_on_hand against the core's on_hand — exactly as before this change, so every
// pre-migration row keeps the verdict it always had instead of turning into drift overnight.
//
// The order below is the one thing that must not change: an unlisted or never-pushed listing
// is reported as such before anything is compared, because "nothing has been sent yet" is
// not disagreement and filing it as drift would bury the listing that really disagrees.
func classify(m Mapping) (bool, string) {
	if !m.Listed {
		return false, PushNever
	}
	var sent, reported, core *int64
	if m.QuantityBasis == BasisATS {
		core = m.TargetQuantity
		// Rows written before target_quantity existed genuinely persisted a global ATS push.
		// Preserve that historical basis instead of relabelling it as an unknown quota.
		if core == nil {
			core = coreAvailableToSell(m)
		}
		sent, reported = m.PushedQuantity, m.ReportedQuantity
	} else {
		sent, reported, core = m.PushedOnHand, m.ReportedOnHand, m.CoreOnHand
	}
	if reported == nil {
		if sent == nil {
			return false, PushNever
		}
		// Pushed, but the channel has not said what it holds. Unknown is not drift: there is
		// nothing to disagree with yet.
		return false, PushUnknown
	}
	drifted := false
	if core != nil && *reported != *core {
		drifted = true
	}
	if sent != nil && *reported != *sent {
		drifted = true
	}
	// Late is judged on VERSION, not on timestamps: two pushes can leave the database in
	// either order, and only the monotonic balance version knows which one is newer.
	if m.CoreVersion != nil && *m.CoreVersion > m.PushedVersion {
		return drifted, PushSuperseded
	}
	if drifted {
		// The delivery is current and the channel still disagrees. The push_state stays
		// "current" because the push DID land; it is the channel's own number that is wrong.
		return true, PushCurrent
	}
	return false, PushCurrent
}

// DecodePageLimit is the shared parse so every channel route refuses the same inputs.
func DecodePageLimit(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 100 {
		return 0, ErrValidation
	}
	return limit, nil
}

func pgxText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
