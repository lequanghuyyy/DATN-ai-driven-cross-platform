package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type GroupingResult struct {
	Version  string              `json:"version,omitempty"`
	Families [][][]string        `json:"families,omitempty"`
	State    string              `json:"state"`
	Progress int                 `json:"progress"`
	Total    int                 `json:"total"`
	Lines    [][]string          `json:"lines,omitempty"`
	Existing []string            `json:"existing,omitempty"`
	Check    []string            `json:"check,omitempty"`
	Options  map[string][]string `json:"options,omitempty"`
}
type groupingCommand struct {
	ReviewScopeInput
	Action string `json:"action"`
}

func (h ReviewHandler) Grouping(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var in groupingCommand
	if !reviewObject(w, r, &in) {
		return
	}
	s, ok := h.Service.(*ReviewService)
	if !ok {
		reviewHTTPError(w, ErrSessionUnavailable)
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := s.groupCommand(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (s *ReviewService) groupCommand(ctx context.Context, actor, id, key string, in groupingCommand) (out GroupingResult, e error) {
	tx, epoch, e := s.tx(ctx, actor, id, in.ShopID, true)
	if e != nil {
		return
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, id, key, "grouping", in, &out)
	if e != nil || replay {
		return
	}
	if e = checkReviewEpoch(epoch, in.ReviewScopeInput); e != nil {
		return
	}
	switch in.Action {
	case "start":
		out.State = "waiting"
		var updated string
		e = tx.QueryRow(ctx, `INSERT INTO onboarding_grouping_runs AS g(session_id,actor_id,revision) VALUES($1,$2,$3)
 ON CONFLICT(session_id) DO UPDATE SET state='waiting',actor_id=$2,revision=$3,token=NULL,lease_until=NULL,result=NULL,progress=0,total=0,
 checkpoint=CASE WHEN g.revision=$3 AND g.state IN ('cancelled','failed','partial') THEN g.checkpoint ELSE '{}' END
 WHERE g.revision<>$3 OR g.state IN ('cancelled','failed','partial') RETURNING state`, id, actor, epoch.session).Scan(&updated)
	case "cancel":
		e = tx.QueryRow(ctx, `UPDATE onboarding_grouping_runs SET state='cancelled',token=NULL WHERE session_id=$1 AND revision=$2 AND state IN ('waiting','running') RETURNING state`, id, epoch.session).Scan(&out.State)
	default:
		return out, ErrSessionInvalid
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionConflict
	}
	if e != nil {
		return
	}
	if e = saveReviewCommand(ctx, tx, actor, id, key, "grouping", in, out); e != nil {
		return
	}
	if e = reviewAudit(ctx, tx, actor, id, in.ReviewRevision, "GROUPING_"+strings.ToUpper(in.Action), []string{}, out); e != nil {
		return
	}
	return out, tx.Commit(ctx)
}
func checkGroupSources(ctx context.Context, tx pgx.Tx, id, shop string, rev int64) error {
	rows, e := tx.Query(ctx, `SELECT os.channel_id::text,os.connection_generation,os.identity_hash,os.shop_identity,coalesce(r.catalog_complete AND r.session_revision=$2,false)
 FROM onboarding_scopes os LEFT JOIN onboarding_source_runs r ON r.id=os.current_source_run_id WHERE os.session_id=$1 AND os.released_at IS NULL`, id, rev)
	if e != nil {
		return e
	}
	defer rows.Close()
	var conns []connectionSnapshot
	for rows.Next() {
		var c connectionSnapshot
		var complete bool
		if e = rows.Scan(&c.ChannelID, &c.Generation, &c.Hash, &c.Identity, &complete); e != nil {
			return e
		}
		if !complete {
			return ErrReviewEvidence
		}
		conns = append(conns, c)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if len(conns) == 0 {
		return ErrSessionStale
	}
	for _, c := range conns {
		v, e := captureConnection(ctx, tx, shop, c.ChannelID)
		if e != nil {
			return e
		}
		if v.Generation != c.Generation || v.Hash != c.Hash || v.Identity != c.Identity {
			return ErrConnectionChanged
		}
	}
	return nil
}
func readGrouping(ctx context.Context, tx pgx.Tx, id, shop string, rev int64) (*GroupingResult, error) {
	var out GroupingResult
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT state,progress,total,result FROM onboarding_grouping_runs WHERE session_id=$1 AND revision=$2`, id, rev).Scan(&out.State, &out.Progress, &out.Total, &raw)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if raw != nil {
		if e = checkGroupSources(ctx, tx, id, shop, rev); e != nil {
			return nil, e
		}
		out.Version = sessionHash(json.RawMessage(raw))
		if e = json.Unmarshal(raw, &out); e != nil {
			return nil, e
		}
	}
	return &out, nil
}

type groupJob struct {
	id, shop, actor, token string
	rev                    int64
	saved                  map[string][]ReviewCandidate
}

func (s *ReviewService) RunGrouping(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			j := groupJob{token: newSessionID()}
			e := s.pool.QueryRow(ctx, `WITH pick AS (SELECT g.session_id,s.shop_id FROM onboarding_grouping_runs g JOIN onboarding_sessions s ON s.id=g.session_id AND s.revision=g.revision
 WHERE (g.state='waiting' OR g.state='running' AND g.lease_until<clock_timestamp()) AND s.status<>'CANCELLED' AND s.expires_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM onboarding_scopes os LEFT JOIN onboarding_source_runs r ON os.current_source_run_id=r.id WHERE os.session_id=s.id AND (os.released_at IS NOT NULL OR r.catalog_complete IS NOT TRUE OR r.session_revision<>s.revision))
 ORDER BY s.created_at LIMIT 1 FOR UPDATE OF g SKIP LOCKED)
 UPDATE onboarding_grouping_runs g SET state='running',token=$1,lease_until=clock_timestamp()+interval '60 seconds' FROM pick WHERE pick.session_id=g.session_id RETURNING g.session_id::text,pick.shop_id::text,g.actor_id::text,g.revision,g.checkpoint`, j.token).Scan(&j.id, &j.shop, &j.actor, &j.rev, &j.saved)
			if e != nil {
				continue
			}
			if e = s.processGrouping(ctx, j); e != nil {
				_, _ = s.pool.Exec(ctx, `UPDATE onboarding_grouping_runs SET state='failed',token=NULL WHERE session_id=$1 AND token=$2`, j.id, j.token)
			}
		}
	}
}

func (s *ReviewService) groupNodes(ctx context.Context, j groupJob) ([]reviewNode, GroupingResult, error) {
	var out GroupingResult
	tx, ep, e := s.tx(ctx, j.actor, j.id, j.shop, true)
	if e != nil {
		return nil, out, e
	}
	defer rollbackSession(tx)
	if ep.session != j.rev {
		return nil, out, ErrSessionStale
	}
	if e = checkGroupSources(ctx, tx, j.id, j.shop, j.rev); e != nil {
		return nil, out, e
	}
	rows, e := tx.Query(ctx, `SELECT v.id::text,v.fingerprint,v.normalized,os.channel_id::text,os.platform,os.connection_generation,
 EXISTS(SELECT FROM channel_listings l WHERE l.channel_id=os.channel_id AND l.external_product_id=v.external_product_id AND l.external_variant_id=v.external_variant_id),
 EXISTS(SELECT FROM product_variants p WHERE p.sku=v.original_sku) OR count(*) OVER(PARTITION BY os.channel_id,v.original_sku)>1
 FROM onboarding_variant_snapshots v JOIN onboarding_scopes os ON os.current_source_run_id=v.run_id WHERE os.session_id=$1 ORDER BY os.channel_id,v.id`, j.id)
	if e != nil {
		return nil, out, e
	}
	defer rows.Close()
	var nodes []reviewNode
	for rows.Next() {
		var n reviewNode
		var v VariantSnapshot
		var existing, collision bool
		if e = rows.Scan(&n.ID, &n.Fingerprint, &v, &n.ChannelID, &n.Platform, &n.Generation, &existing, &collision); e != nil {
			return nil, out, e
		}
		n.Kind = "snapshot"
		n = snapshotNode(n, v)
		if existing {
			out.Existing = append(out.Existing, n.ID)
			continue
		}
		if collision || !newProductListing(n) {
			out.Check = append(out.Check, n.ID)
			continue
		}
		nodes = append(nodes, n)
	}
	if e = rows.Err(); e != nil {
		return nil, out, e
	}
	return nodes, out, tx.Commit(ctx)
}

// Search each account independently. A large catalogue cannot displace
// another account. The smaller side drives the symmetric pair comparison.
type rankTask struct {
	source  reviewNode
	targets []reviewNode
}

func groupingTasks(nodes []reviewNode) []rankTask {
	accounts := map[string][]reviewNode{}
	var keys []string
	terms := map[string][]string{}
	for _, n := range nodes {
		if accounts[n.ChannelID] == nil {
			keys = append(keys, n.ChannelID)
		}
		accounts[n.ChannelID] = append(accounts[n.ChannelID], n)
		terms[n.ID] = strings.Fields(normalizedText(n.Title))
	}
	sort.Strings(keys)
	var tasks []rankTask
	for i, a := range keys {
		for _, b := range keys[i+1:] {
			left, right := accounts[a], accounts[b]
			if len(left) > len(right) {
				left, right = right, left
			}
			for _, source := range left {
				scores := map[string]int{}
				var targets []reviewNode
				for _, n := range right {
					score := 0
					if source.SKU == n.SKU {
						score += 100
					}
					if literalText(source.Title) == literalText(n.Title) {
						score += 80
					}
					for _, term := range terms[n.ID] {
						if len(term) > 1 && contains(terms[source.ID], term) {
							score++
						}
					}
					for _, x := range source.Rule.Attributes {
						field := attributeAliases[normalizedText(x.Name)]
						if field != "gtin" && field != "model" {
							continue
						}
						for _, y := range n.Rule.Attributes {
							if field == attributeAliases[normalizedText(y.Name)] && x.Raw != "" && x.Raw == y.Raw {
								score += 150
							}
						}
					}
					if score == 0 && len(right) > 32 {
						continue
					}
					scores[n.ID] = score
					targets = append(targets, n)
				}
				sort.SliceStable(targets, func(i, j int) bool { return scores[targets[i].ID] > scores[targets[j].ID] })
				if len(targets) > 32 {
					targets = targets[:32]
				}
				// Keep the retrieval budget but encode smaller blocks per request.
				for start := 0; start < len(targets); start += 8 {
					tasks = append(tasks, rankTask{source, targets[start:min(start+8, len(targets))]})
				}
			}
		}
	}
	return tasks
}

func (s *ReviewService) processGrouping(ctx context.Context, j groupJob) error {
	nodes, out, e := s.groupNodes(ctx, j)
	if e != nil {
		return e
	}
	tasks := groupingTasks(nodes)
	out.Total = len(tasks)
	if _, e = s.pool.Exec(ctx, `UPDATE onboarding_grouping_runs SET total=$3 WHERE session_id=$1 AND token=$2`, j.id, j.token, len(tasks)); e != nil {
		return e
	}
	out.State = "ready"
	out.Options = map[string][]string{}
	var pairs []ReviewCandidate
	if j.saved == nil {
		j.saved = map[string][]ReviewCandidate{}
	}
	for i, task := range tasks {
		key := sessionHash([]any{task.source, task.targets})
		edges, ok := j.saved[key]
		if !ok {
			var status string
			for attempt := 0; attempt < 2; attempt++ {
				tx, ep, err := s.tx(ctx, j.actor, j.id, j.shop, true)
				if err != nil {
					return err
				}
				var alive bool
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM onboarding_grouping_runs WHERE session_id=$1 AND token=$2 AND lease_until>clock_timestamp())`, j.id, j.token).Scan(&alive)
				if err == nil {
					err = checkGroupSources(ctx, tx, j.id, j.shop, j.rev)
				}
				rollbackSession(tx)
				if err != nil {
					return err
				}
				if !alive || ep.session != j.rev {
					return ErrSessionStale
				}
				edges, status = s.rank(ctx, j.token, j.shop, j.id, strconv.FormatInt(j.rev, 10), []reviewNode{task.source}, task.targets, "cross_channel")
				if status == "MATCHER_OK" {
					j.saved[key] = edges
					break
				}
				if attempt == 0 {
					time.Sleep(time.Second)
				}
			}
			if status != "MATCHER_OK" {
				out.State = "partial"
			}
		}
		// Keep independent ranked alternatives for each channel, with a global
		// per-account top five below after joining the request chunks.
		pairs = append(pairs, edges...)
		out.Progress = i + 1
		if !ok || i%20 == 0 {
			tag, e := s.pool.Exec(ctx, `UPDATE onboarding_grouping_runs SET progress=$3,total=$4,checkpoint=$5,lease_until=clock_timestamp()+interval '60 seconds' WHERE session_id=$1 AND token=$2 AND lease_until>clock_timestamp()`, j.id, j.token, i+1, len(tasks), j.saved)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return ErrSessionStale
			}
		}
	}
	byID := map[string]reviewNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		a, b := pairs[i], pairs[j]
		if a.Method != b.Method {
			return a.Method == "M2b"
		}
		return a.Score != nil && b.Score != nil && *a.Score > *b.Score
	})
	counts := map[[2]string]int{}
	for _, edge := range pairs {
		if edge.Target != nil {
			a, b := edge.SourceID, edge.Target.ID
			for _, pair := range [][2]string{{a, b}, {b, a}} {
				key := [2]string{pair[0], byID[pair[1]].ChannelID}
				if counts[key] < 5 {
					out.Options[pair[0]] = append(out.Options[pair[0]], pair[1])
					counts[key]++
				}
			}
		}
	}
	for _, g := range catalogGroups(newProductSuggestions(pairs, nodes), nodes) {
		out.Lines = append(out.Lines, g.Members)
	}
	out.Families = productFamilies(nodes, out.Lines)
	tx, ep, e := s.tx(ctx, j.actor, j.id, j.shop, true)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if ep.session != j.rev {
		return ErrSessionStale
	}
	if e = checkGroupSources(ctx, tx, j.id, j.shop, j.rev); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `UPDATE onboarding_grouping_runs SET state=$3,result=$4,token=NULL,checkpoint=CASE WHEN $3='ready' THEN '{}' ELSE checkpoint END WHERE session_id=$1 AND token=$2 AND lease_until>clock_timestamp()`, j.id, j.token, out.State, out)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrSessionStale
	}
	return tx.Commit(ctx)
}
