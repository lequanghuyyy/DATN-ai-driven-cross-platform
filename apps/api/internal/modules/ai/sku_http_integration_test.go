//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// The whole approval path over HTTP, inside the 60-minute window, with Postgres and the real inventory preview.
func TestSKUTransferOverHTTPWithTheRealInventoryPreview(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)
	preview := syncing.NewInventoryResyncService(w.d.Pool, nil)
	s.WithTransferPreviewer(func(ctx context.Context, variantID string, listingIDs []string, source, dest string, qty int64, actor string) (string, any, error) {
		plan, err := preview.PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: variantID, ListingIDs: listingIDs,
			Adjustment: &syncing.AllocationAdjustment{Type: "transfer", SourceListingID: source, DestinationListingID: dest, Quantity: qty}, Interactive: true})
		if err != nil {
			return "", nil, err
		}
		return plan.ID, plan, nil
	})
	userID := "" // the seed has no users; an empty actor is stored as NULL
	h := Handler{Service: s, Timeout: 10 * time.Second}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(rw, req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{ID: userID, Role: auth.RoleAdmin}})))
		})
	})
	r.Post("/p", h.ProposeSKUTransfer)
	r.Get("/p", h.ListSKUTransfers)
	r.Get("/p/{id}", h.GetSKUTransfer)
	r.Post("/p/{id}/reject", h.RejectSKUTransfer)
	r.Post("/p/{id}/preview", h.PreviewSKUTransfer)
	do := func(method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	code, p := do("POST", "/p", `{"variant_id":"`+w.variant+`"}`)
	if code != 200 || p["reference_only"] != false || p["decision"].(map[string]any)["action"] != "transfer" {
		t.Fatalf("propose: %d %v", code, p)
	}
	id := p["id"].(string)
	if p["status"] != "proposed" {
		t.Fatalf("fresh proposal status = %v", p["status"])
	}
	if code, got := do("GET", "/p/"+id, ""); code != 200 || got["status"] != "proposed" {
		t.Fatalf("get: %d %v", code, got)
	}
	code, plan := do("POST", "/p/"+id+"/preview", "")
	if code != 200 {
		t.Fatalf("preview: %d %v", code, plan)
	}
	delta := map[string]float64{}
	for _, it := range plan["items"].([]any) {
		m := it.(map[string]any)
		delta[m["listing_id"].(string)] = m["delta"].(float64)
	}
	if delta[w.lz] != 2 || delta[w.sh] != -2 {
		t.Fatalf("plan deltas = %v, want lazada +2 and shopify −2", delta)
	}
	if code, got := do("GET", "/p/"+id, ""); code != 200 || got["status"] != "previewed" || got["plan_id"] != plan["id"] {
		t.Fatalf("after preview: %d %v", code, got)
	}
	if code, _ := do("POST", "/p/"+id+"/preview", ""); code != 200 {
		t.Fatalf("second preview of the same proposal: %d", code)
	}
	if code, items := do("GET", "/p?variant_id="+w.variant, ""); code != 200 || len(items["items"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, items)
	}
	if code, got := do("POST", "/p/"+id+"/reject", `{"reason":"đổi ý"}`); code != 200 || got["status"] != "rejected" || got["reject_reason"] != "đổi ý" {
		t.Fatalf("reject: %d %v", code, got)
	}
	for name, c := range map[string]int{"reject again": 409, "preview after reject": 409} {
		path := "/p/" + id + "/reject"
		if name == "preview after reject" {
			path = "/p/" + id + "/preview"
		}
		if code, _ := do("POST", path, `{}`); code != c {
			t.Fatalf("%s: %d, want %d", name, code, c)
		}
	}
	if code, _ := do("GET", "/p/not-a-uuid", ""); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
	if code, _ := do("GET", "/p/00000000-0000-4000-8000-000000000000", ""); code != 404 {
		t.Fatalf("unknown id: %d", code)
	}
	if code, _ := do("POST", "/p", `{"variant_id":"x"}`); code != 400 {
		t.Fatalf("bad variant: %d", code)
	}
}
