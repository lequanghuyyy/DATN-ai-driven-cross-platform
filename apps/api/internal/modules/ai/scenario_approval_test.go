package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func TestScenarioExecutionRequiresFourVerifiedListings(t *testing.T) {
	_, v, _ := scenarioFixture(28)
	a := &scenarioApproval{skus: []string{v.SKU}}
	v.verified = true
	for i, env := range []string{"sandbox", "development", "production", "production"} {
		v.Channels[i].Environment = env
	}
	if !a.allowed(v) {
		t.Fatal("valid variant denied")
	}
	for _, edit := range []func(*scenarioVariant){
		func(x *scenarioVariant) { x.SKU = "unlisted" },
		func(x *scenarioVariant) { x.verified = false },
		func(x *scenarioVariant) { x.Virtual = true },
		func(x *scenarioVariant) { x.Budget = 0 },
		func(x *scenarioVariant) { x.Blocked = "pending" },
		func(x *scenarioVariant) { x.Channels = x.Channels[:3] },
		func(x *scenarioVariant) { x.Channels[0].Environment = "production" },
		func(x *scenarioVariant) { x.Channels[1] = x.Channels[2] },
	} {
		x := v
		x.Channels = append([]scenarioLink(nil), v.Channels...)
		edit(&x)
		if a.allowed(x) {
			t.Fatal("ineligible variant", x)
		}
	}
}

func TestScenarioPlanBoundToReviewedResult(t *testing.T) {
	p, v, s := scenarioFixture(28)
	v.Budget = 4
	for i := range v.Channels {
		v.Channels[i].Quota = 4
	}
	s.env.orderDelay = 3600
	model := &scenarioModel{}
	result, err := runScenario(t.Context(), p, v, s, model)
	if err != nil || !actionable(result) || result.Recommendation != StockModeSplit || result.CanApply {
		t.Fatal(err, result.Reason, result.Recommendation)
	}
	body := scenarioPlanRequest{Input: p, ReviewKey: reviewKey(result)}
	req, err := scenarioAllocation(t.Context(), body, v, s, "admin", model)
	if err != nil || req.StockMode != StockModeSplit || !req.StockModeAdvice || !req.Interactive || len(req.ListingIDs) != 4 {
		t.Fatal(err, req)
	}
	var audit scenarioReview
	if json.Unmarshal(req.ScenarioReview, &audit) != nil || audit.Actor != "admin" || audit.Key != body.ReviewKey || audit.Version != v.Version {
		t.Fatal(audit)
	}
	for _, ch := range result.Detail.Channels {
		if req.ReviewedBefore[ch.ListingID] != 4 || req.ReviewedAfter[ch.ListingID] != *ch.QuotaIfSplit || req.Weights[ch.Channel] != *ch.QuotaIfSplit {
			t.Fatal("wrong listing", ch)
		}
	}
	if _, err = scenarioAllocation(t.Context(), body, v, s, "admin", fallbackScenarioModel{}); err == nil {
		t.Fatal("fallback bypass")
	}
	body.Input.Days[0].Quantity = units(19)
	if _, err = scenarioAllocation(t.Context(), body, v, s, "admin", model); !errors.Is(err, syncing.ErrAllocationPlanConflict) {
		t.Fatal("modified history", err)
	}
	v.Mode = StockModeSplit
	body.Restore = true
	body.ReviewKey = ""
	if _, err = scenarioAllocation(t.Context(), body, v, s, "admin", nil); err == nil {
		t.Fatal("restore without PA3 split")
	}
	v.Restorable = true
	v.Budget = 3
	req, err = scenarioAllocation(t.Context(), body, v, s, "admin", nil)
	if err != nil || req.StockMode != StockModeShared || req.Weights != nil {
		t.Fatal(err)
	}
	for _, c := range v.Channels {
		if req.ReviewedAfter[c.Listing] != 3 {
			t.Fatal("did not use fresh budget")
		}
	}
	s.env.selected = StockModeOff
	if _, err = scenarioAllocation(t.Context(), body, v, s, "admin", nil); err == nil {
		t.Fatal("opt-out ignored")
	}
}

type rejectExecutor struct{ called bool }

func (e *rejectExecutor) StartScenarioAllocation(context.Context, string, syncing.ScenarioCheck) (syncing.AllocationExecution, error) {
	e.called = true
	return syncing.AllocationExecution{}, syncing.ErrAllocationPlanConflict
}

func TestScenarioApprovalConfirmation(t *testing.T) {
	e := &rejectExecutor{}
	h := ScenarioHandler{approval: &scenarioApproval{executor: e}}
	for _, tc := range []struct {
		role auth.Role
		tail string
		code int
	}{
		{auth.RoleStaff, `,"confirm_production":true`, 403},
		{auth.RoleAdmin, "", 400},
		{auth.RoleAdmin, `,"confirm_production":true,"weights":{"lazada":10}`, 400},
		{auth.RoleAdmin, `,"confirm_production":true`, 409},
	} {
		ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: auth.User{ID: "actor", Role: tc.role}})
		body := `{"plan_id":"0d840274-1bcf-4571-8458-a07c68337364","confirm_sku":"demo","confirm_mode":"split"` + tc.tail + "}"
		w := httptest.NewRecorder()
		h.Approve(w, httptest.NewRequest("POST", "/", strings.NewReader(body)).WithContext(ctx))
		if w.Code != tc.code || e.called != (tc.code == 409) {
			t.Fatal(w.Code, e.called)
		}
	}
}
