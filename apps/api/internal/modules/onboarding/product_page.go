package onboarding

import (
	"context"
	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type catalogRow struct {
	Lines    [][]string `json:"lines"`
	Status   string     `json:"status"`
	Decision string     `json:"decision,omitempty"`
}
type productPage struct {
	Rows     []catalogRow `json:"rows"`
	Count    int          `json:"count"`
	Total    int          `json:"total"`
	Listings int          `json:"listings"`
	Page     int          `json:"page"`
}

func (h ReviewHandler) ProductPage(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	s, ok := h.Service.(*ReviewService)
	if !ok {
		reviewHTTPError(w, ErrSessionUnavailable)
		return
	}
	q := r.URL.Query()
	page, e := strconv.Atoi(q.Get("page"))
	if e != nil || page < 1 || len(q.Get("q")) > 1024 {
		reviewHTTPError(w, ErrSessionInvalid)
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := s.productPage(ctx, p.ID, chi.URLParam(r, "sessionID"), ReviewScopeInput{q.Get("shop_id"), q.Get("session_revision"), q.Get("review_revision")}, page, q.Get("q"), q.Get("status"), q.Get("version"))
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (s *ReviewService) productPage(ctx context.Context, actor, id string, scope ReviewScopeInput, page int, query, status, version string) (out productPage, e error) {
	tx, ep, e := s.tx(ctx, actor, id, scope.ShopID, false)
	if e != nil {
		return
	}
	defer rollbackSession(tx)
	if e = checkReviewEpoch(ep, scope); e != nil {
		return
	}
	g, e := readGrouping(ctx, tx, id, scope.ShopID, ep.session)
	if e != nil {
		return
	}
	if g == nil || version == "" || g.Version != version {
		return out, ErrSessionStale
	}
	rows, e := tx.Query(ctx, `SELECT v.id::text,concat_ws(' ',v.normalized->>'title',v.original_sku),v.original_sku FROM onboarding_scopes os JOIN onboarding_variant_snapshots v ON v.run_id=os.current_source_run_id WHERE os.session_id=$1`, id)
	if e != nil {
		return
	}
	defer rows.Close()
	labels := map[string]string{}
	empty := map[string]bool{}
	for rows.Next() {
		var k, label, sku string
		if e = rows.Scan(&k, &label, &sku); e != nil {
			return
		}
		labels[k] = strings.ToLower(label)
		empty[k] = strings.TrimSpace(sku) == ""
	}
	if e = rows.Err(); e != nil {
		return
	}
	out.Listings = len(labels)
	used := map[string]bool{}
	items := []catalogRow{}
	draft, e := tx.Query(ctx, `SELECT id::text,status,payload FROM onboarding_review_decisions WHERE session_id=$1 AND session_revision=$2 AND status<>'SUPERSEDED' ORDER BY created_at DESC,id`, id, ep.session)
	if e != nil {
		return
	}
	defer draft.Close()
	for draft.Next() {
		var k, state string
		var d ReviewDecisionInput
		if e = draft.Scan(&k, &state, &d); e != nil {
			return
		}
		row := catalogRow{Decision: k, Status: "skipped"}
		for _, choice := range d.Choices {
			if choice.Kind != "skip" {
				row.Status = "review"
				if state == "APPROVED" {
					row.Status = "approved"
				}
			}
			ids := choice.Members
			if choice.Target != nil && choice.Target.Kind == "snapshot" && !contains(ids, choice.Target.ID) {
				ids = append(ids, choice.Target.ID)
			}
			for _, m := range ids {
				used[m] = true
				if choice.MetadataOverride != nil && choice.MetadataOverride.Name != nil {
					labels[m] += " " + strings.ToLower(*choice.MetadataOverride.Name)
				}
			}
			row.Lines = append(row.Lines, ids)
		}
		items = append(items, row)
	}
	if e = draft.Err(); e != nil {
		return
	}
	if e = tx.Commit(ctx); e != nil {
		return
	}
	for _, family := range g.Families {
		row := catalogRow{Status: "no_match"}
		paired, uncertain := false, false
		for _, line := range family {
			var left []string
			for _, m := range line {
				if !used[m] {
					left = append(left, m)
					used[m] = true
				}
			}
			if len(left) == 0 {
				continue
			}
			if len(left) > 1 {
				paired = true
			} else if len(g.Options[left[0]]) > 0 {
				uncertain = true
			}
			row.Lines = append(row.Lines, left)
		}
		if len(row.Lines) == 0 {
			continue
		}
		if paired {
			row.Status = "suggested"
		}
		if uncertain || g.State == "partial" {
			row.Status = "review"
		}
		items = append(items, row)
	}
	for _, m := range append(g.Existing, g.Check...) {
		if !used[m] {
			state := "possible"
			if empty[m] {
				state = "conflict"
			}
			items = append(items, catalogRow{Status: state, Lines: [][]string{{m}}})
			used[m] = true
		}
	}
	if len(used) != len(labels) {
		return out, ErrReviewEvidence
	}
	order := func(r catalogRow) int {
		if r.Decision != "" {
			return 0
		}
		switch r.Status {
		case "suggested":
			return 1
		case "review":
			return 2
		case "no_match":
			return 3
		}
		return 4
	}
	sort.SliceStable(items, func(i, j int) bool { return order(items[i]) < order(items[j]) })
	out.Total = len(items)
	query = strings.ToLower(strings.TrimSpace(query))
	matches := []catalogRow{}
	for _, r := range items {
		if status != "" && status != "all" && status != r.Status {
			continue
		}
		hit := query == ""
		for _, line := range r.Lines {
			for _, m := range line {
				if strings.Contains(labels[m], query) {
					hit = true
				}
			}
		}
		if hit {
			matches = append(matches, r)
		}
	}
	out.Count = len(matches)
	out.Page = min(page, max(1, (len(matches)+15)/16))
	start := (out.Page - 1) * 16
	out.Rows = matches[start:min(start+16, len(matches))]
	return
}
