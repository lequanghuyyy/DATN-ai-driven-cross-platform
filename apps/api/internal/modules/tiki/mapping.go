package tiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

const mappingPreviewTTL = 5 * time.Minute

type MappingCandidate struct {
	ProductID     string   `json:"product_id"`
	TikiSKU       string   `json:"tiki_sku"`
	SellerSKU     string   `json:"seller_sku"`
	CoreVariantID string   `json:"core_variant_id,omitempty"`
	Status        string   `json:"status"`
	Reason        string   `json:"reason,omitempty"`
	ActiveState   string   `json:"active_state"`
	Verified      bool     `json:"verified"`
	Warnings      []string `json:"warnings,omitempty"`
	Recovery      string   `json:"recovery,omitempty"`
}
type MappingReport struct {
	Fingerprint string             `json:"fingerprint"`
	Eligible    int                `json:"eligible"`
	Imported    int                `json:"imported"`
	Candidates  []MappingCandidate `json:"candidates"`
	Issues      []MappingCandidate `json:"issues"`
	SnapshotAt  time.Time          `json:"snapshot_at"`
	ExpiresAt   time.Time          `json:"expires_at"`
	Generation  string             `json:"credential_generation"`
	Confirmed   bool               `json:"confirmed"`
	Replayed    bool               `json:"replayed"`
}
type coreVariant struct {
	ID, SKU  string
	Active   bool
	Revision string
}
type existingListing struct {
	ID, VariantID, ProductID, SKU, TikiSKU string
	Verified                               bool
	Imported                               bool
	Revision                               string
}

func activeState(p Product) string {
	if p.Active == nil || *p.Active != 0 && *p.Active != 1 {
		return "unknown"
	}
	if *p.Active == 0 {
		return "inactive"
	}
	return "active"
}

func mappingReport(products []Product, core []coreVariant, existing []existingListing) MappingReport {
	report := MappingReport{Candidates: []MappingCandidate{}, Issues: []MappingCandidate{}}
	skus, tikiSKUs, existingProducts := map[string]int{}, map[string]int{}, map[string]int{}
	variants := map[string][]coreVariant{}
	seen := map[string]bool{}
	byProduct, bySKU, byVariant := map[string]existingListing{}, map[string]existingListing{}, map[string]existingListing{}
	for _, l := range existing {
		existingProducts[l.ProductID]++
		byProduct[l.ProductID], bySKU[l.SKU], byVariant[l.VariantID] = l, l, l
	}
	for _, p := range products {
		skus[p.OriginalSKU]++
		tikiSKUs[p.SKU]++
	}
	for _, v := range core {
		variants[v.SKU] = append(variants[v.SKU], v)
	}
	for _, p := range products {
		id := string(p.ProductID)
		seen[id] = true
		c := MappingCandidate{ProductID: id, TikiSKU: p.SKU, SellerSKU: p.OriginalSKU, Status: "eligible", ActiveState: activeState(p)}
		if l := byProduct[id]; l.Imported && l.SKU == p.OriginalSKU && l.TikiSKU == p.SKU && skus[p.OriginalSKU] == 1 && tikiSKUs[p.SKU] == 1 {
			c.CoreVariantID = l.VariantID
			c.Status = "already_mapped"
			c.Verified = true
			report.Candidates = append(report.Candidates, c)
			continue
		}

		switch {
		case p.OriginalSKU == "" || p.OriginalSKU != strings.TrimSpace(p.OriginalSKU) || len(p.OriginalSKU) > 128:
			c.Reason = "missing_or_invalid_sku"
		case skus[p.OriginalSKU] != 1:
			c.Reason = "duplicate_remote_sku"
		case tikiSKUs[p.SKU] != 1 || existingProducts[id] > 1:
			c.Reason = "mapping_conflict"
		case len(variants[p.OriginalSKU]) == 0:
			c.Reason = "core_sku_missing"
		case len(variants[p.OriginalSKU]) != 1:
			c.Reason = "duplicate_core_sku"
		default:
			v := variants[p.OriginalSKU][0]
			c.CoreVariantID = v.ID
			if !v.Active {
				c.Reason = "core_variant_inactive"
			}
		}
		for _, l := range []existingListing{byProduct[id], bySKU[p.OriginalSKU], byVariant[c.CoreVariantID]} {
			if l.ID == "" {
				continue
			}
			if l.ProductID != id || l.SKU != p.OriginalSKU || l.VariantID != c.CoreVariantID || l.TikiSKU != p.SKU {
				if c.Reason == "" {
					c.Reason = "mapping_conflict"
				}
			} else {
				c.Status, c.Verified = "already_mapped", l.Verified
			}
		}
		if l := byProduct[id]; l.ID != "" && (l.SKU != p.OriginalSKU || l.TikiSKU != p.SKU) {
			c.Reason = "external_sku_changed"
		}
		if c.Reason != "" {
			c.Status, c.Recovery = "issue", "Restore the saved exact remote SKU/identity or correct the Core catalogue, then preview and confirm again. Conflicting identities are never reassigned automatically."
			report.Issues = append(report.Issues, c)
			continue
		}
		if c.ActiveState != "active" {
			c.Warnings = append(c.Warnings, "remote_"+c.ActiveState)
		}
		if c.Status == "already_mapped" && !c.Verified {
			c.Warnings = append(c.Warnings, "verification_lost")
		}
		report.Eligible++
		report.Candidates = append(report.Candidates, c)
	}
	for _, l := range existing {
		if !seen[l.ProductID] {
			report.Issues = append(report.Issues, MappingCandidate{ProductID: l.ProductID, TikiSKU: l.TikiSKU,
				SellerSKU: l.SKU, CoreVariantID: l.VariantID, ActiveState: "unknown", Status: "issue",
				Reason: "remote_product_missing", Recovery: "Check seller visibility/product status, restore the remote product if appropriate, then retry a complete preview."})
		}
	}
	sort.Slice(report.Candidates, func(i, j int) bool { return report.Candidates[i].ProductID < report.Candidates[j].ProductID })
	sort.Slice(report.Issues, func(i, j int) bool { return report.Issues[i].ProductID < report.Issues[j].ProductID })
	return report
}

type mappingScope struct {
	Shop, Channel, Seller, Credentials string
	Generation                         int64
}

func digest(v any) string {
	raw, _ := json.Marshal(v) // All callers use JSON-safe concrete projections.
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func remoteDigest(products []Product) string {
	type row struct {
		ID     string
		Fields any
	}
	rows := make([]row, 0, len(products))
	for _, p := range products {
		rows = append(rows, row{string(p.ProductID), p.Observation.Fields})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return digest(rows)
}

// Only token renewal uses the existing connection lock. Catalog/detail/findBy calls
// below start after this transaction commits, never while holding product/listing locks.
func (r *Repository) mappingToken(ctx context.Context, channel string, client *Client) (mappingScope, string, error) {
	var scope mappingScope
	var token string
	err := r.withToken(ctx, channel, client, func(tx pgx.Tx, value, shop string) error {
		scope.Shop, scope.Channel, scope.Seller, scope.Credentials = shop, channel, r.cfg.ExpectedSellerID, r.fingerprint()
		token = value
		return tx.QueryRow(ctx, `SELECT generation FROM tiki_connections WHERE channel_id=$1::uuid`, channel).Scan(&scope.Generation)
	})
	return scope, token, err
}

func (r *Repository) mappingTransaction(ctx context.Context, scope mappingScope) (pgx.Tx, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if err = r.requireScope(ctx, tx, scope); err != nil {
		_ = tx.Rollback(context.Background())
		return nil, err
	}
	return tx, nil
}

func (r *Repository) requireScope(ctx context.Context, tx pgx.Tx, scope mappingScope) error {
	shop, err := singleShop(ctx, tx)
	if err != nil {
		return err
	}
	if err = lockTikiChannel(ctx, tx, scope.Channel, shop); err != nil {
		return err
	}
	var generation int64
	var seller, fp, state, channelState string
	err = tx.QueryRow(ctx, `SELECT t.generation,t.seller_id,t.credential_fingerprint,t.status,c.status
		FROM tiki_connections t JOIN channels c ON c.id=t.channel_id AND c.shop_id=t.shop_id
		WHERE t.channel_id=$1::uuid AND t.shop_id=$2::uuid AND c.code='tiki' AND c.environment='production'
		FOR UPDATE OF t,c`, scope.Channel, shop).Scan(&generation, &seller, &fp, &state, &channelState)
	if err != nil {
		return err
	}
	if shop != scope.Shop || generation != scope.Generation || seller != scope.Seller ||
		fp != scope.Credentials || fp != r.fingerprint() || state != "connected" || channelState != "connected" {
		return ErrConflict
	}
	return nil
}

func loadMappingState(ctx context.Context, tx pgx.Tx, channel string, products []Product) ([]coreVariant, []existingListing, string, error) {
	// These short locks prevent phantom mappings/SKUs as well as changes to existing rows.
	// No HTTP request is made between acquiring them and commit/rollback.
	if _, err := tx.Exec(ctx, `LOCK TABLE products,product_variants IN SHARE MODE;
		LOCK TABLE channel_listings,tiki_listing_metadata IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return nil, nil, "", err
	}
	skus := make([]string, 0, len(products))
	for _, p := range products {
		skus = append(skus, p.OriginalSKU)
	}
	rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku,(v.is_active AND p.is_active AND p.status='active'),
		md5(to_jsonb(v)::text||to_jsonb(p)::text||v.xmin::text)
		FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.sku=ANY($1::text[]) ORDER BY v.id`, skus)
	if err != nil {
		return nil, nil, "", err
	}
	core := []coreVariant{}
	for rows.Next() {
		var v coreVariant
		if err = rows.Scan(&v.ID, &v.SKU, &v.Active, &v.Revision); err != nil {
			rows.Close()
			return nil, nil, "", err
		}
		core = append(core, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, "", err
	}
	rows, err = tx.Query(ctx, `SELECT l.id::text,l.variant_id::text,COALESCE(l.external_product_id,''),l.external_sku,
		COALESCE(m.tiki_sku,''),l.external_verified_at IS NOT NULL,(l.external_sku<>v.sku AND listing_identity_verified(l.id)),
		md5(to_jsonb(l)::text||COALESCE(to_jsonb(m)::text,'')||l.xmin::text||COALESCE(m.xmin::text,'')||p.shopify_sync_version::text)
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
		LEFT JOIN tiki_listing_metadata m ON m.listing_id=l.id AND m.channel_id=l.channel_id
		WHERE l.channel_id=$1::uuid ORDER BY l.id LIMIT 10001`, channel)
	if err != nil {
		return nil, nil, "", err
	}
	existing := []existingListing{}
	for rows.Next() {
		var l existingListing
		if err = rows.Scan(&l.ID, &l.VariantID, &l.ProductID, &l.SKU, &l.TikiSKU, &l.Verified, &l.Imported, &l.Revision); err != nil {
			rows.Close()
			return nil, nil, "", err
		}
		existing = append(existing, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, "", err
	}
	if len(existing) > 10000 {
		return nil, nil, "", ErrInvalid
	}
	return core, existing, digest(struct {
		Core     []coreVariant
		Listings []existingListing
	}{core, existing}), nil
}

func (r *Repository) mappingFailure(ctx context.Context, scope mappingScope, cause error) error {
	var apiErr *APIError
	if !errors.Is(cause, ErrIdentity) && !(errors.As(cause, &apiErr) && (apiErr.Status == 401 || apiErr.Status == 403)) {
		return cause
	}
	tx, err := r.mappingTransaction(ctx, scope)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	return r.commitAuthFailure(ctx, tx, scope.Channel, cause)
}

func (r *Repository) Mappings(ctx context.Context, channel string, client *Client, expected, actor string, commit bool) (MappingReport, error) {
	var empty MappingReport
	if commit && (len(expected) != 64 || strings.Trim(expected, "0123456789abcdef") != "") {
		return empty, ErrConflict
	}
	scope, token, err := r.mappingToken(ctx, channel, client)
	if err != nil {
		return empty, err
	}
	var preview MappingReport
	var stateHash, remoteHash string
	if commit {
		tx, err := r.mappingTransaction(ctx, scope)
		if err != nil {
			return empty, err
		}
		var raw, result []byte
		var gen int64
		var fp string
		var expiry time.Time
		err = tx.QueryRow(ctx, `SELECT report,result,state_hash,remote_hash,generation,credential_fingerprint,expires_at
			FROM tiki_mapping_previews WHERE fingerprint=$1 AND channel_id=$2::uuid AND shop_id=$3::uuid`,
			expected, channel, scope.Shop).Scan(&raw, &result, &stateHash, &remoteHash, &gen, &fp, &expiry)
		_ = tx.Rollback(context.Background())
		if errors.Is(err, pgx.ErrNoRows) {
			return empty, ErrConflict
		}
		if err != nil {
			return empty, err
		}
		if gen != scope.Generation || fp != scope.Credentials || json.Unmarshal(raw, &preview) != nil {
			return empty, ErrConflict
		}
		preview.ExpiresAt = expiry
		if len(result) > 0 {
			if json.Unmarshal(result, &preview) != nil {
				return empty, ErrInvalid
			}
			preview.Replayed = true
			return preview, nil
		}
		if !time.Now().Before(preview.ExpiresAt) {
			return empty, ErrConflict
		}
	}
	started := time.Now().UTC()
	products, err := client.catalog(ctx, token)
	if err != nil {
		return empty, r.mappingFailure(ctx, scope, err)
	}
	remote := remoteDigest(products)
	if commit && remote != remoteHash {
		return empty, ErrConflict
	}
	if commit {
		// Validate ownership and exact SKU identity against independent read endpoints.
		// Any incomplete/error response aborts the entire confirm, never a disappearance sweep.
		for _, candidate := range preview.Candidates {
			found, err := client.findSKU(ctx, token, candidate.SellerSKU)
			if err != nil {
				if errors.Is(err, ErrIdentity) {
					return empty, ErrConflict
				}
				return empty, r.mappingFailure(ctx, scope, err)
			}
			if len(found) != 1 || string(found[0].ProductID) != candidate.ProductID || found[0].SKU != candidate.TikiSKU {
				return empty, ErrConflict
			}
			detail, err := client.product(ctx, token, candidate.ProductID, scope.Seller)
			if err != nil {
				return empty, r.mappingFailure(ctx, scope, err)
			}
			if detail.SKU != candidate.TikiSKU || candidate.ActiveState != "unknown" && activeState(detail) != candidate.ActiveState {
				return empty, ErrConflict
			}
		}
		// The API has no snapshot token: detect catalog movement during detail/findBy checks too.
		final, err := client.catalog(ctx, token)
		if err != nil {
			return empty, r.mappingFailure(ctx, scope, err)
		}
		if remoteDigest(final) != remoteHash {
			return empty, ErrConflict
		}
		products = final
	}
	tx, err := r.mappingTransaction(ctx, scope)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback(context.Background())
	core, existing, currentState, err := loadMappingState(ctx, tx, channel, products)
	if err != nil {
		return empty, err
	}
	report := mappingReport(products, core, existing)
	if !commit {
		report.SnapshotAt, report.ExpiresAt, report.Generation = started, started.Add(mappingPreviewTTL), strconv.FormatInt(scope.Generation, 10)
		if !time.Now().Before(report.ExpiresAt) {
			return empty, ErrConflict
		}
		report.Fingerprint = digest(struct {
			Scope         mappingScope
			State, Remote string
			At            time.Time
		}{scope, currentState, remote, started})
		raw, _ := json.Marshal(report)
		_, err = tx.Exec(ctx, `INSERT INTO tiki_mapping_previews(fingerprint,channel_id,shop_id,generation,credential_fingerprint,
			state_hash,remote_hash,snapshot_at,expires_at,report) VALUES($1,$2::uuid,$3::uuid,$4,$5,$6,$7,$8,$9,$10)`,
			report.Fingerprint, channel, scope.Shop, scope.Generation, scope.Credentials, currentState, remote, report.SnapshotAt, report.ExpiresAt, raw)
		if err != nil {
			return empty, err
		}
		if err = auditMapping(ctx, tx, channel, actor, "mapping_preview", report); err != nil {
			return empty, err
		}
	} else {
		// Serialize duplicate confirms and re-check TTL/state after every remote call.
		var result []byte
		if err = tx.QueryRow(ctx, `SELECT result FROM tiki_mapping_previews WHERE fingerprint=$1 FOR UPDATE`, expected).Scan(&result); err != nil {
			return empty, err
		}
		if len(result) > 0 {
			if json.Unmarshal(result, &report) != nil {
				return empty, ErrInvalid
			}
			report.Replayed = true
			return report, nil
		}
		if !time.Now().Before(preview.ExpiresAt) || currentState != stateHash {
			return empty, ErrConflict
		}
		report.Fingerprint, report.SnapshotAt, report.ExpiresAt, report.Generation = preview.Fingerprint, preview.SnapshotAt, preview.ExpiresAt, preview.Generation
		if err = applyMappings(ctx, tx, channel, products, &report, existing); err != nil {
			return empty, err
		}
		report.Confirmed = true
		raw, _ := json.Marshal(report)
		if _, err = tx.Exec(ctx, `UPDATE tiki_mapping_previews SET result=$2,confirmed_at=clock_timestamp() WHERE fingerprint=$1`, expected, raw); err != nil {
			return empty, err
		}
		if _, err = tx.Exec(ctx, `UPDATE tiki_connections SET products_read_verified_at=clock_timestamp(),updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel); err != nil {
			return empty, err
		}
		if err = auditMapping(ctx, tx, channel, actor, "mapping_import", report); err != nil {
			return empty, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, err
	}
	return report, nil
}

func auditMapping(ctx context.Context, tx pgx.Tx, channel, actor, action string, report MappingReport) error {
	raw, _ := json.Marshal(report)
	_, err := tx.Exec(ctx, `INSERT INTO tiki_audit(channel_id,actor_id,action,details) VALUES($1::uuid,$2::uuid,$3,$4)`, channel, actor, action, raw)
	return err
}

func applyMappings(ctx context.Context, tx pgx.Tx, channel string, products []Product, report *MappingReport, existing []existingListing) error {
	byID := map[string]Product{}
	for _, p := range products {
		byID[string(p.ProductID)] = p
	}
	if _, err := tx.Exec(ctx, `UPDATE tiki_mapping_issues SET resolved_at=clock_timestamp() WHERE channel_id=$1::uuid AND resolved_at IS NULL`, channel); err != nil {
		return err
	}
	for _, issue := range report.Issues {
		for _, l := range existing {
			// An exact-SKU import cannot invalidate a separately approved alias.
			if l.Imported {
				continue
			}
			if l.ProductID != issue.ProductID && l.SKU != issue.SellerSKU && l.VariantID != issue.CoreVariantID {
				continue
			}
			if err := invalidateMapping(ctx, tx, channel, l.ID); err != nil {
				return err
			}
		}
		if err := saveMappingIssue(ctx, tx, channel, issue); err != nil {
			return err
		}
	}
	for i, c := range report.Candidates {
		preserved := false
		for _, l := range existing {
			if l.Imported && l.ProductID == c.ProductID {
				preserved = true
			}
		}
		if preserved {
			continue
		}
		p := byID[c.ProductID]
		var listing string
		err := tx.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
			listed,quantity_basis,external_verified_at,allocation_state)
			VALUES($1::uuid,$2::uuid,$3,$4,$4,false,'ats',clock_timestamp(),'excluded')
			ON CONFLICT(channel_id,variant_id) DO UPDATE SET external_verified_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE channel_listings.external_product_id=excluded.external_product_id AND channel_listings.external_variant_id=excluded.external_variant_id
				AND channel_listings.external_sku=excluded.external_sku RETURNING id::text`,
			channel, c.CoreVariantID, c.SellerSKU, c.ProductID).Scan(&listing)
		if err != nil {
			return err
		}
		// Mapping verification is not publication or permission to participate in allocation.
		if err = invalidateMapping(ctx, tx, channel, listing); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE channel_listings SET external_verified_at=clock_timestamp() WHERE id=$1::uuid`, listing); err != nil {
			return err
		}
		var inventory struct {
			Type string `json:"inventory_type"`
		}
		if len(p.Inventory) > 0 && json.Unmarshal(p.Inventory, &inventory) != nil {
			return ErrInvalid
		}
		metadata := map[string]json.RawMessage{}
		if len(p.Inventory) > 0 && string(p.Inventory) != "null" {
			if json.Unmarshal(p.Inventory, &metadata) != nil {
				return ErrInvalid
			}
		}
		raw, err := json.Marshal(p.Observation)
		if err != nil || p.Observation == nil {
			return ErrInvalid
		}
		metadata["observation"] = raw
		raw, err = json.Marshal(metadata)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,active,inventory_type,remote_inventory)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8) ON CONFLICT(listing_id) DO UPDATE SET
			active=excluded.active,inventory_type=excluded.inventory_type,remote_inventory=excluded.remote_inventory,observed_at=clock_timestamp()`,
			listing, channel, c.ProductID, c.TikiSKU, c.SellerSKU, p.Active, inventory.Type, raw)
		if err != nil {
			return err
		}
		c.Verified = true
		warnings := make([]string, 0, len(c.Warnings))
		for _, warning := range c.Warnings {
			if warning != "verification_lost" {
				warnings = append(warnings, warning)
			}
		}
		c.Warnings = warnings
		report.Candidates[i] = c
		if c.ActiveState != "active" {
			issue := c
			issue.Reason, issue.Status, issue.Recovery = "remote_"+c.ActiveState, "issue", "Check active status in Tiki, then preview and confirm again. Mapping does not publish or activate inventory."
			if err = saveMappingIssue(ctx, tx, channel, issue); err != nil {
				return err
			}
			report.Issues = append(report.Issues, issue)
		}
		report.Imported++
	}
	return nil
}

func saveMappingIssue(ctx context.Context, tx pgx.Tx, channel string, c MappingCandidate) error {
	_, err := tx.Exec(ctx, `INSERT INTO tiki_mapping_issues(channel_id,remote_product_id,tiki_sku,seller_sku,core_variant_id,reason,recovery)
		VALUES($1::uuid,$2,$3,$4,$5,$6,$7) ON CONFLICT(channel_id,remote_product_id) DO UPDATE SET
		tiki_sku=excluded.tiki_sku,seller_sku=excluded.seller_sku,core_variant_id=excluded.core_variant_id,
		reason=excluded.reason,recovery=excluded.recovery,last_seen_at=clock_timestamp(),resolved_at=NULL`,
		channel, c.ProductID, c.TikiSKU, c.SellerSKU, c.CoreVariantID, c.Reason, c.Recovery)
	return err
}

func invalidateMapping(ctx context.Context, tx pgx.Tx, channel, listing string) error {
	var listed bool
	var state, variant, sku string
	err := tx.QueryRow(ctx, `SELECT l.listed,l.allocation_state,l.variant_id::text,v.sku FROM channel_listings l
		JOIN product_variants v ON v.id=l.variant_id WHERE l.id=$1::uuid AND l.channel_id=$2::uuid FOR UPDATE OF l`, listing, channel).Scan(&listed, &state, &variant, &sku)
	if err != nil {
		return err
	}
	if listed {
		if err := writegate.Check(ctx, tx, writegate.Target{ChannelID: channel, VariantID: variant, ListingID: listing}); err != nil {
			return err
		}
	}

	if listed && state != "excluded" {
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
			ChannelID: channel, VariantID: variant, ListingID: listing, SKU: sku, Operation: outbox.OpDelisted, Source: outbox.SourceChannel,
		}); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE channel_listings SET listed=false,external_verified_at=NULL,pushed_on_hand=NULL,reported_on_hand=NULL,
		pushed_quantity=NULL,reported_quantity=NULL,target_quantity=NULL,target_at=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid`, listing); err != nil {
		return err
	}
	return nil
}
