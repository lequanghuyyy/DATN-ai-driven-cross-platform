package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStockModeApprovalScope(t *testing.T) {
	now := time.Date(2026, 12, 21, 8, 5, 0, 0, vnZone)
	cutoff := skuCutoff(now)
	pick := StockModeSelection{VariantID: "10000000-0000-4000-8000-00000000000a", DecisionID: "20000000-0000-4000-8000-00000000000b",
		UpdatedAt: "2026-12-21T01:02:03.123456Z", CurrentMode: StockModeSplit, RecommendedMode: StockModeShared}
	approval := StockModeApproval{PeriodStart: cutoff.UTC(), Items: []StockModeSelection{pick}}
	if err := approval.validate(now); err != nil {
		t.Fatal(err)
	}
	for _, moment := range []time.Time{cutoff.Add(-time.Nanosecond), cutoff.Add(24 * time.Hour)} {
		if err := approval.validate(moment); !errors.Is(err, ErrSKUStale) {
			t.Fatalf("wrong day %v: %v", moment, err)
		}
	}
	resplit := pick
	resplit.RecommendedMode = StockModeSplit
	batch := StockModeApproval{PeriodStart: cutoff, Items: []StockModeSelection{resplit}}
	if err := batch.validate(now); err != nil {
		t.Fatalf("split quota approval: %v", err)
	}
	row := StockModeItem{ID: resplit.DecisionID, VariantID: resplit.VariantID, UpdatedAt: resplit.UpdatedAt,
		CurrentMode: StockModeSplit, RecommendedMode: StockModeSplit, Reason: StockModeReasonRule}
	if resplit.matches(row) {
		t.Fatal("same mode without a stored resplit must not be approved")
	}
	row.Resplit = true
	if !resplit.matches(row) {
		t.Fatal("stored resplit was refused")
	}
	for _, mutate := range []func(*StockModeSelection){
		func(p *StockModeSelection) { p.DecisionID = "" },
		func(p *StockModeSelection) { p.VariantID = "bad" },
		func(p *StockModeSelection) { p.UpdatedAt = "2026-12-21" },
		func(p *StockModeSelection) { p.CurrentMode = "other" },
		func(p *StockModeSelection) { p.CurrentMode = StockModeShared },
	} {
		candidate := pick
		mutate(&candidate)
		bad := StockModeApproval{PeriodStart: cutoff, Items: []StockModeSelection{candidate}}
		if !errors.Is(bad.validate(now), ErrValidation) {
			t.Fatalf("accepted invalid row: %+v", candidate)
		}
	}
	for _, duplicate := range []StockModeSelection{
		{VariantID: strings.ToUpper(pick.VariantID), DecisionID: pick.VariantID, UpdatedAt: pick.UpdatedAt, CurrentMode: pick.CurrentMode, RecommendedMode: pick.RecommendedMode},
		{VariantID: pick.DecisionID, DecisionID: strings.ToUpper(pick.DecisionID), UpdatedAt: pick.UpdatedAt, CurrentMode: pick.CurrentMode, RecommendedMode: pick.RecommendedMode},
	} {
		bad := StockModeApproval{PeriodStart: cutoff, Items: []StockModeSelection{pick, duplicate}}
		if !errors.Is(bad.validate(now), ErrValidation) {
			t.Fatal("duplicate SKU or decision accepted")
		}
	}
	if !(pick.matches(StockModeItem{ID: pick.DecisionID, VariantID: pick.VariantID, CurrentMode: pick.CurrentMode,
		RecommendedMode: pick.RecommendedMode, UpdatedAt: pick.UpdatedAt, Reason: StockModeReasonRule})) {
		t.Fatal("valid snapshot not recognized")
	}
}

func TestStockModeApprovalBodyLimits(t *testing.T) {
	now := time.Now()
	a := StockModeApproval{PeriodStart: skuCutoff(now)}
	for i := 0; i < stockModeApplyBatch; i++ {
		a.Items = append(a.Items, StockModeSelection{
			VariantID: fmt.Sprintf("10000000-0000-4000-8000-%012d", i), DecisionID: fmt.Sprintf("20000000-0000-4000-8000-%012d", i),
			UpdatedAt: "2026-12-21T01:02:03.123456Z", CurrentMode: StockModeSplit, RecommendedMode: StockModeShared,
		})
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	read := func(body string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/apply-selected", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		var got StockModeApproval
		ok := readStockModeApproval(rec, req, &got)
		if rec.Code != want || ok != (want == 200) {
			t.Fatalf("got %d, want %d", rec.Code, want)
		}
		if ok && (got.validate(now) != nil || len(got.Items) != stockModeApplyBatch) {
			t.Fatal("full batch truncated or invalid")
		}
	}
	read(string(raw), 200)
	read(strings.Repeat(" ", 65<<10), 413)
	read(strings.Replace(string(raw), "variant_id", "unrecognized", 1), 400)
	read(`{"items":[],"items":[]}`, 400)
	a.Items = append(a.Items, a.Items[0])
	if !errors.Is(a.validate(now), ErrValidation) {
		t.Fatal("accepted more than 200 rows")
	}
	a.Items = nil
	if !errors.Is(a.validate(now), ErrValidation) {
		t.Fatal("accepted empty selection")
	}
}
