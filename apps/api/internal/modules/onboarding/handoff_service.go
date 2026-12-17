package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type HandoffService struct {
	CheckTargets    func([]CutoverTarget) error
	pool            *pgxpool.Pool
	AllowTikiImport bool
}

func NewHandoffService(p *pgxpool.Pool) *HandoffService { return &HandoffService{pool: p} }

type handoffRecord struct {
	View                   HandoffExecution
	Data                   handoffData
	Actor, Expected, Token string
	Revision               int64
	Until, RefreshTo       *time.Time
}

func handoffJSON(v any) []byte { b, _ := json.Marshal(v); return b }
func handoffAudit(ctx context.Context, tx pgx.Tx, id, actor, action string, detail any) error {
	_, e := tx.Exec(ctx, `INSERT INTO onboarding_cutover_audit(execution_id,actor_id,action,detail) VALUES($1::uuid,$2::uuid,$3,$4::jsonb)`, id, actor, action, handoffJSON(detail))
	return e
}
func readHandoffTx(ctx context.Context, tx pgx.Tx, id string, lock bool) (handoffRecord, error) {
	var r handoffRecord
	var data []byte
	var applied *time.Time
	q := `SELECT id::text,session_id::text,shop_id::text,preview_id::text,actor_id::text,phase,status,safe_reason,revision,window_from,window_to,core_applied_at,expected_rows_hash,data,COALESCE(lease_token::text,''),lease_until,refresh_to FROM onboarding_cutover_executions WHERE id=$1::uuid`
	if lock {
		q += " FOR UPDATE"
	}
	e := tx.QueryRow(ctx, q, id).Scan(&r.View.ID, &r.View.SessionID, &r.View.ShopID, &r.View.PreviewID, &r.Actor, &r.View.Phase, &r.View.Status, &r.View.Reason, &r.Revision, &r.View.WindowFrom, &r.View.WindowTo, &applied, &r.Expected, &data, &r.Token, &r.Until, &r.RefreshTo)
	if errors.Is(e, pgx.ErrNoRows) {
		return r, ErrSessionNotFound
	}
	if e != nil {
		return r, e
	}
	if e = json.Unmarshal(data, &r.Data); e != nil {
		return r, e
	}
	r.View.CoreApplied = applied != nil
	r.View.Revision = strconv.FormatInt(r.Revision, 10)
	r.View.Steps = []HandoffStep{}
	rows, e := tx.Query(ctx, `SELECT listing_id::text,phase,target_quantity,observed_quantity,status,attempts FROM onboarding_cutover_steps WHERE execution_id=$1::uuid ORDER BY phase,listing_id`, id)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		var s HandoffStep
		if e = rows.Scan(&s.ListingID, &s.Phase, &s.Target, &s.Observed, &s.Status, &s.Attempts); e != nil {
			return r, e
		}
		r.View.Steps = append(r.View.Steps, s)
	}
	return r, rows.Err()
}
func (s *HandoffService) authority(ctx context.Context, tx pgx.Tx, actor, session, shop string) error {
	_, _, e := NewCutoverService(s.pool).cutoverSession(ctx, tx, actor, session, shop)
	return e
}
func (s *HandoffService) prepare(ctx context.Context, tx pgx.Tx, actor, session string, in HandoffConfirmInput) (handoffData, error) {
	var d handoffData
	if !validActorShop(actor, in.ShopID) || !sessionUUID.MatchString(in.PreviewID) || !sessionDigest.MatchString(in.Digest) || len(in.VariantIDs) < 1 || len(in.VariantIDs) > 100 || !in.ControlAllBudgetListings || !in.ConfirmCoreEffects || !in.ConfirmOpenOrders {
		return d, ErrSessionInvalid
	}
	se, now, e := NewCutoverService(s.pool).cutoverSession(ctx, tx, actor, session, in.ShopID)
	if e != nil {
		return d, e
	}
	if se.Revision != in.ExpectedRevision {
		return d, ErrSessionStale
	}
	var doc, input []byte
	e = tx.QueryRow(ctx, `SELECT preview,input FROM onboarding_cutover_previews WHERE id=$1::uuid AND session_id=$2::uuid AND shop_id=$3::uuid AND actor_id=$4::uuid`, in.PreviewID, session, in.ShopID, actor).Scan(&doc, &input)
	if errors.Is(e, pgx.ErrNoRows) {
		return d, ErrSessionNotFound
	}
	if e != nil {
		return d, e
	}
	var p CutoverPreview
	if e = json.Unmarshal(doc, &p); e != nil {
		return d, e
	}
	if p.Digest != in.Digest || !now.Before(p.ExpiresAt) || p.SessionRevision != se.Revision {
		return d, ErrSessionStale
	}
	if in.WindowFrom.Before(now.Add(-time.Minute)) || in.WindowFrom.After(now.Add(time.Minute)) || !in.WindowTo.After(now) || !in.WindowTo.After(in.WindowFrom) || in.WindowTo.After(p.ExpiresAt) || in.WindowTo.Sub(in.WindowFrom) > 10*time.Minute {
		return d, ErrSessionInvalid
	}
	if e = json.Unmarshal(input, &d.Input); e != nil {
		return d, e
	}
	current, e := loadCutover(ctx, tx, session, d.Input, now)
	if e != nil {
		return d, e
	}
	if current.Proof != p.ProofDigest {
		return d, ErrSessionStale
	}
	selected, zeros := map[string]bool{}, map[string]bool{}
	for _, id := range in.VariantIDs {
		if !sessionUUID.MatchString(id) || selected[id] {
			return d, ErrSessionInvalid
		}
		selected[id] = true
	}
	for _, id := range in.TikiZeroListingIDs {
		if !sessionUUID.MatchString(id) || zeros[id] {
			return d, ErrSessionInvalid
		}
		zeros[id] = true
	}
	d.Rows = []CutoverRow{}
	d.CoreProof = map[string]string{}
	d.InventoryBindings = map[string]HandoffInventoryBinding{}
	d.SourceCycles = map[string]int64{}
	d.InitialObserved = map[string]int64{}
	channels := map[string]bool{}
	usedZero := map[string]bool{}
	for _, row := range current.Rows {
		if !selected[row.VariantID] {
			continue
		}
		if !row.Reviewable {
			return d, ErrSessionStale
		}
		d.Rows = append(d.Rows, row)
		cp, err := handoffCoreProof(ctx, tx, row.VariantID)
		if err != nil {
			return d, err
		}
		d.CoreProof[row.VariantID] = cp
		for _, t := range row.Targets {
			channels[t.ChannelID] = true
			if t.Observed == nil {
				return d, ErrSessionStale
			}
			d.InitialObserved[t.ListingID] = *t.Observed
			binding, err := handoffInventoryBinding(ctx, tx, t)
			if err != nil {
				return d, err
			}
			d.InventoryBindings[t.ListingID] = binding
			if t.InWriteScope {
				var approved bool
				e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_catalog_identities i WHERE i.listing_id=$1::uuid AND i.variant_id=$2::uuid AND i.external_product_id=$3 AND i.external_variant_id=$4 AND i.external_sku=$5) OR EXISTS(SELECT 1 FROM onboarding_legacy_write_grants g WHERE g.listing_id=$1::uuid AND g.variant_id=$2::uuid AND g.external_product_id=$3 AND g.external_variant_id=$4 AND g.external_sku=$5)`, t.ListingID, row.VariantID, t.ProductID, t.VariantID, t.SKU).Scan(&approved)
				if e != nil {
					return d, e
				}
				if !approved {
					return d, ErrSessionForbidden
				}
				if t.Platform == "tiki" {
					if !s.AllowTikiImport {
						return d, &handoffBlocked{"TIKI_ORDER_IMPORT_DISABLED"}
					}
					if !zeros[t.ListingID] {
						return d, ErrSessionInvalid
					}
					usedZero[t.ListingID] = true
				}
			}
		}
	}
	if len(d.Rows) != len(selected) || len(usedZero) != len(zeros) {
		return d, ErrSessionInvalid
	}
	if s.CheckTargets != nil {
		if e = s.CheckTargets(handoffTargets(d)); e != nil {
			return d, e
		}
		for _, row := range d.Rows {
			var active bool
			if e = tx.QueryRow(ctx, `SELECT v.is_active AND p.is_active AND p.status='active' FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=$1`, row.VariantID).Scan(&active); e != nil {
				return d, e
			}
			if !active {
				return d, &handoffBlocked{"CORE_VARIANT_INACTIVE"}
			}
		}
	}
	counts := []CutoverCount{}
	targets := []CutoverTargetInput{}
	for _, c := range d.Input.Counts {
		if selected[c.VariantID] {
			counts = append(counts, c)
		}
	}
	targetIDs := map[string]bool{}
	for _, r := range d.Rows {
		for _, t := range r.Targets {
			if t.InWriteScope {
				targetIDs[t.ListingID] = true
			}
		}
	}
	for _, t := range d.Input.Targets {
		if targetIDs[t.ListingID] {
			targets = append(targets, t)
		}
	}
	d.Input.Counts = counts
	d.Input.Targets = targets
	ids := []string{}
	for id := range channels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		var scopeID string
		for _, src := range current.Sources {
			if src.ChannelID == id {
				scopeID = src.ScopeID
			}
		}
		var rs ReadScope
		e = tx.QueryRow(ctx, `SELECT sc.session_id::text,sc.id::text,sc.shop_id::text,sc.channel_id::text,c.code,c.environment,sc.connection_generation,sc.identity_hash,se.revision,se.orders_from-interval '5 minutes',se.orders_to FROM onboarding_scopes sc JOIN onboarding_sessions se ON se.id=sc.session_id JOIN channels c ON c.id=sc.channel_id WHERE sc.id=$1::uuid`, scopeID).Scan(&rs.SessionID, &rs.ScopeID, &rs.ShopID, &rs.ChannelID, &rs.Platform, &rs.Environment, &rs.Generation, &rs.IdentityHash, &rs.SessionRevision, &rs.From, &rs.To)
		if e != nil {
			return d, e
		}
		for _, src := range current.Sources {
			if src.ChannelID == id {
				rs.AccountKey = src.AccountKey
			}
		}
		d.Sources = append(d.Sources, rs)
	}
	if _, e = s.orderGroups(ctx, tx, d); e != nil {
		return d, e
	}
	if e = handoffHardRules(ctx, tx, d); e != nil {
		return d, e
	}
	// Core commands and other stock writers acquire balances in UUID order.
	// Preserve that order independently of the browser's selected SKU order.
	sort.Slice(d.Rows, func(i, j int) bool { return d.Rows[i].VariantID < d.Rows[j].VariantID })
	sort.Slice(d.Input.Counts, func(i, j int) bool { return d.Input.Counts[i].VariantID < d.Input.Counts[j].VariantID })
	return d, nil
}

// Re-run trusted hard rules against current Core data and the exact source
// snapshots; missing optional evidence never overrides a human verification,
// while a newly known hard conflict always requires review again.
func handoffHardRules(ctx context.Context, tx pgx.Tx, d handoffData) error {
	for _, row := range d.Rows {
		core, e := loadReviewNode(ctx, tx, "", d.Input.ShopID, 0, ReviewTarget{"core", row.VariantID})
		if e != nil {
			return e
		}
		rules := []Snapshot{core.Rule}
		for _, target := range row.Targets {
			var source ReadScope
			for _, s := range d.Sources {
				if s.ChannelID == target.ChannelID {
					source = s
				}
			}
			n, e := loadReviewNode(ctx, tx, source.SessionID, source.ShopID, source.SessionRevision, ReviewTarget{"snapshot", target.SnapshotID})
			if e != nil {
				return e
			}
			rules = append(rules, n.Rule)
		}
		result, e := CompareGroup(rules, nil)
		if e != nil {
			return e
		}
		if result.HardConflict {
			return &handoffBlocked{"CATALOG_HARD_CONFLICT"}
		}
	}
	return nil
}
func claimHandoffVariants(ctx context.Context, tx pgx.Tx, id string, d handoffData) error {
	for _, r := range d.Rows {
		_, e := tx.Exec(ctx, `INSERT INTO onboarding_cutover_variant_claims(variant_id,execution_id) VALUES($1::uuid,$2::uuid) ON CONFLICT(variant_id) DO UPDATE SET execution_id=excluded.execution_id WHERE onboarding_cutover_variant_claims.execution_id=excluded.execution_id`, r.VariantID, id)
		if e != nil {
			return e
		}
		var own bool
		if e = tx.QueryRow(ctx, `SELECT execution_id=$2::uuid FROM onboarding_cutover_variant_claims WHERE variant_id=$1::uuid`, r.VariantID, id).Scan(&own); e != nil {
			return e
		}
		if !own {
			return ErrSessionConflict
		}
		for _, t := range r.Targets {
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_cutover_write_fences(channel_id,variant_id,execution_id) VALUES($1::uuid,$2::uuid,$3::uuid) ON CONFLICT(channel_id,variant_id) DO NOTHING`, t.ChannelID, r.VariantID, id)
			if e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *HandoffService) ConfirmHandoff(ctx context.Context, actor, session, key string, in HandoffConfirmInput) (HandoffExecution, error) {
	var out HandoffExecution
	if s == nil || s.pool == nil {
		return out, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(session) || !sessionKey.MatchString(key) {
		return out, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if e = s.authority(ctx, tx, actor, session, in.ShopID); e != nil {
		return out, e
	}
	_, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "handoff:"+in.ShopID)
	if e != nil {
		return out, e
	}
	var id, digest string
	e = tx.QueryRow(ctx, `SELECT id::text,request_digest FROM onboarding_cutover_executions WHERE session_id=$1::uuid AND actor_id=$2::uuid AND request_key=$3`, session, actor, key).Scan(&id, &digest)
	if e == nil {
		if digest != sessionHash(in) {
			return out, ErrSessionConflict
		}
		r, e := readHandoffTx(ctx, tx, id, false)
		if e != nil {
			return out, e
		}
		r.View.Repeated = true
		return r.View, tx.Commit(ctx)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	d, e := s.prepare(ctx, tx, actor, session, in)
	if e != nil {
		return out, e
	}
	id = newSessionID()
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_cutover_executions(id,session_id,shop_id,actor_id,preview_id,request_key,request_digest,request,data,expected_rows_hash,window_from,window_to,available_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8,$9,$10,$11,$12,GREATEST($11,clock_timestamp()))`, id, session, in.ShopID, actor, in.PreviewID, key, sessionHash(in), handoffJSON(in), handoffJSON(d), sessionHash(d.Rows), in.WindowFrom, in.WindowTo)
	if e != nil {
		return out, sessionDBError(e)
	}
	if e = claimHandoffVariants(ctx, tx, id, d); e != nil {
		return out, e
	}
	if e = handoffAudit(ctx, tx, id, actor, "CONFIRMED", in); e != nil {
		return out, e
	}
	r, e := readHandoffTx(ctx, tx, id, false)
	if e != nil {
		return out, e
	}
	return r.View, tx.Commit(ctx)
}
func (s *HandoffService) ReadHandoff(ctx context.Context, actor, session, id, shop string) (HandoffExecution, error) {
	var out HandoffExecution
	if s == nil || s.pool == nil {
		return out, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(id) || !sessionUUID.MatchString(session) {
		return out, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if e = s.authority(ctx, tx, actor, session, shop); e != nil {
		return out, e
	}
	r, e := readHandoffTx(ctx, tx, id, false)
	if e != nil {
		return out, e
	}
	if r.Actor != actor || r.View.ShopID != shop || r.View.SessionID != session {
		return out, ErrSessionNotFound
	}
	return r.View, tx.Commit(ctx)
}
func (s *HandoffService) ResumeHandoff(ctx context.Context, actor, session, id string, in HandoffResumeInput) (HandoffExecution, error) {
	var out HandoffExecution
	if s == nil || s.pool == nil {
		return out, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(id) || !sessionUUID.MatchString(session) {
		return out, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if e = s.authority(ctx, tx, actor, session, in.ShopID); e != nil {
		return out, e
	}
	r, e := readHandoffTx(ctx, tx, id, true)
	if e != nil {
		return out, e
	}
	if r.Actor != actor || r.View.ShopID != in.ShopID || r.View.SessionID != session {
		return out, ErrSessionNotFound
	}
	if r.View.Revision != in.ExpectedExecutionRevision {
		return out, ErrSessionStale
	}
	if r.View.Status != "PARTIAL" && r.View.Status != "BLOCKED" {
		return out, ErrSessionConflict
	}
	var now time.Time
	if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
		return out, e
	}
	if in.Reconfirm != nil {
		d, err := s.prepare(ctx, tx, actor, session, *in.Reconfirm)
		if err != nil {
			return out, err
		}
		if !sameHandoffIdentity(r.Data, d) {
			return out, ErrSessionConflict
		}
		if r.View.CoreApplied {
			for _, row := range d.Rows {
				if !row.Managed || row.Unreflected != 0 {
					return out, ErrSessionStale
				}
			}
		}
		// A fresh approval may replace a partial plan after a write whose reply
		// was lost. Preserve only quantities this same execution actually sent or
		// independently verified. They are admissible readback states, never
		// assumed stock or a permission to repeat the old command.
		d.RecoveryObserved = r.Data.RecoveryObserved
		if d.RecoveryObserved == nil {
			d.RecoveryObserved = map[string][]int64{}
		}
		steps, err := tx.Query(ctx, `SELECT listing_id::text,target_quantity FROM onboarding_cutover_steps WHERE execution_id=$1::uuid AND (attempts>0 OR status='VERIFIED')`, id)
		if err != nil {
			return out, err
		}
		for steps.Next() {
			var listing string
			var q int64
			if err = steps.Scan(&listing, &q); err != nil {
				steps.Close()
				return out, err
			}
			d.RecoveryObserved[listing] = append(d.RecoveryObserved[listing], q)
		}
		err = steps.Err()
		steps.Close()
		if err != nil {
			return out, err
		}
		r.Data = d
		r.Expected = sessionHash(d.Rows)
		r.View.PreviewID = in.Reconfirm.PreviewID
		r.View.WindowFrom = in.Reconfirm.WindowFrom
		r.View.WindowTo = in.Reconfirm.WindowTo
		r.View.Phase = "QUIESCE"
	} else if !now.Before(r.View.WindowTo) {
		return out, ErrSessionExpired
	}
	if e = claimHandoffVariants(ctx, tx, id, r.Data); e != nil {
		return out, e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET status='QUEUED',phase=$2,data=$3,preview_id=$4::uuid,expected_rows_hash=$5,window_from=$6,window_to=$7,lease_token=NULL,lease_until=NULL,safe_reason='',revision=revision+1,available_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, id, r.View.Phase, handoffJSON(r.Data), r.View.PreviewID, r.Expected, r.View.WindowFrom, r.View.WindowTo)
	if e != nil {
		return out, e
	}
	if in.Reconfirm != nil {
		if _, e = tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET refresh_to=NULL WHERE id=$1::uuid`, id); e != nil {
			return out, e
		}
		var oldSteps []byte
		if e = tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(s)),'[]') FROM onboarding_cutover_steps s WHERE execution_id=$1::uuid`, id).Scan(&oldSteps); e != nil {
			return out, e
		}
		if e = handoffAudit(ctx, tx, id, actor, "REPLACED_STEPS", json.RawMessage(oldSteps)); e != nil {
			return out, e
		}
		if _, e = tx.Exec(ctx, `DELETE FROM onboarding_cutover_steps WHERE execution_id=$1::uuid`, id); e != nil {
			return out, e
		}
	}
	if e = handoffAudit(ctx, tx, id, actor, "RESUMED", in); e != nil {
		return out, e
	}
	r, e = readHandoffTx(ctx, tx, id, false)
	if e != nil {
		return out, e
	}
	return r.View, tx.Commit(ctx)
}
func sameHandoffIdentity(a, b handoffData) bool {
	key := func(d handoffData) string {
		rows := []any{}
		for _, r := range d.Rows {
			targets := []any{}
			for _, t := range r.Targets {
				targets = append(targets, []any{t.ListingID, t.ChannelID, t.ProductID, t.VariantID, t.SKU, t.AccountKey, t.InWriteScope})
			}
			rows = append(rows, []any{r.VariantID, targets})
		}
		return sessionHash(rows)
	}
	return key(a) == key(b)
}
