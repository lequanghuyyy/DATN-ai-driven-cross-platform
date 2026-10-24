package syncing

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// FaultRequest asks the simulator to misbehave on purpose.
//
// It exists as an HTTP route rather than as a Go test hook because the claim worth testing is
// about a RUNNING PROCESS: that a live deployment retries a live failing channel, that a
// refusal is not retried into a rate-limit ban, and that the operator can see both in the
// Sync Center. A unit test with an injected deliverer would prove the dispatcher's
// arithmetic and nothing about the deployment.
//
// Mode selects a transport error, a refusal, or an acknowledgement timeout after the remote
// inventory has been applied.
type FaultRequest struct {
	// Mode is "transport", "refuse", or "timeout_after_apply".
	Mode string `json:"mode"`
	// FailNext and RefuseNext are how many upcoming pushes to affect. Both default to zero,
	// which is a request to stop injecting rather than to do nothing ever.
	FailNext          int32  `json:"fail_next"`
	RefuseNext        int32  `json:"refuse_next"`
	TimeoutAfterApply int32  `json:"timeout_after_apply"`
	Message           string `json:"message"`
	// ChannelID and VariantSKU scope the fault to matching simulated deliveries. Empty means
	// any channel/SKU. Notifications and business commands are never replayed by this switch.
	ChannelID  string `json:"channel_id"`
	VariantSKU string `json:"variant_sku"`
}

// ReportRequest states what a channel claims it holds, independently of what was pushed to
// it. It is how drift is produced on demand rather than waited for.
type ReportRequest struct {
	ChannelID  string `json:"channel_id"`
	VariantSKU string `json:"variant_sku"`
	OnHand     int64  `json:"on_hand"`
}

// FaultController is the simulator's control surface.
//
// It is an interface so the router depends on "something that can inject a fault", not on the
// simulator, and so a deployment with a real adapter can expose a different control (or none)
// without the transport layer knowing which it has.
type FaultController interface {
	Fault(context.Context, FaultRequest) (string, error)
	Report(context.Context, ReportRequest) error
}

type FaultHandler struct {
	Simulator *Simulator
	Timeout   time.Duration
}

// Fault turns the simulator's fault switch.
//
// 400-class input is rejected here rather than clamped: a request for "-3 faults" or a mode
// nobody implements is a mistake in a test script, and silently turning it into "no faults"
// would make the fault test pass without ever injecting anything.
func (h FaultHandler) Fault(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Simulator == nil {
		fail(503, "SIMULATOR_UNAVAILABLE", "No simulator is attached to this deployment")
		return
	}
	allowed := map[string]bool{"mode": true, "fail_next": true, "refuse_next": true, "timeout_after_apply": true, "message": true, "channel_id": true, "variant_sku": true}
	var input FaultRequest
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if input.FailNext < 0 || input.RefuseNext < 0 || input.TimeoutAfterApply < 0 {
		fail(400, "VALIDATION_ERROR", "fault counts must not be negative")
		return
	}
	if (input.FailNext > 0 || input.RefuseNext > 0 || input.TimeoutAfterApply > 0 || input.Message != "") && input.Mode != "transport" && input.Mode != "refuse" && input.Mode != "timeout_after_apply" {
		fail(400, "VALIDATION_ERROR", "mode must be transport, refuse, or timeout_after_apply when a fault is requested")
		return
	}
	if input.Mode != "" && input.Mode != "transport" && input.Mode != "refuse" && input.Mode != "timeout_after_apply" {
		fail(400, "VALIDATION_ERROR", "mode must be transport, refuse, or timeout_after_apply")
		return
	}
	if input.ChannelID != "" && !uuidPattern.MatchString(input.ChannelID) {
		fail(400, "VALIDATION_ERROR", "channel_id must be a UUID")
		return
	}
	if input.VariantSKU != "" && !skuPattern.MatchString(input.VariantSKU) {
		fail(400, "VALIDATION_ERROR", "variant_sku must be a canonical SKU")
		return
	}
	// The switch is in-memory and takes no lock a context could cancel, so there is nothing
	// here to pass a context to. It is still a write route and validates exactly like one.
	failNext, refuseNext := int(input.FailNext), int(input.RefuseNext)
	if input.Mode == "transport" {
		refuseNext = 0
	} else if input.Mode == "refuse" {
		failNext = 0
	} else if input.Mode == "timeout_after_apply" {
		failNext, refuseNext = 0, 0
	}
	h.Simulator.ConfigureFault(failNext, refuseNext, input.ChannelID, input.VariantSKU, input.Message)
	if input.Mode == "timeout_after_apply" {
		h.Simulator.TimeoutAfterNext(int(input.TimeoutAfterApply), input.ChannelID, input.VariantSKU)
	}
	_ = httpjson.Encode(w, map[string]any{
		"mode": input.Mode, "fail_next": input.FailNext, "refuse_next": input.RefuseNext,
		"timeout_after_apply": input.TimeoutAfterApply, "channel_id": input.ChannelID, "variant_sku": input.VariantSKU,
	})
}

func (h FaultHandler) Report(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Simulator == nil {
		fail(503, "SIMULATOR_UNAVAILABLE", "No simulator is attached to this deployment")
		return
	}
	allowed := map[string]bool{"channel_id": true, "variant_sku": true, "on_hand": true}
	var input ReportRequest
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if !uuidPattern.MatchString(input.ChannelID) || !skuPattern.MatchString(input.VariantSKU) {
		fail(400, "VALIDATION_ERROR", "channel_id must be a UUID and variant_sku a canonical SKU")
		return
	}
	// A negative quantity is not "a channel is confused about its stock" — it is a caller that
	// has misunderstood the field. Reporting it would put a nonsense number into the column
	// the drift detector reads.
	if input.OnHand < 0 {
		fail(400, "VALIDATION_ERROR", "on_hand must not be negative")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	if err := h.Simulator.Report(ctx, input.ChannelID, input.VariantSKU, input.OnHand); err != nil {
		if errors.Is(err, ErrNotFound) {
			fail(404, "CHANNEL_LISTING_NOT_FOUND", "That SKU is not listed on that channel")
			return
		}
		fail(503, "SIMULATOR_UNAVAILABLE", "Simulator storage is unavailable")
		return
	}
	_ = httpjson.Encode(w, map[string]any{"channel_id": input.ChannelID, "on_hand": input.OnHand})
}

func (h FaultHandler) context(r *http.Request) (context.Context, func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}
