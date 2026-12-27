package syncing

import "testing"

func TestJobStateAcceptsSuperseded(t *testing.T) {
	if !jobState("superseded") {
		t.Fatal("superseded must be a supported sync job filter")
	}
	if jobState("unknown") {
		t.Fatal("unknown job states must remain invalid")
	}
}
