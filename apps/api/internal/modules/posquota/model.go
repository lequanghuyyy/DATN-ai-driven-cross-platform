package posquota

import "errors"

type Mode string

const (
	Shared    Mode = "shared"
	Dedicated Mode = "dedicated"
)

type TransitionState string

const (
	Stable  TransitionState = "stable"
	Pending TransitionState = "pending"
)

var (
	ErrValidation           = errors.New("invalid POS allocation")
	ErrNotFound             = errors.New("variant POS allocation not found")
	ErrInconsistent         = errors.New("POS allocation integrity error")
	ErrRevisionConflict     = errors.New("POS allocation revision changed")
	ErrTransitionPending    = errors.New("POS allocation transition is pending")
	ErrQuotaExceeded        = errors.New("POS quota is insufficient")
	ErrCheckoutRequired     = errors.New("dedicated POS sales must use order checkout")
	ErrCoreQuotaExceeded    = errors.New("POS quota exceeds Core ATS")
	ErrOnlineBudgetConflict = errors.New("online allocation exceeds the POS-adjusted budget")
	ErrRemoteNotObserved    = errors.New("listed online inventory has no observed quantity")
)

// State separates the effective POS grant from the seller's requested target.
// RemainingQuota is the only quantity a dedicated POS sale can consume.
type State struct {
	VariantID       string          `json:"variant_id"`
	Mode            Mode            `json:"mode"`
	DesiredMode     Mode            `json:"desired_mode"`
	DesiredQuota    int64           `json:"desired_quota"`
	ActiveQuota     int64           `json:"active_quota"`
	RemainingQuota  int64           `json:"remaining_quota"`
	Revision        int64           `json:"revision"`
	TransitionState TransitionState `json:"transition_state"`
}

func (s State) Validate() error {
	if s.VariantID == "" || !validMode(s.Mode) || !validMode(s.DesiredMode) ||
		s.DesiredQuota < 0 || s.ActiveQuota < 0 || s.RemainingQuota < 0 ||
		s.RemainingQuota > s.ActiveQuota || s.Revision < 1 ||
		(s.TransitionState != Stable && s.TransitionState != Pending) ||
		(s.Mode == Shared && (s.ActiveQuota != 0 || s.RemainingQuota != 0)) ||
		(s.DesiredMode == Shared && s.DesiredQuota != 0) {
		return ErrInconsistent
	}
	if s.TransitionState == Pending && s.Mode == s.DesiredMode && s.ActiveQuota == s.DesiredQuota &&
		s.RemainingQuota == s.DesiredQuota {
		return ErrInconsistent
	}
	if s.TransitionState == Stable && (s.Mode != s.DesiredMode ||
		(s.Mode == Shared && s.DesiredQuota != 0) ||
		(s.Mode == Dedicated && s.ActiveQuota != s.DesiredQuota)) {
		return ErrInconsistent
	}
	return nil
}

// PlanningRemaining reserves the quota the pending transition will activate. A saved
// desired quota never grants POS rights: Pending blocks sales until an allocation is verified.
func (s State) PlanningRemaining() int64 {
	if s.TransitionState == Pending {
		if s.DesiredMode == Shared {
			return 0
		}
		return s.DesiredQuota
	}
	if s.Mode == Dedicated {
		return s.RemainingQuota
	}
	return 0
}

// WithDesired returns the state a plan must reserve without changing the stored grant.
// The transition becomes pending only when the executor starts the plan.
func (s State) WithDesired(mode Mode, quota int64) (State, error) {
	if !validMode(mode) || quota < 0 || mode == Shared && quota != 0 || s.Validate() != nil {
		return State{}, ErrValidation
	}
	s.DesiredMode, s.DesiredQuota = mode, quota
	s.TransitionState = Stable
	if s.Mode != mode || mode == Dedicated && (s.ActiveQuota != quota || s.RemainingQuota != quota) {
		s.TransitionState = Pending
	}
	if err := s.Validate(); err != nil {
		return State{}, err
	}
	return s, nil
}

func (s State) OnlineBudget(coreATS int64) (int64, error) {
	if coreATS < 0 || s.Validate() != nil {
		return 0, ErrValidation
	}
	remaining := s.PlanningRemaining()
	if remaining >= coreATS {
		return 0, nil
	}
	return coreATS - remaining, nil
}

func (s State) Unallocated(coreATS, approvedOnlineTargets int64) (int64, error) {
	budget, err := s.OnlineBudget(coreATS)
	if err != nil {
		return 0, err
	}
	if approvedOnlineTargets < 0 || approvedOnlineTargets > budget {
		return 0, ErrOnlineBudgetConflict
	}
	return budget - approvedOnlineTargets, nil
}

func validMode(mode Mode) bool { return mode == Shared || mode == Dedicated }
