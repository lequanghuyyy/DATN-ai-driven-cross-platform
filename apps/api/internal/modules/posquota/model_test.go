package posquota

import "testing"

func TestOnlineBudgetUsesEffectiveAndPendingQuotaSeparately(t *testing.T) {
	tests := []struct {
		name  string
		state State
		want  int64
	}{
		{name: "legacy shared", state: State{VariantID: "v", Mode: Shared, DesiredMode: Shared, Revision: 1, TransitionState: Stable}, want: 20},
		{name: "dedicated", state: State{VariantID: "v", Mode: Dedicated, DesiredMode: Dedicated, DesiredQuota: 4, ActiveQuota: 4, RemainingQuota: 3, Revision: 2, TransitionState: Stable}, want: 17},
		{name: "pending enable budgets online but grants no POS rights", state: State{VariantID: "v", Mode: Shared, DesiredMode: Dedicated, DesiredQuota: 4, Revision: 2, TransitionState: Pending}, want: 16},
		{name: "pending increase plans the requested POS grant", state: State{VariantID: "v", Mode: Dedicated, DesiredMode: Dedicated, DesiredQuota: 6, ActiveQuota: 4, RemainingQuota: 1, Revision: 3, TransitionState: Pending}, want: 14},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := test.state.OnlineBudget(20)
			if err != nil || got != test.want {
				t.Fatalf("OnlineBudget() = %d, %v; want %d", got, err, test.want)
			}
		})
	}
}

func TestOnlineBudgetRejectsInvalidCoreOrState(t *testing.T) {
	state := State{VariantID: "v", Mode: Shared, DesiredMode: Shared, Revision: 1, TransitionState: Stable}
	if _, err := state.OnlineBudget(-1); err == nil {
		t.Fatal("negative Core ATS was accepted")
	}
	state.RemainingQuota = 1
	if _, err := state.OnlineBudget(20); err == nil {
		t.Fatal("inconsistent shared quota was accepted")
	}
}

func TestUnallocatedIsTheApprovedOnlineBudgetRemainder(t *testing.T) {
	state := State{VariantID: "v", Mode: Dedicated, DesiredMode: Dedicated, DesiredQuota: 4,
		ActiveQuota: 4, RemainingQuota: 4, Revision: 1, TransitionState: Stable}
	got, err := state.Unallocated(20, 14)
	if err != nil || got != 2 {
		t.Fatalf("Unallocated() = %d, %v; want 2", got, err)
	}
	if _, err := state.Unallocated(20, 17); err != ErrOnlineBudgetConflict {
		t.Fatalf("Unallocated() error = %v; want ErrOnlineBudgetConflict", err)
	}
}

func TestWithDesiredPlansQuotaWithoutGrantingIt(t *testing.T) {
	shared := State{VariantID: "v", Mode: Shared, DesiredMode: Shared, Revision: 7, TransitionState: Stable}
	requested, err := shared.WithDesired(Dedicated, 4)
	if err != nil || requested.Revision != 7 || requested.TransitionState != Pending || requested.PlanningRemaining() != 4 {
		t.Fatalf("WithDesired() = %+v, %v; want a pending 4-unit plan at revision 7", requested, err)
	}
	if requested.Mode != Shared || requested.ActiveQuota != 0 || requested.RemainingQuota != 0 {
		t.Fatalf("preview changed the effective grant: %+v", requested)
	}

	dedicated := State{VariantID: "v", Mode: Dedicated, DesiredMode: Dedicated, DesiredQuota: 6,
		ActiveQuota: 6, RemainingQuota: 6, Revision: 8, TransitionState: Stable}
	requested, err = dedicated.WithDesired(Dedicated, 2)
	if err != nil || requested.TransitionState != Pending || requested.PlanningRemaining() != 2 {
		t.Fatalf("quota decrease plan = %+v, %v; want pending remainder 2", requested, err)
	}
	depleted := State{VariantID: "v", Mode: Dedicated, DesiredMode: Dedicated, DesiredQuota: 4,
		ActiveQuota: 4, RemainingQuota: 2, Revision: 9, TransitionState: Stable}
	requested, err = depleted.WithDesired(Dedicated, 4)
	if err != nil || requested.TransitionState != Pending || requested.PlanningRemaining() != 4 {
		t.Fatalf("explicit replenishment plan = %+v, %v; want a pending remainder 4", requested, err)
	}
}
