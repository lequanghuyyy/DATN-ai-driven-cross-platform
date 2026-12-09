package channels

import (
	"testing"
	"time"
)

func TestRemoteObservationValidation(t *testing.T) {
	value := "0"
	o := RemoteObservation{Source: "fixture", ObservedAt: time.Now(), Verification: "contract_only",
		Fields: map[string]RemoteField{"quantity": {State: "value", Kind: "integer", Value: &value,
			Unit: "units", Semantics: "remote only", Verification: "unverified"}}}
	if ValidateRemoteObservation(o) != nil {
		t.Fatal("valid observation rejected")
	}
	f := o.Fields["quantity"]
	f.State = "missing"
	o.Fields["quantity"] = f
	if ValidateRemoteObservation(o) == nil {
		t.Fatal("missing field accepted a value")
	}
	f.Value = nil
	o.Fields["quantity"] = f
	o.Verification = "live_verified"
	if ValidateRemoteObservation(o) == nil {
		t.Fatal("normalization claimed live verification")
	}
}
