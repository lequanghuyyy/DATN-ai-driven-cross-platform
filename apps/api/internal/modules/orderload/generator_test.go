package orderload

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{
		Mode: ModeBurst, Seed: 12345, Rate: 10, BurstRate: 100, BurstAfter: 2 * time.Second,
		BurstDuration: time.Second, Duration: 5 * time.Second, MaxEvents: 1000, Concurrency: 4,
		StartAt: time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC), ShopID: "shop", ChannelID: "channel",
		Catalog: []CatalogItem{{ExternalListingID: "LIST-A"}, {ExternalListingID: "LIST-B", ExternalVariantID: "VAR-B"}},
	}
}

func TestGenerateIsDeterministicIncludingInputHash(t *testing.T) {
	first, err := Generate(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	second, err := Generate(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	firstRecords := ToInputRecords("", 12345, first)
	secondRecords := ToInputRecords("", 12345, second)
	firstHash, err := InputHash(firstRecords)
	if err != nil {
		t.Fatal(err)
	}
	secondHash, err := InputHash(secondRecords)
	if err != nil {
		t.Fatal(err)
	}
	if firstHash != secondHash || len(first) != len(second) {
		t.Fatalf("determinism mismatch: %d/%d %s/%s", len(first), len(second), firstHash, secondHash)
	}
	withRunID := ToInputRecords("run-unique-to-persistence", 12345, first)
	withRunHash, err := InputHash(withRunID)
	if err != nil || withRunHash != firstHash {
		t.Fatalf("run metadata changed input hash: %s/%s err=%v", firstHash, withRunHash, err)
	}
	for i := range first {
		if first[i].Sequence != second[i].Sequence || first[i].ScheduledOffsetMS != second[i].ScheduledOffsetMS || first[i].Payload.EventID != second[i].Payload.EventID || first[i].Payload.Lines[0] != second[i].Payload.Lines[0] {
			t.Fatalf("event %d differs: %+v / %+v", i, first[i], second[i])
		}
	}
	other := testConfig()
	other.Seed++
	third, err := Generate(other)
	if err != nil {
		t.Fatal(err)
	}
	thirdHash, err := InputHash(ToInputRecords("", other.Seed, third))
	if err != nil {
		t.Fatal(err)
	}
	if firstHash == thirdHash {
		t.Fatal("different seeds produced the same input hash")
	}
}

func TestBurstScheduleChangesTargetRateAtConfiguredWindow(t *testing.T) {
	events, err := Generate(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	var before, inside, after int
	for _, event := range events {
		offset := time.Duration(event.ScheduledOffsetMS) * time.Millisecond
		switch {
		case offset < 2*time.Second:
			before++
		case offset < 3*time.Second:
			inside++
		default:
			after++
		}
	}
	if before != 20 || inside != 100 || after != 20 {
		t.Fatalf("burst schedule counts=%d/%d/%d, want 20/100/20", before, inside, after)
	}
}

func TestGenerateRejectsUnsafeOrUnboundedConfiguration(t *testing.T) {
	config := testConfig()
	config.MaxEvents = 100001
	if _, err := Generate(config); err == nil {
		t.Fatal("event cap was not enforced")
	}
	config = testConfig()
	config.Catalog = nil
	if _, err := Generate(config); err == nil {
		t.Fatal("empty catalog was accepted")
	}
	config = testConfig()
	config.StartAt = time.Time{}
	if _, err := Generate(config); err == nil {
		t.Fatal("missing deterministic timestamp was accepted")
	}
}

func TestExecuteStopsSchedulingAndReportsActualResponses(t *testing.T) {
	config := testConfig()
	config.Duration = time.Second
	config.BurstAfter = 0
	config.BurstDuration = time.Second
	events, err := Generate(config)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var count atomic.Int64
	result := Execute(ctx, time.Now().UTC().Add(-time.Second), 2, events[:5], func(context.Context, Event) Response {
		if count.Add(1) == 3 {
			cancel()
		}
		return Response{HTTPStatus: 200, ProcessingStatus: "processed"}
	}, nil)
	if result.Sent == 0 || result.Processed == 0 || result.Sent > 5 {
		t.Fatalf("unexpected execution result: %+v", result)
	}
}
