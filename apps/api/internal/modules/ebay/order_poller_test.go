package ebay

import (
	"testing"
	"time"
)

func TestOrderPollWindowUsesSupportedCoverageAndRefusesAnUnrecoverableGap(t *testing.T) {
	to := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	initial, err := orderPollWindow(to, time.Time{}, false)
	if err != nil || !initial.Equal(to.Add(-90*24*time.Hour)) {
		t.Fatalf("initial poll window start=%s err=%v", initial, err)
	}
	cursor := to.Add(-2 * time.Hour)
	from, err := orderPollWindow(to, cursor, true)
	if err != nil || !from.Equal(cursor.Add(-5*time.Minute)) {
		t.Fatalf("overlap start=%s err=%v", from, err)
	}
	if _, err := orderPollWindow(to, to.Add(-91*24*time.Hour), true); err == nil {
		t.Fatal("polling silently accepted a checkpoint older than the API coverage window")
	}
}
