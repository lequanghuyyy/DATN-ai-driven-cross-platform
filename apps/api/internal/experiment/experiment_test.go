package experiment

import (
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
)

func TestParseWeightsReadsTheServerSyntax(t *testing.T) {
	weights, err := ParseWeights("exp-shop-a=35, exp-shop-b = 25")
	if err != nil {
		t.Fatalf("ParseWeights: %v", err)
	}
	if weights["exp-shop-a"] != 35 || weights["exp-shop-b"] != 25 {
		t.Fatalf("unexpected weights: %#v", weights)
	}
	for _, bad := range []string{"exp-shop-a", "exp-shop-a=0", "exp-shop-a=-1", "exp-shop-a=1,exp-shop-a=2"} {
		if _, err := ParseWeights(bad); err == nil {
			t.Fatalf("ParseWeights(%q) accepted an invalid entry", bad)
		}
	}
}

func TestConfigHashIgnoresWhereEvidenceIsWritten(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Scenario = ScenarioTraffic
	first, err := cfg.ConfigHash()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Output = "somewhere/else"
	cfg.KeepSchema = true
	second, err := cfg.ConfigHash()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("changing the output directory changed the config hash: %s != %s", first, second)
	}
	cfg.Seed++
	third, err := cfg.ConfigHash()
	if err != nil {
		t.Fatal(err)
	}
	if third == first {
		t.Fatal("changing the seed did not change the config hash")
	}
}

func TestTrafficInputIsStableAndSeedSensitive(t *testing.T) {
	cfg := DefaultConfig()
	first, err := buildInput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := buildInput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	firstHash, err := orderload.InputHash(first)
	if err != nil {
		t.Fatal(err)
	}
	secondHash, err := orderload.InputHash(second)
	if err != nil {
		t.Fatal(err)
	}
	if firstHash != secondHash {
		t.Fatalf("the same seed produced two input hashes: %s != %s", firstHash, secondHash)
	}
	cfg.Seed++
	other, err := buildInput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	otherHash, err := orderload.InputHash(other)
	if err != nil {
		t.Fatal(err)
	}
	if otherHash == firstHash {
		t.Fatal("a different seed produced the same input hash")
	}
}

func TestScenarioInputsNameMappedListings(t *testing.T) {
	for _, scenario := range []string{ScenarioAToB, ScenarioContention, ScenarioStaleChannel, ScenarioFailureRecovery} {
		cfg := DefaultConfig()
		cfg.Scenario = scenario
		records, err := buildInput(cfg)
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		for _, record := range records {
			line := record.Payload.Lines[0]
			if _, ok := refFor(record.Payload.ChannelID, line.ExternalListingID); !ok {
				t.Fatalf("%s names an unmapped listing %q", scenario, line.ExternalListingID)
			}
		}
	}
}

func TestMakeRecordTimestampIsLogical(t *testing.T) {
	record := makeRecord(42, 7, 250, listingRefs[0], 1)
	if !record.Payload.EventTimestamp.Equal(logicalStart().Add(250 * time.Millisecond)) {
		t.Fatalf("event timestamp %s is not derived from the logical start", record.Payload.EventTimestamp)
	}
	if record.Payload.EventID != "EXP-000007" {
		t.Fatalf("event id %q is not the deterministic sequence id", record.Payload.EventID)
	}
}

func TestValidateRefusesScenariosItCannotRun(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Scenario = "made-up"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted an unknown scenario")
	}
	cfg = DefaultConfig()
	cfg.Scenario = ScenarioTraffic
	cfg.Mode = "surge"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted an unknown mode")
	}
}
